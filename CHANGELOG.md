# Changelog

## 0.3.0 (2026-12-02)

- `least_latency` load balancing: peak-EWMA of time to first byte, weighted
  by queued requests, picked by power of two choices.
- `api_keys` entries can be objects with their own name, model allowlist,
  rate limit, token budget and concurrency cap. Plain strings still work.
  A key's limits apply even when the gateway-wide setting is off, and
  reload on `SIGHUP`. Other models get `403 model_not_allowed`.
- Admission queue: `queue_size` and `queue_timeout` let requests wait for a
  slot past `max_concurrent_requests`, ordered by key `priority` and fair
  between callers. Off by default.
- `model_fallbacks`: serve another model while every backend for the
  requested one is down. Marked with `X-Inferoute-Fallback`.
- `"discover": "dns"` on a backend makes one backend per address its host
  resolves to, re-resolved every `discovery_interval`, for Kubernetes
  headless Services.
- Admin API behind its own `admin_key`: `/admin/state`, drain and undrain a
  backend (kept across reloads), and `/admin/reload` that reports errors.
  `/v1/backends` also shows `drained` and `ejected`.
- Helm chart: optional ServiceMonitor, PrometheusRule with six alerts,
  and a Grafana dashboard ConfigMap for the sidecar, all under `metrics`.
- An end-to-end test that runs the real binary (`-tags e2e`), and fuzz
  tests for the usage meter, cache message parsing and cached-reply id
  rewriting. CI runs both.
- Fixed: a cached reply replayed with fresh ids lost whitespace other than
  spaces and line breaks around its JSON (found by fuzzing).
- OpenTelemetry tracing over OTLP/HTTP (`tracing.otlp_endpoint`). Requests
  continue the caller's `traceparent`, each backend attempt is a child
  span, and access logs carry the `trace_id`. The release binary grows
  from 16.9 MB to 21.4 MB for it (darwin/arm64).
- Go 1.26 is now required to build from source (the OpenTelemetry SDK
  needs it).
- Metrics for time to first byte, gaps between stream chunks, output tokens
  per second and each backend's latency estimate.

## 0.2.0 (2026-12-01)

Fixes from a production readiness review. Several defaults changed; read
the upgrade notes before rolling this out.

### Upgrade notes

- Health checks now need a `2xx`. A backend whose `health_check_path`
  answers `404` (vLLM at `/`) or `401` stays down; the log names it. Point
  `health_check_path` at `/health` for vLLM and SGLang.
- Only `proxy_paths` are forwarded. Anything else under `/v1/` (files,
  fine-tuning, a backend's own admin routes) now gets `404`; list it in
  `proxy_paths` if you relied on it.
- A `500` from a backend is now returned to the client instead of being
  retried on another backend, and a backend that is still generating when
  `upstream_timeout` runs out gets the client a `504` instead of a retry. Set
  `upstream_timeout` above your longest non-streaming generation.
- Cache entries are now separated by caller, model and parameters and keyed
  differently, so entries written by older versions no longer match. Older
  entries also hold the prompt in plaintext: delete the old tenant.
- The cache now defaults to `exact` mode. Set `cache.mode` to `semantic` for
  the old nearest-match behaviour (now also requiring the same last user
  message). It needs `api_keys` or `cache.allow_without_api_keys`, and
  refuses `http://` to remote hosts unless `cache.allow_plaintext` is set.
- Budgets now reserve tokens before a request runs and charge an estimate for
  responses without usage, so callers reach their budget sooner than before.
- The dashboard needs `CONNECTION_KEY_SECRET` in production. Keys already
  stored in plaintext are encrypted the next time each account loads.

### Changes

- Failover only retries when the first backend could not have done the
  work (no connection, 429, 502, 503, 504), with a retry budget of about 20%
  of traffic. Ejections are capped at a third of the backends and never take
  out the last healthy one for a model.
- Token budgets reserve before the request runs, settle to real usage, and
  charge an estimate for truncated streams and responses without usage.
  Redis outages fall back to local counting and write back on recovery, or
  return 503 with `usage.fail_closed`.
- The cache is exact by default, scoped per caller, stores no prompts, can
  encrypt responses, expires entries and skips requests with tools.
- New: `proxy_paths`, `max_concurrent_per_caller`, `shutdown_drain_delay`,
  native TLS, auth failure throttling, `redis_timeout`.
- Backends keep their health, load and prefix memory across `SIGHUP`, and
  `prefix_affinity` places a conversation the same way on every replica.
- Releases are built with Go 1.26.11, ship SBOMs and a cosign-signed
  `checksums.txt`, and publish a signed image to ghcr. Added a Helm chart.
- Dashboard: gateway calls connect only to the address that passed the
  private-address check, and stored gateway keys are encrypted.

## 0.1.0 (2026-11-27)

First tagged release. Changes from earlier untagged builds:

- With `api_keys` set, `/v1/models`, `/v1/backends`, `/v1/config` and `/metrics`
  now need a key. Give Prometheus one through `authorization` in its scrape config.
- `cors_origins` now defaults to no origins. List the ones you need.
- Unknown config fields are rejected at startup. Run `inferouted -check` first.
- When every backend fails, the client gets the last backend's real status and
  body instead of a generic `502`.
- The dashboard refuses private gateway addresses in production unless
  `ALLOW_PRIVATE_GATEWAYS=true`, and only `org:admin` can change an
  organization's connections.
