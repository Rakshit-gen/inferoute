# Changelog

## 0.4.0 (2026-12-14)

Built with Go 1.26.12 and golang.org/x/net 0.64.0, which fix five
vulnerabilities in `net/http`, HTTP/2 and `mime/multipart`.

Changes from running a vLLM server behind Cloudflare as a backend:

- `backends[].health_check_path` (new) replaces the global path for one
  backend, so fleets can mix servers with different health routes. A vLLM
  server behind an authenticating proxy may answer only `/v1/models`; Groq
  needs `/openai/v1/models`.
- A Cloudflare `521`, `522`, `523` or `530` (origin unreachable) is retried on
  another backend and takes the backend out like a refused connection, so
  model fallbacks take over. Callers get a JSON `502 upstream_unreachable`
  instead of the CDN's HTML page. `524` is still relayed: the origin had the
  request.
- Cache scopes compare request fields by value, not spelling: `"a\/b"` and
  `"a/b"`, or object keys in another order, now share entries. Numbers keep
  their exact text. Entries whose fields were spelled unusually miss once.
- A cache store that comes back without its tenant (restarted on an empty
  disk) no longer turns the cache off until the gateway restarts: the next
  store recreates the tenant.

Fixes from an audit of routing, budgets and hostile input. Behaviour that
changed:

- A backend's `502` or `504` is relayed, not retried: the engine may have
  been working on the request, and a retry would pay for it twice. Only
  connection failures, `429` and `503` are retried. A relayed `504` is
  charged its reservation, like the gateway's own timeouts.
- A body that repeats a top-level field, or spells one the gateway reads in
  another case, gets `400`. `{"model":"big","Model":"small"}` used to get
  past a key's model allowlist.
- Backend redirects are not followed; they count as a `502`. Following them
  sent prompts to whatever host the backend named.
- `max_buffered_body_bytes` (new, 512 MiB) limits the request bodies held in
  memory; past it requests get `503`.
- A caller at its concurrency limit gets `429` at once instead of after
  queueing. Queued requests count towards that limit.
- Encrypted cache entries from earlier versions are no longer readable, and
  the query string is part of the cache key, so the cache starts cold.

Fixed:

- Redis budgets: a reservation or settlement whose reply was lost was
  charged twice. A Redis that lost its data left negative counts. An outage
  gave every caller a fresh budget on every replica. One huge `max_tokens`
  overflowed the shared count and made Redis look down.
- `n`, `best_of` and lists of prompts were reserved as one answer. A response
  over 1 MiB was charged only its prompt.
- An `Idempotency-Key` header made Go's HTTP client resend a generation when
  the connection broke.
- A client that stopped reading held its slot for good. It is now dropped
  after at most twice `stream_idle_timeout`.
- A request the backend hung up on could eject the only backend for a model
  for 15 seconds.
- An 8 MB body could take 4 GB of allocations to parse.
- With one backend down, `round_robin` and `least_pending` gave its whole
  share to one neighbour. `least_latency` never retried a backend after one
  slow response.
- Bad API keys from an address locked out valid keys from the same address.
- The cache stored cut-off streams and errors sent with status 200, ignored
  message fields such as `name`, and cost a timeout on every request while
  the store hung.
- A reload switched backends, aliases and fallbacks one after another, so a
  request could see a mix.
- Dashboard: a gateway could answer with HTML that ran on the dashboard's
  origin, and changing a connection's address sent its stored key to the new
  host. The key must now be entered again.
- Budget counts and cache writes still pending when the shutdown grace period
  ran out were lost.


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
