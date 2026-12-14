# Configuration

inferoute reads one JSON file, passed with `-config` (default
`./config.json`). `config.example.json` is a working starting point. Only
`backends` is required; everything else has a default. Unknown fields are
rejected, so run `inferouted -check -config your.json` after editing.

String values for keys (`api_keys`, `backends[].api_key`, `cache.*_api_key`,
`cache.encryption_key`) may use `${VAR}` to read from the environment.

`SIGHUP` reloads `backends`, `load_balancing`, `model_aliases`, `model_fallbacks`, `api_keys`
and the health-check settings. Everything else needs a restart.

| Field | What it does |
|---|---|
| `listen_addr` | The address inferoute itself listens on, e.g. `:8081`. |
| `health_check_path`, `health_check_interval` | Which path to `GET` on each backend to check it's alive, and how often. Only a `2xx` counts as healthy. The default `/` works for Ollama; use `/health` for vLLM and SGLang. |
| `backends` | The list of servers to route to. Each entry is `{name, url, models, path_prefix, api_key, weight}`: `models` is the list of model names that backend can serve (two backends listing the same model get load-balanced between); `path_prefix` is prepended to the client's request path for backends that mount their API under a path (e.g. Groq's OpenAI-compatible endpoint lives under `/openai`, so `path_prefix: "/openai"` turns a client's `/v1/chat/completions` into `/openai/v1/chat/completions`); `api_key`, if set, is sent as that backend's `Authorization: Bearer` header, overriding whatever the client sent, for gatewaying a hosted provider behind a key callers shouldn't need to know; `weight` biases the `weighted` load-balancing strategy toward beefier backends (default 1, ignored by the other strategies); `health_check_path` replaces the global one for that backend, for fleets that mix servers with different health routes (a vLLM server behind an authenticating proxy may answer only `/v1/models`, Groq `/openai/v1/models`). All optional. |
| `backends[].discover`, `discovery_interval` | `"dns"` treats the URL's host name as a set of servers: inferoute resolves it (A and AAAA records) and makes one backend per address, named `name/address`, such as `vllm/10.0.4.17`. Point it at a Kubernetes headless Service and pods join and leave the pool as they scale. Names are re-resolved every `discovery_interval` (default `10s`); backends whose address is still there keep their health and latency history. A failed lookup keeps the last answer. Only `http://` URLs, since a TLS certificate would not match the address. Each address gets its own `backend` label in metrics. |
| `load_balancing` | How to pick a backend among the healthy ones for a model: `round_robin` (default, even rotation), `least_pending` (fewest in-flight requests: best when request durations vary a lot), `weighted` (random, biased by each backend's `weight`), `prefix_affinity` (send a chat request to the backend that already served the longest part of its conversation, so the engine's prefix cache is reused), or `least_latency` (the lower of two random backends by recent time to first byte times queued requests: best when some backends are slower than others). |
| `rate_limit.enabled` | Turn per-API-key rate limiting on or off. Off by default. |
| `rate_limit.requests_per_second`, `.burst` | Steady-state rate and how many requests can burst above it before a caller starts getting `429`s. |
| `rate_limit.redis_addr` | Leave empty for a per-instance limiter (fine for one gateway). Set to a `host:port` to share limit state across a fleet of inferoute instances via Redis instead. |
| `cache.enabled` | Turn response caching on or off. Off by default, and requires a running [NuclaDB](https://github.com/Rakshit-gen/NuclaDB) instance and `api_keys` (or `cache.allow_without_api_keys`, which scopes entries per client address). |
| `cache.mode` | `exact` (default): only an identical conversation is served from cache. `semantic`: earlier turns may be worded differently, within `max_distance`, but the last user message must be identical. |
| `cache.nucladb_addr`, `.nucladb_api_key` | Where that NuclaDB instance is, and the key to send it. `http://` is refused for anything but loopback unless `cache.allow_plaintext` is set. |
| `cache.embedding_backend_addr`, `.embedding_model`, `.embedding_api_key` | Which Ollama-compatible server and model turn a prompt into a vector. Exact mode only embeds when storing, because NuclaDB needs a vector for every entry. |
| `cache.max_distance` | Semantic mode: how close a cached prompt has to be to count as a hit. Unset means `0.05`; `0` means identical embeddings only. See the note below, the naming is easy to get backwards. |
| `cache.encryption_key` | Encrypts stored responses with AES-GCM under a key derived per scope. Prompts are never stored either way, only hashes of them. Supports `${VAR}`. |
| `cache.tenant_id` | The NuclaDB tenant inferoute's cache vectors are stored under. |
| `model_aliases` | Maps a requested model name to the one your backends actually serve, e.g. `{"gpt-4": "llama3"}` routes `gpt-4` requests to whatever backend lists `llama3`. Empty by default (no aliasing). |
| `model_fallbacks` | Maps a served model to others to use, in order, while none of its backends is healthy, e.g. `{"llama3-70b": ["llama3-8b"]}`. The first fallback that has a healthy backend and that the caller's key may use serves the request; the response carries `X-Inferoute-Fallback: llama3-70b -> llama3-8b` and the backend's own `model` field. Use served names, not aliases. Reloaded on `SIGHUP`. |
| `cors_origins` | Browser origins allowed to call the HTTP API directly. `["*"]` allows any origin; otherwise list each exactly. Empty by default, which allows none. The `web/` dashboard calls gateways from its server and does not need an entry. Non-browser clients send no `Origin` and are unaffected. |
| `api_keys` | Allowlist of bearer tokens. When non-empty, every `/v1/*` route and `/metrics` require a listed `Authorization: Bearer <key>` and answer `401` otherwise. `/healthz`, `/readyz` and `/docs` stay public. Empty (the default) leaves the gateway open. Values may use `${VAR}`. Reloaded on `SIGHUP`. After 20 bad keys in a minute from one address, its further bad keys get `429` for the rest of that minute; valid keys from there keep working. White space around a value from `${VAR}` is dropped. An entry can be a string, or an object that also sets that key's own limits (next row). |
| `api_keys[].key`, `.name`, `.models`, `.rate_limit`, `.budget_tokens`, `.max_concurrent`, `.priority` | `key` is the token. `name` labels the key's token metrics and must be unique (unnamed keys show the first 12 hex characters of their hash). `models` limits the key to those models, checked after `model_aliases`, so an alias cannot get around it; other models get `403 model_not_allowed`, and `/v1/models` lists only what the key may use. `rate_limit` (`requests_per_second`, `burst`), `budget_tokens` and `max_concurrent` replace the gateway-wide `rate_limit`, `usage.budget_tokens` and `max_concurrent_per_caller` for this key; they apply even when the gateway-wide setting is off, and they reload on `SIGHUP`. `priority` (default `0`, higher first, negative allowed) orders the admission queue. |
| `trusted_proxies` | CIDR ranges of proxies whose `X-Forwarded-For` is believed when identifying a client. Empty by default, so the header is ignored. |
| `max_request_body_bytes` | Largest accepted request body. Defaults to 16 MiB. A body must not repeat a top-level field, or spell one the gateway reads (such as `model`) in another case; it gets `400`, since the backend could read it differently than the gateway did. |
| `max_buffered_body_bytes` | Request bodies held in memory at once, in total; a request past it gets `503`. A body is held until its request ends. Defaults to 512 MiB (64 MiB in the Helm chart); `0` removes the limit. Keep it well under the memory limit, since a rewritten body is briefly held twice. |
| `proxy_paths` | The paths forwarded to backends. Defaults to `/v1/chat/completions`, `/v1/completions` and `/v1/embeddings`; any other path under `/v1/` gets `404`, as does a path with escaped characters, so a backend's admin or file routes are never reachable through the gateway. |
| `admin_key` | Turns on `/admin/` (below) for callers that send it as `Authorization: Bearer <key>`. At least 16 characters, and not one of `api_keys`, so client keys can never drain a backend. Values may use `${VAR}`. Empty, the default, leaves `/admin/` answering `404`. Needs a restart to change. |
| `tracing.otlp_endpoint`, `.headers`, `.sample_ratio`, `.service_name` | Send OpenTelemetry traces to an OTLP/HTTP collector such as `http://otel-collector:4318` (`/v1/traces` is added when the URL has no path). `headers` go with every export, for hosted collectors that need a key, and may use `${VAR}`. `sample_ratio` (default `1`) is the share of new traces kept; a request that arrives with a `traceparent` keeps the caller's decision. `service_name` defaults to `inferoute`. Empty `otlp_endpoint`, the default, turns tracing off, and a client's `traceparent` then reaches the backend untouched. Needs a restart to change. |
| `max_concurrent_requests` | Requests handled at once. Defaults to 1024; `0` disables the limit. A request only takes a slot once its body has arrived, so slow uploads cannot hold slots. |
| `queue_size`, `queue_timeout` | When every slot is taken, up to `queue_size` requests wait for one, each for at most `queue_timeout` (default `10s`). A freed slot goes to the waiting request with the highest key `priority`; within one priority, callers take turns, so one caller with a long backlog does not hold up another. A full queue sheds its newest lowest-priority waiter to admit a higher-priority request. Requests that are not admitted get `503 overloaded` with `Retry-After`. `queue_size` defaults to `0`: refuse at once, as before. |
| `max_concurrent_per_caller` | Requests one caller (API key, or client IP without keys) may have in flight; more get `429`. `0`, the default, means no cap. |
| `upstream_timeout` | How long to wait for a backend's response headers, which for a non-streaming request is the whole generation. Defaults to `5m`. |
| `stream_idle_timeout` | Longest allowed gap between response chunks. Defaults to `2m`. |
| `shutdown_timeout` | How long running requests get to finish after `SIGTERM`. Defaults to `30s`. |
| `shutdown_drain_delay` | How long `/readyz` answers `503` after `SIGTERM` before the listener closes, so a load balancer stops sending traffic first. Defaults to `0s`; the Helm chart sets `5s`. |
| `tls_cert_file`, `tls_key_file` | Serve HTTPS directly from these PEM files. Both or neither. |
| `cache.ttl`, `cache.lookup_timeout` | How long an entry may be served (default `24h`, `0s` keeps it indefinitely) and the limit on the lookup made before each request (default `2s`). Expired entries are deleted from NuclaDB in the background. |
| `usage.budget_tokens`, `.budget_window` | Tokens (prompt + completion, as the backend reports them) each caller may use per window, e.g. `1000000` per `24h` (the default window). `0`, the default, means no budget. A caller is an API key, or a client IP when `api_keys` is empty. The window is at least `1s`. A request reserves its prompt plus `max_tokens` for every choice (`n`, `best_of`) and prompt it asks for. Windows line up with the Unix epoch, so every instance agrees on when they reset. |
| `usage.redis_addr` | Leave empty to count budgets per instance. Set to a Redis `host:port` or `redis://` URL to share them across instances. If Redis goes down, each instance counts on its own until it is back and then writes what it counted into Redis. `inferoute_redis_fallback{component}` is 1 during an outage. |
| `usage.fail_closed` | With `usage.redis_addr` set, answer `503 token_budget_unavailable` while Redis is down instead of counting per instance. Off by default. |
| `usage.default_reserve_tokens` | Completion tokens reserved for a request that sets no `max_tokens`. Defaults to 1024. |
| `redis_timeout` | Limit on each Redis call made for rate limits and budgets. Defaults to `250ms`. |
| `usage.stream_usage` | Add `stream_options.include_usage` to streaming requests so they report usage and get metered. Always on while a budget is set. Off by default, because the client then gets one extra final chunk with an empty `choices` list (what OpenAI sends when you ask for usage). |

## Example

```json
{
  "listen_addr": ":8081",
  "health_check_path": "/health",
  "load_balancing": "prefix_affinity",
  "backends": [
    {"name": "vllm-a", "url": "http://10.0.0.11:8000", "models": ["llama3"]},
    {"name": "vllm-b", "url": "http://10.0.0.12:8000", "models": ["llama3"], "weight": 2}
  ],
  "model_aliases": {"gpt-4o-mini": "llama3"},
  "api_keys": ["${INFEROUTE_KEY}"],
  "usage": {"budget_tokens": 1000000, "budget_window": "24h", "redis_addr": "redis:6379"}
}
```

## Cache notes

Two things fail quietly in `semantic` mode if they are set wrong:

- `nucladbd -dim` must match the embedding model's output size. NuclaDB
  uses one vector size for the whole database and rejects other inserts.
- `max_distance` is a distance, not a similarity. NuclaDB's cosine score is
  `1 - cosine_similarity`, so `0` is identical and a smaller `max_distance`
  is stricter. The first version of the cache had this backwards; it was
  caught by sending identical and different prompts to a live NuclaDB and
  reading the scores back.

## Admin API

With `admin_key` set:

| Route | What it does |
|---|---|
| `GET /admin/state` | Every backend with its health, in-flight count, latency estimate, and whether it is drained or ejected; requests queued; strategy; last reload time; version. |
| `POST /admin/backends/{name}/drain` | Stops new requests to that backend. Requests already running finish. A backend's spec name also matches the backends DNS discovery made from it, so draining `vllm` also drains `vllm/10.0.4.17` and the rest. Survives reloads. |
| `POST /admin/backends/{name}/undrain` | Puts it back. |
| `POST /admin/reload` | The same as `SIGHUP`, but answers with the result: `200`, or `422` with the reason the file was rejected. |

Draining before you restart a backend makes the restart invisible to
clients: drain, wait for `inflight` to reach 0 in `/admin/state`, restart,
undrain.

## Tracing

With `tracing.otlp_endpoint` set, each request is a server span that
continues the caller's W3C `traceparent`, with the model, whether it
streamed, time spent queued, a fallback if one happened, and token counts
(`gen_ai.usage.input_tokens`, `gen_ai.usage.output_tokens`). Each attempt
on a backend is a child span named after the operation and model, like
`chat llama3`, and the backend receives a `traceparent` pointing at that
span, so a vLLM or SGLang server with tracing on shows up in the same
trace. Access log lines carry the `trace_id`.

## Metrics

`GET /metrics` serves Prometheus text. Besides request counts, request
duration, backend health and in-flight requests, failovers, rejections,
token use and cache outcomes, it has:

| Metric | What it measures |
|---|---|
| `inferoute_time_to_first_byte_seconds{model,backend,stream}` | From sending the request to the backend until the first byte of its answer. For a stream this is time to first token. |
| `inferoute_stream_chunk_interval_seconds{model}` | Gaps between chunks of a streamed answer: the inter-token latency a user sees. |
| `inferoute_output_tokens_per_second{model,backend}` | Completion tokens over the time from first byte to last, for streams whose backend reported usage. |
| `inferoute_model_fallbacks_total{from,to}` | Requests a fallback model served. |
| `inferoute_queue_waiting`, `inferoute_queue_wait_seconds` | Requests waiting for a slot, and how long admitted ones waited. Refusals are in `inferoute_rejected_requests_total` as `overloaded` (queue full), `queue_timeout` and `queue_shed`. |
| `inferoute_backend_latency_estimate_seconds{backend}` | The peak-EWMA that `least_latency` routes on. 0 until the backend has answered once. |

The Helm chart can install a dashboard for all of these and alerts on the
important ones; see `metrics` in `deploy/helm/inferoute/values.yaml`. The
alerts select `job` as the chart's Service name, which is what a
ServiceMonitor produces. If you scrape another way, adjust the job label.
