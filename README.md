# inferoute

[![ci](https://github.com/Rakshit-gen/inferoute/actions/workflows/ci.yml/badge.svg)](https://github.com/Rakshit-gen/inferoute/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

An OpenAI-compatible inference gateway written in Go: it load-balances
requests across multiple LLM backends serving the same model (e.g. several
Ollama or vLLM instances), keeping each conversation on the backend whose
KV cache already holds it, health-checks them, fails over to the next
healthy one on error, streams SSE responses straight through unbuffered,
rate-limits per API key (in-process or shared across instances via Redis),
and semantically caches responses — streaming included — using
[NuclaDB](https://github.com/Rakshit-gen/NuclaDB).

## Why

The inference *engines* (vLLM, SGLang, llama.cpp, Ollama) are a solved,
crowded problem. The layer that routes to them — load balancing, failover,
caching, observability — is not, and it's infrastructure glue, which is
what Go is for.

## Architecture

```mermaid
flowchart TD
    Client(["Client"]) -->|"POST /v1/chat/completions"| GW["inferoute"]

    GW -->|"per-key token bucket"| RL{"under rate limit?"}
    RL -->|"no"| R429["429 Too Many Requests"]
    RL -->|"yes"| CC{"semantic cache hit?<br/>(NuclaDB)"}

    CC -->|"yes"| Hit["serve cached response<br/>X-Inferoute-Cache: hit"]
    CC -->|"no"| Pick["pick next healthy backend<br/>(round-robin)"]

    Pick --> B1["Backend 1<br/>(Ollama / vLLM)"]
    Pick -.->|"5xx / timeout: retry next"| B2["Backend 2"]
    B1 --> Store["store response in cache<br/>(async)"]
    B2 --> Store

    Hit --> Client
    Store --> Client
    R429 --> Client

    HC["background health checker"] -.->|"GET health_check_path"| B1
    HC -.-> B2
    GW --> Metrics["/metrics (Prometheus)"]
```

Every arrow above is real request-handling code, not aspirational — see
`internal/proxy/proxy.go` for the exact order of operations.

## Quickstart

Run two Ollama instances serving the same model, so there's actually
something to route between:

```sh
OLLAMA_HOST=127.0.0.1:11434 ollama serve &
OLLAMA_HOST=127.0.0.1:11435 ollama serve &
ollama pull llama3
```

Install and run inferoute against them. The script downloads the latest
release binary for macOS or Linux into `~/.local/bin` and checks it against
the release's `checksums.txt`. If [cosign](https://docs.sigstore.dev) is
installed it also checks that `checksums.txt` was signed by this repo's
release workflow (with no release published it builds with `go install`
instead):

```sh
curl -fsSL https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/install.sh | sh
curl -O https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/config.example.json
inferouted -config config.example.json
```

Or build from source:

```sh
go build -o bin/inferouted ./cmd/inferouted
./bin/inferouted -config config.example.json
```

`config.example.json` already points at `:11434` and `:11435` for `llama3`.
Send it a request:

```sh
curl localhost:8081/v1/chat/completions \
  -d '{"model":"llama3","messages":[{"role":"user","content":"hi"}]}'
```

You'll get back whatever Ollama returns, unmodified — inferoute just picked
which of the two instances handled it:

```json
{"model":"llama3","message":{"role":"assistant","content":"..."}, ...}
```

Run it a few more times and kill one `ollama serve` process: the next
request fails over to the survivor instead of erroring. `/metrics` serves
Prometheus metrics, `/healthz` is a liveness probe, `/readyz` answers 503
while no backend can take traffic, `/v1/models` lists the
served models (OpenAI shape, for SDKs), `/v1/backends` reports each
backend's name, models, and current health, `/v1/config` reports the model
aliases and which features are enabled, `/v1/usage` reports the caller's
token budget when one is set, and `/docs` serves a full
documentation page straight from the running binary:

```sh
curl localhost:8081/v1/backends
# [{"name":"ollama-1","url":"http://localhost:11434","models":["llama3"],"healthy":true}, ...]
```

### No GPUs handy?

`scripts/local-stack.sh` builds and runs the gateway in front of two mock
inference backends (`scripts/mock-openai-backend`, which echoes prompts back
and can stream), so you can exercise routing, failover, streaming, and the
dashboard with nothing but Go installed:

```sh
./scripts/local-stack.sh          # gateway on :8091, Ctrl-C stops it
```

Or skip the local Go/Ollama install and run everything in containers:

```sh
docker compose up --build
```

That starts inferoute plus two Ollama containers (`docker-compose.yml`,
config in `config.docker.json`); `docker exec` into either Ollama container
to `ollama pull llama3` before sending traffic. Semantic caching and
Redis-backed rate limiting aren't included in the compose file — they need
NuclaDB and/or Redis running alongside it, see below.

### Container image and Kubernetes

Each release publishes a multi-arch image to
`ghcr.io/rakshit-gen/inferoute`, signed with cosign and carrying an SBOM and
build provenance. Release archives come with SPDX SBOMs and a signed
`checksums.txt`. To check the image:

```sh
cosign verify ghcr.io/rakshit-gen/inferoute:0.2.0 \
  --certificate-identity-regexp '^https://github.com/Rakshit-gen/inferoute/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

`deploy/helm/inferoute` is a Helm chart: the config lives in a Secret,
`/readyz` is the readiness probe, `shutdown_drain_delay` is `5s` so pods
leave the Service before they stop, and a PodDisruptionBudget keeps one
replica up. Put your backends under `config` in `values.yaml`:

```sh
helm install gw deploy/helm/inferoute -f my-values.yaml
```

### Deploy to Render

inferoute is a stateless HTTP proxy, so it deploys as a plain Render web
service built from `Dockerfile` — it doesn't need a database or persistent
disk itself:

1. **New > Web Service** on the [Render dashboard](https://dashboard.render.com),
   connect this repo, and pick **Docker** as the runtime. Render detects
   `Dockerfile` at the repo root automatically.
2. Set the health check path to `/healthz`.
3. Add your real `config.json` as a **Secret File** named `config.json`
   (Environment tab). Render mounts it at `/etc/secrets/config.json`, which
   is exactly what `Dockerfile`'s `CMD` points `-config` at by default — no
   start-command override needed.
4. Your backends (the Ollama/vLLM instances in that config) need to be
   reachable from Render's network — a `localhost` URL only works if
   inferoute and the backend are both running on your machine. Point it at
   a publicly reachable inference server, or run backend and gateway in the
   same private network.

Free-tier services spin down after 15 minutes of inactivity and take
30-60s to wake on the next request; the Starter plan keeps it always-on.

## CLI

The binary is `inferouted`:

```sh
./bin/inferouted -config path/to/config.json   # defaults to ./config.json
./bin/inferouted -config path/to/config.json -check   # validates and exits
./bin/inferouted -version                      # prints the version and exits
./bin/inferouted -h                            # prints usage and exits
```

There's no subcommand or interactive mode — it's a daemon: point it at a
config file, it starts listening, `Ctrl-C` (or `SIGTERM`) shuts it down
cleanly. A `SIGHUP` reloads the `backends` and `model_aliases` sections from
the same config file without restarting (`rate_limit`/`cache` settings are
not reloaded — those need a restart):

```sh
kill -HUP $(pgrep inferouted)
```

Everything else is controlled through the config file below or by calling
the HTTP API it serves.

## Configuration

Everything lives in one JSON file (see `config.example.json` for a working
one). Plain-English rundown of each section:

| Field | What it does |
|---|---|
| `listen_addr` | The address inferoute itself listens on, e.g. `:8081`. |
| `health_check_path`, `health_check_interval` | Which path to `GET` on each backend to check it's alive, and how often. Only a `2xx` counts as healthy. The default `/` works for Ollama; use `/health` for vLLM and SGLang. |
| `backends` | The list of servers to route to. Each entry is `{name, url, models, path_prefix, api_key, weight}` — `models` is the list of model names that backend can serve (two backends listing the same model get load-balanced between); `path_prefix` is prepended to the client's request path for backends that mount their API under a path (e.g. Groq's OpenAI-compatible endpoint lives under `/openai`, so `path_prefix: "/openai"` turns a client's `/v1/chat/completions` into `/openai/v1/chat/completions`); `api_key`, if set, is sent as that backend's `Authorization: Bearer` header, overriding whatever the client sent — for gatewaying a hosted provider behind a key callers shouldn't need to know; `weight` biases the `weighted` load-balancing strategy toward beefier backends (default 1, ignored by the other strategies). All optional. |
| `load_balancing` | How to pick a backend among the healthy ones for a model: `round_robin` (default, even rotation), `least_pending` (fewest in-flight requests: best when request durations vary a lot), `weighted` (random, biased by each backend's `weight`), or `prefix_affinity` (send a chat request to the backend that already served the longest part of its conversation, so the engine's prefix cache is reused). |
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
| `cors_origins` | Browser origins allowed to call the HTTP API directly. `["*"]` allows any origin; otherwise list each exactly. Empty by default, which allows none. The `web/` dashboard calls gateways from its server and does not need an entry. Non-browser clients send no `Origin` and are unaffected. |
| `api_keys` | Allowlist of bearer tokens. When non-empty, every `/v1/*` route and `/metrics` require a listed `Authorization: Bearer <key>` and answer `401` otherwise. `/healthz`, `/readyz` and `/docs` stay public. Empty (the default) leaves the gateway open. Values may use `${VAR}`. Reloaded on `SIGHUP`. An address that sends 20 bad keys in a minute gets `429` for the rest of that minute. |
| `trusted_proxies` | CIDR ranges of proxies whose `X-Forwarded-For` is believed when identifying a client. Empty by default, so the header is ignored. |
| `max_request_body_bytes` | Largest accepted request body. Defaults to 16 MiB. |
| `proxy_paths` | The paths forwarded to backends. Defaults to `/v1/chat/completions`, `/v1/completions` and `/v1/embeddings`; any other path under `/v1/` gets `404`, as does a path with escaped characters, so a backend's admin or file routes are never reachable through the gateway. |
| `max_concurrent_requests` | Requests handled at once before the gateway answers `503` with `Retry-After`. Defaults to 1024; `0` disables the limit. A request only takes a slot once its body has arrived, so slow uploads cannot hold slots. |
| `max_concurrent_per_caller` | Requests one caller (API key, or client IP without keys) may have in flight; more get `429`. `0`, the default, means no cap. |
| `upstream_timeout` | How long to wait for a backend's response headers, which for a non-streaming request is the whole generation. Defaults to `5m`. |
| `stream_idle_timeout` | Longest allowed gap between response chunks. Defaults to `2m`. |
| `shutdown_timeout` | How long running requests get to finish after `SIGTERM`. Defaults to `30s`. |
| `shutdown_drain_delay` | How long `/readyz` answers `503` after `SIGTERM` before the listener closes, so a load balancer stops sending traffic first. Defaults to `0s`; the Helm chart sets `5s`. |
| `tls_cert_file`, `tls_key_file` | Serve HTTPS directly from these PEM files. Both or neither. |
| `cache.ttl`, `cache.lookup_timeout` | How long an entry may be served (default `24h`, `0s` keeps it indefinitely) and the limit on the lookup made before each request (default `2s`). Expired entries are deleted from NuclaDB in the background. |
| `usage.budget_tokens`, `.budget_window` | Tokens (prompt + completion, as the backend reports them) each caller may use per window, e.g. `1000000` per `24h` (the default window). `0`, the default, means no budget. A caller is an API key, or a client IP when `api_keys` is empty. Windows line up with the Unix epoch, so every instance agrees on when they reset. |
| `usage.redis_addr` | Leave empty to count budgets per instance. Set to a Redis `host:port` or `redis://` URL to share them across instances. If Redis goes down, each instance counts on its own until it is back and then writes what it counted into Redis. `inferoute_redis_fallback{component}` is 1 during an outage. |
| `usage.fail_closed` | With `usage.redis_addr` set, answer `503 token_budget_unavailable` while Redis is down instead of counting per instance. Off by default. |
| `usage.default_reserve_tokens` | Completion tokens reserved for a request that sets no `max_tokens`. Defaults to 1024. |
| `redis_timeout` | Limit on each Redis call made for rate limits and budgets. Defaults to `250ms`. |
| `usage.stream_usage` | Add `stream_options.include_usage` to streaming requests so they report usage and get metered. Always on while a budget is set. Off by default, because the client then gets one extra final chunk with an empty `choices` list (what OpenAI sends when you ask for usage). |

Every field has a sane default except `backends`, which is required.

## Features

- **Routing + failover**: reads `model` from the request body (resolved
  through `model_aliases` first, if configured), picks a healthy backend
  registered for it, and tries a different one (up to 3 attempts) only when
  the first could not have done the work: no connection could be made, or it
  answered 429, 502, 503 or 504. Once a backend has the request, inferoute
  never sends it anywhere else, so a generation is never paid for twice: a
  backend that takes longer than `upstream_timeout` gets the client a `504`,
  and a `500` is passed straight back. Retries are capped at about 20% of
  traffic (plus a burst of 10), so a fleet that is failing everything is not
  hit with three times its load. A connection failure takes the backend out
  for 15 seconds. Three 5xx responses in a row do the same, but failed
  requests can never take out more than a third of the backends or the last
  healthy one for a model, since a request can make an engine fail on
  purpose. A 429, a slow generation or a client disconnect never counts
  against a backend. If a stream breaks after it has started, the client
  connection is aborted so the truncation is visible.
- **Load balancing** (`load_balancing` in config): how the healthy backends
  for a model share traffic.
  - `round_robin` (default): even rotation. Best when every backend is the
    same size and requests cost about the same.
  - `least_pending`: send each request to the backend with the fewest
    in-flight requests right now, per unit of `weight`. Best when request durations vary a lot
    (a long generation on one backend won't keep drawing new requests to
    it) or when backends have uneven capacity.
  - `weighted`: random, biased by each backend's `weight` (default 1). Put
    a bigger `weight` on the bigger box, e.g. `weight: 4` on an 8×A100 node
    next to `weight: 1` on a single-GPU one.
  - `prefix_affinity`: for engines with prefix caching (vLLM, SGLang,
    llama.cpp). Every turn of a chat resends the earlier messages, and the
    backend that served the last turn still has their KV cache. inferoute
    hashes each prefix of the `messages` array and remembers which prefixes
    it sent to each backend. A request goes to the backend that has seen its
    longest prefix, as long as that backend has no more than 1.25x the
    average in-flight requests. Past that it goes to the next best backend
    (consistent hashing with bounded loads), so one shared system prompt
    can't pin all traffic to one box. A match on the system prompt alone
    doesn't count. Ties go to a hash of the conversation's opening (through
    its first user message), among backends within one request of the least
    busy, so gateway replicas that share no state still agree on where a
    conversation lives, and a reload keeps what each backend has seen.
    Requests without `messages` use `least_pending`.
- **Streaming**: SSE responses are flushed to the client chunk-by-chunk as
  the backend produces them, not buffered.
- **Model aliasing** (`model_aliases` in config): let callers request a
  model name your backends don't actually use (e.g. `gpt-4`) and route it to
  one they do.
- **Rate limiting** (`rate_limit` in config): per-API-key token bucket
  (`Authorization: Bearer <key>`, falling back to remote IP). 429 over the
  limit. In-process by default; set `rate_limit.redis_addr` to share the
  limit across multiple inferoute instances behind a load balancer instead.
- **API-key auth** (`api_keys` in config): an allowlist of bearer tokens.
  Non-empty means `/v1/*` and `/metrics` require a listed key (401
  otherwise); empty leaves the gateway open. Reloaded on `SIGHUP`.
- **Response caching** (`cache` in config): chat requests, streaming
  included, are looked up in NuclaDB and a stored answer is replayed with a
  new `id` and `created`. By default only an identical conversation hits; in
  `semantic` mode the prompt is embedded and a close match with the same last
  user message hits. Misses are stored after the backend responds. Entries
  are private to the caller, specific to the model and parameters, hold no
  plaintext prompt, and are deleted after `cache.ttl`. Requests that offer
  the model tools are never cached, since their answer is an action.
  `Cache-Control: no-store` or `no-cache` skips the cache.
- **Config hot-reload**: `SIGHUP` reloads `backends`, `load_balancing`,
  `model_aliases`, `api_keys` and the health-check settings from the config file without dropping in-flight requests or restarting
  the process. A backend that keeps its name and URL keeps its health,
  ejection, in-flight count and prefix memory.
- **Token accounting** (`usage` in config): inferoute reads the `usage`
  object backends return, from the JSON body or the final SSE chunk, without
  buffering the stream. `/metrics` counts prompt and completion tokens per
  model, backend and caller. With `usage.budget_tokens` set, a caller who has
  used their budget for the window gets `429 token_budget_exceeded` with
  `Retry-After` set to the reset, and `GET /v1/usage` tells a caller where
  they stand. Each request reserves its prompt (estimated at four characters
  a token) plus `max_tokens` (or `usage.default_reserve_tokens`) up front, in
  one atomic step, so a burst of concurrent requests can overshoot a budget by
  at most one request. When the request ends the reservation is replaced by
  the real usage. A response that reports no usage, or a stream cut off
  before its usage chunk (including by the client hanging up), is charged an
  estimate: the prompt plus the text that was sent. These show up in
  `inferoute_unmetered_responses_total{reason}`.
- **Introspection**: `/v1/models` (OpenAI-compatible model list),
  `/v1/backends` (every backend's name, URL, models, health),
  `/v1/config` (aliases and which features are on), and `/v1/usage` (the
  caller's token budget, used, remaining, and reset time).
- **Metrics** (`/metrics`): request count by model/backend/status, request
  latency histogram by model, backend health and in-flight requests, failovers,
  rejected requests, tokens used, and cache lookups and writes. The `caller`
  label on `inferoute_tokens_total` is the first 12 hex characters of the
  key's SHA-256 (`printf %s "$KEY" | sha256sum | cut -c1-12`), or
  `anonymous`. Point Prometheus or Grafana
  at it.
- **Operations**: JSON logs with one access-log line per request, an
  `X-Request-Id` on every response that is also sent to the backend, graceful
  shutdown, and load shedding at `max_concurrent_requests`.

## Benchmarks

Measured with `cmd/loadtest` (`go run ./cmd/loadtest`), which drives the
real proxy pipeline — API-key auth → rate limit → model resolution →
backend selection → forward — against mock OpenAI-compatible backends.
Everything runs on one dev machine (load generator, mock backends, and
gateway all sharing the same CPU cores), so treat absolute numbers as
directional; the shape (small fixed overhead, free auth/limiting,
lossless failover) is the finding. 64 connections, closed loop, medians of
3 runs.

**Routing overhead** — direct to a near-zero-latency backend vs. through
inferoute (round-robin over 1 backend):

| | Requests/sec | p50 | p90 | p99 |
|---|---|---|---|---|
| Direct to backend (gateway bypassed)          | ~140,000 | 0.4 ms | 0.8 ms | 1.6 ms |
| Through inferoute                              | ~65,000 (peak 80k) | 0.9 ms | 1.6 ms | 2.9 ms |
| + API-key auth                                 | ~62,000 | 0.9 ms | 1.6 ms | 2.9 ms |
| + rate limit (in-process token bucket)         | ~64,000 | 0.9 ms | 1.6 ms | 2.9 ms |
| + rate limit (Redis, shared across instances)  | ~35,000 | 1.9 ms | 2.4 ms | 3.3 ms |

Proxy overhead over a direct call: **+0.5 ms p50, +1.2 ms p99** — real, but
small next to actual inference latency (hundreds of ms to seconds).
API-key auth and the in-process limiter are effectively free; the
Redis-backed limiter costs one round trip per request (~half the
throughput, still 35k/s).

**Failover** — two backends, round-robin, one hard-killed mid-load:
**0 failed requests** across ~700k (the handful of requests in flight to
the dead backend when it dropped retry onto the survivor and still return
200). Recovery is immediate — no request fails after the kill.

```bash
go run ./cmd/loadtest -conns 64 -duration 20s   # add REDIS_ADDR for the shared-limiter row
```

**Prefix affinity**: `go run ./cmd/loadtest -affinity -conns 32` runs 400
six-turn conversations, 32 at a time, through each strategy against 4 mock
engines. Each mock engine models a prefix cache: it keeps an LRU of 512
message prefixes, charges 20 ms per request plus 25 ms per 1000 prompt
characters it has not cached, and runs 8 requests at once (more queue).
That is a model of vLLM-style prefix caching, not a GPU measurement; it
shows how much of each prompt lands on a backend that already has it.
Medians of 5 runs:

| Distinct conversations | Prefix hit | Mean | p50 | p99 | Busiest backend |
|---|---|---|---|---|---|
| `round_robin`     | 71.5% | 52.6 ms | 44.9 ms | 115 ms  | 25.0% |
| `least_pending`   | 83.1% | 37.5 ms | 26.7 ms | 109 ms  | 25.6% |
| `prefix_affinity` | 93.5% | 28.9 ms | 27.0 ms | 52.2 ms | 25.3% |

| Same opening messages in every conversation | Prefix hit | Mean | p50 | p99 | Busiest backend |
|---|---|---|---|---|---|
| `round_robin`     | 78.9% | 44.8 ms | 42.3 ms | 100 ms  | 25.0% |
| `least_pending`   | 86.6% | 34.6 ms | 26.5 ms | 91.9 ms | 25.5% |
| `prefix_affinity` | 94.8% | 27.6 ms | 26.4 ms | 52.2 ms | 26.8% |

The p99 of the second table moved from 46.2 ms to 52.2 ms when ties stopped
going to the least busy backend, the cost of replicas agreeing. With three
gateway replicas and each turn sent to one at random, 94 to 97% of
follow-up turns reached the backend that served the previous one (3 runs of
100 six-turn conversations against local mock backends; random placement
would give 33%), and 30 of 30 conversations stayed put across a `SIGHUP`.

The hit rates for the other strategies are high because the ~2 KB system
prompt is shared and quickly cached everywhere; the difference is in the
conversation turns. `prefix_affinity` halves p99 because a turn rarely
pays for re-reading its whole history, and the busiest backend still takes
about a quarter of the traffic. A first version that hashed only a
conversation's opening messages was worse than `least_pending` on the
second workload (every conversation got the same key), which is why it now
matches the longest prefix instead.

**Semantic cache** — a backend with an artificial 700ms delay (standing in
for real LLM inference time) behind a NuclaDB-backed cache, 20 trials each:

| | Mean latency |
|---|---|
| Cache miss (unique prompt, hits the backend) | 705.7ms |
| Cache hit (repeated prompt, served from NuclaDB) | 0.80ms |

**~880x faster on a hit** — confirmed via the `X-Inferoute-Cache: hit`
response header on all 20 hit requests, not inferred from timing alone.

## Semantic cache setup notes

Two things that will silently misbehave if you get them wrong, found by
actually running this against a real NuclaDB instance rather than trusting
the proto docs:

- **`nucladbd -dim` must match your embedding model's output size.**
  NuclaDB is started with a fixed vector dimension for the whole database;
  point `cache.embedding_model` at a model that produces vectors of that
  exact length, or inserts will be rejected.
- **`cache.max_distance`, not a similarity threshold.** NuclaDB's cosine
  "score" is `1 - cosine_similarity` — a *distance*, where `0` means
  identical and larger means further apart. `max_distance` is compared
  directly against that: a smaller number means a stricter match. This is
  the opposite of what "similarity threshold" naming would suggest, which
  is exactly the bug the first version of this cache had — verified and
  fixed by round-tripping identical and different prompts against a live
  NuclaDB instance and checking the actual scores returned, not by
  reasoning about it from the proto file.

## Upgrading

These defaults changed and can affect an existing deployment:

- With `api_keys` set, `/v1/models`, `/v1/backends`, `/v1/config` and `/metrics`
  now need a key. Give Prometheus one through `authorization` in its scrape config.
- `cors_origins` now defaults to no origins. List the ones you need.
- Unknown config fields are rejected at startup. Run `inferouted -check` first.
- When every backend fails, the client gets the last backend's real status and
  body instead of a generic `502`.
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
- The dashboard refuses private gateway addresses in production unless
  `ALLOW_PRIVATE_GATEWAYS=true`, and only `org:admin` can change an
  organization's connections.

## Status

Working end-to-end, verified against real binaries (not just unit tests):
routing, round-robin, health-checked failover, streaming passthrough,
model aliasing, `SIGHUP` config reload, `/v1/backends` introspection,
per-key rate limiting (both in-process and Redis-backed), prefix-affinity
routing, token metering and per-key budgets (including a stream that never
asked for usage), and NuclaDB-backed
semantic caching — including caching a streaming response and replaying it
on a hit — with real cache-hit/cache-miss behavior confirmed against a live
NuclaDB instance and real Redis, not fakes.

Not yet built: true latency-aware routing
(`least_pending` approximates it), and sharing `prefix_affinity`'s prefix memory
across gateway instances (replicas agree through hashing instead).

See tests in `internal/backend`, `internal/proxy`, `internal/cache`, and
`internal/ratelimit` for the behavior that's actually verified.
