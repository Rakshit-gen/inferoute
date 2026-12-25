# inferoute

[![ci](https://github.com/Rakshit-gen/inferoute/actions/workflows/ci.yml/badge.svg)](https://github.com/Rakshit-gen/inferoute/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/Rakshit-gen/inferoute)](https://github.com/Rakshit-gen/inferoute/releases)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Website and dashboard frontend designed by [Manya](https://www.linkedin.com/in/manya-srivastava-2b0983293/).

A small Go gateway that sits in front of your own LLM servers (vLLM, SGLang,
llama.cpp, Ollama) and makes several of them look like one OpenAI endpoint.

It picks a healthy backend for each request, keeps a conversation on the
backend that already has its KV cache, streams responses through without
buffering, and can enforce per-key rate limits and token budgets. One binary
and one JSON file; Redis and NuclaDB are optional.

```
client ──► inferoute ──► vllm-a  (llama3)
 (OpenAI       │   └───► vllm-b  (llama3)
  SDK)         └───────► ollama  (embeddings)
```

What it is not: it does not translate between provider APIs the way LiteLLM
does. Backends have to speak the OpenAI API already. It forwards
`/v1/chat/completions`, `/v1/completions` and `/v1/embeddings` and leaves the
body alone.

## Quick start

```sh
curl -fsSL https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/install.sh | sh
curl -O https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/config.example.json
inferouted -config config.example.json
```

The example config expects two Ollama servers on `:11434` and `:11435`
serving `llama3`:

```sh
OLLAMA_HOST=127.0.0.1:11434 ollama serve &
OLLAMA_HOST=127.0.0.1:11435 ollama serve &
ollama pull llama3

curl localhost:8081/v1/chat/completions \
  -d '{"model":"llama3","messages":[{"role":"user","content":"hi"}]}' -i
```

The `X-Inferoute-Backend` header says which server answered. Kill one of
the Ollama processes and keep sending; requests move to the other one.

No GPU? `./scripts/local-stack.sh` runs the gateway in front of two mock
backends that echo prompts back (streaming works too), on `:8091`.

The install script verifies the release against `checksums.txt`, and also
checks its cosign signature if you have cosign installed. You can also build
from source with `go build ./cmd/inferouted`, or run
`docker compose up --build` for inferoute plus two Ollama containers.

## Features

**Routing.** Requests are routed on the `model` field, after
`model_aliases` (so `gpt-4o-mini` can mean `llama3`). Five strategies:
`round_robin`, `least_pending`, `weighted`, `prefix_affinity` and
`least_latency`.

**Latency-aware routing.** `least_latency` keeps a peak-EWMA of each
backend's time to first byte (a slow response counts at once, a fast one
pulls the average down over about 10 seconds), multiplies it by the
requests already queued there, and picks the cheaper of two random
backends. A backend that slows down because its GPU is shared or its
batch is full loses traffic within a few requests, without being marked
down. A backend that times out is charged the full timeout, so hanging is
never cheaper than answering.

**Prefix affinity.** Every chat turn resends the whole conversation, and the
backend that served the last turn still has it in its prefix cache.
inferoute remembers which message prefixes went where and sends the next
turn back to the same place, unless that backend has more than 1.25x the
average load. Separate gateway replicas nearly always make the same choice
without sharing any state. In the benchmark below this halves p99.

**Model fallbacks.** `model_fallbacks` names models to use while every
backend for the requested one is down, for example the 8B model while the
70B pool restarts. The response says so in `X-Inferoute-Fallback`, and a
key can only fall back to models it is allowed to use.

**Failover that does not double-bill.** A request is tried on another
backend only if the first one did not start on it (connection refused, 429,
503). Once a backend may have a request, it keeps it: a timeout gets you a
504, and a 502 or 504 from a proxy in front of the engine is passed on,
instead of a second generation somewhere else.
Retries are capped at about 20% of traffic so a sick fleet is not hit three
times as hard.

**Admission queue.** Past `max_concurrent_requests`, requests can wait in a
bounded queue instead of getting an instant 503. Keys with a higher
`priority` go first, and within one priority callers take turns, so a batch
job with 500 queued requests does not make an interactive user wait behind
all of them. When the queue is full, a higher-priority request pushes out
the newest lowest-priority one.

**Health checks.** A background probe on each backend; only a `2xx` counts.
Repeated failures eject a backend for a while, but never more than a third
of them, and never the last one for a model.

**Rate limits and token budgets.** Token-bucket limits per API key, and
token budgets per key per window. Each key can carry its own limits, a
model allowlist and a name that labels its token metrics, so an intern key
can be held to the 8B model at 1 req/s while a batch job gets a larger
budget. Budgets reserve `max_tokens` before the
request is sent, so a burst of parallel requests cannot blow far past the
limit, then settle to what the backend reported. Both can be shared across
replicas through Redis. If Redis goes away, each replica counts on its own
from the last shared count and writes what it counted back later, without
charging a request twice when a reply was lost. Set `usage.fail_closed` to answer 503
on budgeted requests instead.

**Response cache (optional).** Stores responses in
[NuclaDB](https://github.com/Rakshit-gen/NuclaDB), scoped per caller. The
default is exact match. `semantic` mode also matches earlier turns that are
worded differently, but the last user message still has to be identical.
Prompts are never stored, and responses can be encrypted.

**Operations.** Prometheus `/metrics` with time to first byte, the gap
between stream chunks and output tokens per second per backend.
OpenTelemetry traces over OTLP, where each backend attempt is a span and
the backend gets a `traceparent` for it. JSON access logs with a
`trace_id`, `X-Request-Id`, `/healthz` and `/readyz`, a drain delay on
`SIGTERM`, config reload on `SIGHUP`, and TLS. With an `admin_key`,
`/admin/` can drain a backend before you restart it, reload the config and
report what went wrong, and show every backend's state. There is also a
documentation page at `/docs`, served by the binary itself.

## Configuration

```json
{
  "listen_addr": ":8081",
  "health_check_path": "/health",
  "load_balancing": "prefix_affinity",
  "backends": [
    {"name": "vllm-a", "url": "http://10.0.0.11:8000", "models": ["llama3"]},
    {"name": "vllm-b", "url": "http://10.0.0.12:8000", "models": ["llama3"]}
  ],
  "api_keys": [
    "${INFEROUTE_KEY}",
    {"key": "${BATCH_KEY}", "name": "batch", "models": ["llama3"],
     "rate_limit": {"requests_per_second": 2, "burst": 4},
     "budget_tokens": 5000000, "max_concurrent": 16}
  ]
}
```

Every field is described in [docs/configuration.md](docs/configuration.md).
Check a file before deploying it with `inferouted -check -config config.json`.

## Deploying

- **Container**: `ghcr.io/rakshit-gen/inferoute`, multi-arch, signed with
  cosign, with SBOM and provenance attached.

  ```sh
  cosign verify ghcr.io/rakshit-gen/inferoute:0.4.0 \
    --certificate-identity-regexp '^https://github.com/Rakshit-gen/inferoute/' \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com
  ```

- **Kubernetes**: `helm install gw deploy/helm/inferoute -f values.yaml`.
  The chart keeps the config in a Secret, uses `/readyz` for readiness,
  waits 5s after `SIGTERM` so the pod leaves the Service before it stops,
  and has a PodDisruptionBudget. Give a backend `"discover": "dns"` and a
  headless Service URL, and each pod becomes its own backend as it scales.
  With the Prometheus Operator, `metrics.serviceMonitor`,
  `metrics.prometheusRule` and `metrics.grafanaDashboard` add scraping, six
  alerts (no healthy backend, a backend out for 15 minutes, 5xx share,
  slow first byte, shedding, Redis unreachable) and a Grafana dashboard.
- **Render**: create a Docker web service from this repo, set the health
  check to `/healthz`, and upload your config as a Secret File named
  `config.json`. The image reads `/etc/secrets/config.json` by default. On
  the free tier the service sleeps after 15 minutes and takes 30 to 60s to
  wake.

## Dashboard

`web/` is a Next.js dashboard. You sign in, add your gateways, and it shows
backend health, traffic, latency and cache hits. It also has a playground
that shows which backend answered. See [web/README.md](web/README.md).

## Benchmarks

All numbers come from `cmd/loadtest` on one dev machine, with the load
generator, the mock backends and the gateway sharing the same cores. Use
them to compare one row with another, not as absolute capacity.

**Overhead** (64 connections, near-zero-latency backend, medians of 3 runs):

| | Requests/sec | p50 | p90 | p99 |
|---|---|---|---|---|
| Direct to backend                       | ~140,000 | 0.4 ms | 0.8 ms | 1.6 ms |
| Through inferoute                        | ~65,000 (peak 80k) | 0.9 ms | 1.6 ms | 2.9 ms |
| + API-key auth                           | ~62,000 | 0.9 ms | 1.6 ms | 2.9 ms |
| + rate limit, in-process                 | ~64,000 | 0.9 ms | 1.6 ms | 2.9 ms |
| + rate limit, Redis                      | ~35,000 | 1.9 ms | 2.4 ms | 3.3 ms |

The gateway adds about 0.5 ms at p50 and 1.2 ms at p99, which is small next
to inference itself. The Redis limiter adds one round trip per request.

**Failover**: two backends, one killed mid-run, 0 failed requests out of
about 700k.

**Prefix affinity** (`go run ./cmd/loadtest -affinity -conns 32`): 400
six-turn conversations against 4 mock engines. Each one keeps an LRU of 512
prefixes and charges 20 ms per request plus 25 ms per 1000 uncached prompt
characters, 8 requests at a time. That models vLLM-style prefix caching.
It is not a GPU measurement. Medians of 5 runs:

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

With three gateway replicas and each turn sent to a random one, 94 to 97%
of follow-up turns reached the backend that served the previous turn
(random placement would give 33%). 30 of 30 conversations stayed put across
a `SIGHUP`. Making replicas agree cost a little: p99 in the second table
went from 46.2 ms to 52.2 ms.

The other strategies still score high hit rates because the ~2 KB system
prompt ends up cached everywhere. The gap is in the conversation turns.

**One slow backend** (`go run ./cmd/loadtest -latency`): 4 mock backends
with 8 slots each and 40 ms per request, except one that takes 160 ms. That
is a backend sharing its GPU, or a node with thermal throttling. Medians of
5 runs, 8 s each:

| 24 connections | Requests/sec | p50 | p90 | p99 | Sent to the slow one |
|---|---|---|---|---|---|
| `round_robin`   | 196 | 41.1 ms | 360 ms  | 441 ms | 25.0% |
| `least_pending` | 473 | 41.3 ms | 42.0 ms | 161 ms | 7.9% |
| `least_latency` | 519 | 40.5 ms | 41.4 ms | 161 ms | 4.0% |

| 48 connections | Requests/sec | p50 | p90 | p99 | Sent to the slow one |
|---|---|---|---|---|---|
| `round_robin`   | 197 | 41.2 ms | 842 ms  | 925 ms | 25.0% |
| `least_pending` | 624 | 80.9 ms | 82.5 ms | 322 ms | 8.0% |
| `least_latency` | 622 | 80.7 ms | 82.2 ms | 161 ms | 6.1% |

At 24 connections the fast backends have room, so `least_latency` sends
half as much to the slow one and gets 10% more throughput. At 48 every
backend is full and throughput is the same, but `least_pending` still
queues some requests behind the slow backend and doubles p99. Run-to-run
spread was under 2% on requests/sec.

**Cache** (measured on 0.1.0, backend delayed 700 ms, 20 trials): a miss
took 705.7 ms and a hit 0.80 ms. Hits were confirmed with the
`X-Inferoute-Cache: hit` header, not inferred from timing.

## Limitations

- Prefix memory lives in each replica. Replicas agree by hashing, not by
  sharing what they have seen.
- Token counts for responses without a `usage` object are estimates (four
  characters per token).

## Testing

```sh
go test -race ./...                                   # unit tests; Redis on :6379 enables a few more
go test -tags e2e -run E2E ./cmd/inferouted           # builds the binary, drives it with signals and /admin
go test -run '^$' -fuzz FuzzMeterSplitAnywhere ./internal/usage
```

The e2e test checks that `SIGHUP` reloads, a broken config is refused
without dropping the running one, a drained backend gets no traffic, and
`SIGTERM` waits for an open stream to finish. Fuzz tests cover the usage
meter, the cache's message parser and the id rewrite on cached replies;
the last one found that whitespace around a JSON line was dropped.

## Upgrading

Read [CHANGELOG.md](CHANGELOG.md). 0.2.0 changed several defaults (health
checks need a `2xx`, only `proxy_paths` are forwarded, a backend `500` is no
longer retried, and the cache is exact by default).
0.3.0 keeps 0.2.0 configs working as they are; building from source now
needs Go 1.26. 0.4.0 stops retrying a backend's `502` and `504`, refuses
bodies with repeated fields and starts with a cold cache; see the changelog.

## Credits

The frontend (website, docs and dashboard) was designed by [Manya](https://www.linkedin.com/in/manya-srivastava-2b0983293/).

## License

MIT
