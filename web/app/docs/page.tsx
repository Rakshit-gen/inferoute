import Link from 'next/link'
import { Lifecycle, TokenBucket } from '@/components/docs-fx'
import { CodeBlock, DocsNav, type NavGroup } from '@/components/docs-ui'

const GITHUB = 'https://github.com/Rakshit-gen/inferoute'

/* ------------------------------------------------------------ building blocks */

function slug(s: React.ReactNode) {
  return String(s).toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/(^-|-$)/g, '')
}

function H2({ id, children }: { id: string; children: React.ReactNode }) {
  return (
    <h2 id={id} className="group mt-16 scroll-mt-8 border-t border-line pt-12 font-display text-[36px] font-medium leading-[1.05] tracking-[-0.035em] text-ink">
      <a href={`#${id}`} className="relative">
        {children}
        <span aria-hidden className="ml-2 text-ink-dim opacity-0 transition-opacity group-hover:opacity-100">
          #
        </span>
      </a>
    </h2>
  )
}

function H3({ children, id }: { children: React.ReactNode; id?: string }) {
  const i = id ?? slug(children)
  return (
    <h3 id={i} className="group mt-10 scroll-mt-8 font-display text-[22px] font-medium tracking-[-0.02em] text-ink">
      <a href={`#${i}`}>
        {children}
        <span aria-hidden className="ml-1.5 text-ink-dim opacity-0 transition-opacity group-hover:opacity-100">
          #
        </span>
      </a>
    </h3>
  )
}

function P({ children }: { children: React.ReactNode }) {
  return <p className="mt-4 text-[16px] leading-[1.75] text-ink-body">{children}</p>
}

function A({ href, children }: { href: string; children: React.ReactNode }) {
  const cls = 'font-medium text-route underline decoration-route/30 underline-offset-[3px] transition-colors hover:decoration-route'
  return href.startsWith('/') ? (
    <Link href={href} className={cls}>
      {children}
    </Link>
  ) : (
    <a href={href} className={cls}>
      {children}
    </a>
  )
}

function Code({ children }: { children: React.ReactNode }) {
  return <code className="rounded-md border border-line bg-panel-2 px-1.5 py-px font-mono text-[0.84em] [overflow-wrap:anywhere] [white-space:normal] text-ink">{children}</code>
}

function List({ children, ordered }: { children: React.ReactNode; ordered?: boolean }) {
  const cls = 'mt-4 space-y-2.5 pl-6 text-[16px] leading-[1.75] text-ink-body marker:text-ink-dim'
  return ordered ? <ol className={`${cls} list-decimal`}>{children}</ol> : <ul className={`${cls} list-disc`}>{children}</ul>
}

function B({ children }: { children: React.ReactNode }) {
  return <strong className="font-semibold text-ink">{children}</strong>
}

const CALLOUT = {
  note: { label: 'Note', cls: 'border-transparent bg-panel-2', tint: 'text-route', d: 'M10 6.5v.01M10 9v4.5M10 18a8 8 0 1 0 0-16 8 8 0 0 0 0 16Z' },
  warning: { label: 'Warning', cls: 'border-warn/40 bg-warn/[0.08]', tint: 'text-warn', d: 'M10 7.5v3.5M10 13.5v.01M8.6 3.2 2.3 14.5A1.6 1.6 0 0 0 3.7 17h12.6a1.6 1.6 0 0 0 1.4-2.5L11.4 3.2a1.6 1.6 0 0 0-2.8 0Z' },
  tip: { label: 'Tip', cls: 'border-transparent bg-panel-2', tint: 'text-route', d: 'M7.5 15h5M8 17.5h4M10 2.5a5.5 5.5 0 0 0-3 10.1V14h6v-1.4a5.5 5.5 0 0 0-3-10.1Z' },
}

function Callout({ type = 'note', title, children }: { type?: keyof typeof CALLOUT; title?: string; children: React.ReactNode }) {
  const c = CALLOUT[type]
  return (
    <div className={`mt-6 rounded-[18px] border px-6 py-5 ${c.cls}`}>
      <div className={`flex items-center gap-2 text-[14.5px] font-semibold ${c.tint}`}>
        <svg viewBox="0 0 20 20" className="h-[18px] w-[18px] shrink-0" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
          <path d={c.d} />
        </svg>
        {title ?? c.label}
      </div>
      <div className="mt-1.5 space-y-2 text-[15px] leading-7 text-ink-body">{children}</div>
    </div>
  )
}

/** Reference rows: a monospace name on the left, what it does on the right. */
function Fields({ items }: { items: [string, React.ReactNode][] }) {
  return (
    <dl className="mt-5 divide-y divide-line border-y border-line">
      {items.map(([term, desc]) => {
        const required = term.includes('(required)')
        const names = term.replace(' (required)', '').split(', ')
        return (
          <div key={term} className="grid gap-2 py-4 md:grid-cols-[15rem_minmax(0,1fr)] md:gap-6">
            <dt className="flex flex-wrap items-start gap-1.5">
              {names.map((n) => (
                <code key={n} className="break-all font-mono text-[13.5px] font-medium text-ink">
                  {n}
                </code>
              ))}
              {required && <span className="rounded-full bg-alert/10 px-2 py-px text-[11.5px] font-medium text-alert">required</span>}
            </dt>
            <dd className="text-[15px] leading-7 text-ink-body">{desc}</dd>
          </div>
        )
      })}
    </dl>
  )
}

/** API endpoints: method badges, then the path, then what it does. */
function Endpoints({ items }: { items: [string, React.ReactNode][] }) {
  return (
    <div className="mt-5 overflow-hidden rounded-[18px] border border-line">
      {items.map(([sig, desc], i) => {
        const parts = sig.split(', ')
        return (
          <div key={sig} className={`px-5 py-4 ${i ? 'border-t border-line' : ''}`}>
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
              {parts.map((p) => {
                const [m, ...rest] = p.split(' ')
                const method = m === 'GET' || m === 'POST' ? m : null
                return (
                  <span key={p} className="inline-flex items-center gap-2">
                    {method && (
                      <span className={`rounded-md px-1.5 py-0.5 font-mono text-[11px] font-semibold ${method === 'GET' ? 'bg-ok/10 text-ok' : 'bg-route/10 text-route'}`}>
                        {method}
                      </span>
                    )}
                    <code className="font-mono text-[13.5px] font-medium text-ink">{method ? rest.join(' ') : p}</code>
                  </span>
                )
              })}
            </div>
            <p className="mt-2 text-[15px] leading-7 text-ink-body">{desc}</p>
          </div>
        )
      })}
    </div>
  )
}

function Table({ head, rows }: { head: string[]; rows: React.ReactNode[][] }) {
  return (
    <div className="mt-5 overflow-x-auto rounded-[18px] border border-line">
      <table className="w-full text-[14px]">
        <thead className="bg-panel-2/70">
          <tr className="text-[13px] text-ink-dim">
            {head.map((h, i) => (
              <th key={h || i} className={`whitespace-nowrap px-4 py-2.5 font-medium ${i ? 'text-right' : 'text-left'}`}>
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, r) => (
            <tr key={r} className="border-t border-line">
              {row.map((cell, i) => (
                <td key={i} className={i ? 'mono-num whitespace-nowrap px-4 py-2.5 text-right text-ink-body' : 'whitespace-nowrap px-4 py-2.5 text-ink'}>
                  {cell}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function Steps({ children }: { children: React.ReactNode }) {
  return <ol className="docs-steps mt-6 border-l border-line pl-8">{children}</ol>
}

function Step({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <li className="relative pb-10 last:pb-2">
      <h3 id={slug(title)} className="scroll-mt-8 font-display text-[20px] font-medium tracking-[-0.02em] text-ink">
        {title}
      </h3>
      {children}
    </li>
  )
}

/* ------------------------------------------------------------ content */

const nav: NavGroup[] = [
  { title: 'Getting started', items: [['overview', 'Overview'], ['why', 'Why use it'], ['quickstart', 'Quickstart']] },
  { title: 'Core concepts', items: [['lifecycle', 'Request lifecycle'], ['concepts', 'Glossary']] },
  { title: 'Reference', items: [['config', 'Configuration'], ['api', 'HTTP API'], ['headers', 'Response headers'], ['metrics', 'Metrics']] },
  {
    title: 'Guides',
    items: [['reload', 'Reload without downtime'], ['rate-limiting', 'Rate limiting'], ['caching', 'Response caching'], ['deploying', 'Deploy to production'], ['dashboard', 'Use this dashboard']],
  },
  { title: 'More', items: [['benchmarks', 'Benchmarks'], ['limits', 'Limitations']] },
]

const concepts: [string, React.ReactNode][] = [
  [
    'Backend',
    'One inference server inferoute forwards requests to: an Ollama process, a vLLM server, a hosted provider like OpenAI or Groq, anything that speaks the OpenAI chat-completions API. You list your backends in the config file.',
  ],
  [
    'Model',
    'The name a caller puts in the "model" field of the request body, for example "llama3". Each backend declares which models it can serve. inferoute uses that field to decide where a request can go.',
  ],
  [
    'Model alias',
    'A rename. If your callers expect "gpt-4" but your servers actually run "llama3:70b", an alias ({"gpt-4": "llama3:70b"}) lets the request come in as "gpt-4" and get routed as "llama3:70b". Nothing about the caller changes.',
  ],
  [
    'Routing',
    'Choosing which backend handles a given request. inferoute looks at the model, filters to the backends that serve it and are currently healthy, and picks one.',
  ],
  [
    'Load balancing',
    'The rule for picking among a model\'s healthy backends, set by "load_balancing" in the config. round_robin (default) spreads requests evenly, one after another. least_pending sends each request to the backend with the fewest in-flight right now. weighted picks at random, biased by each backend\'s "weight". prefix_affinity sends a chat request to the backend that already served the longest part of its conversation, so the engine\'s prefix cache is reused, unless that backend is running more than 1.25x the average load. least_latency compares two random backends by their recent time to first byte times the requests queued there, and takes the cheaper one.',
  ],
  [
    'Failover',
    'inferoute tries another backend (up to three attempts) only when the first one never started on the request: the connection was refused, or it answered 429 or 503. Once a backend may have the request, it keeps it, so a generation is never paid for twice: a backend that runs past upstream_timeout gets the caller a 504, and a 500, 502 or 504 from the backend is passed straight back. Retries are capped at about 20% of traffic.',
  ],
  [
    'Health check',
    'A background loop that sends a plain GET to each backend on a path and interval you configure. Only a 2xx counts as healthy. A backend that fails is taken out of rotation until it recovers, so failover usually happens before a caller ever sees an error.',
  ],
  [
    'Rate limit (token bucket)',
    'A cap on how fast one caller can send requests. Each API key gets a bucket that refills at a steady rate (requests_per_second) and holds a small reserve (burst). A request takes one token; when the bucket is empty the caller gets HTTP 429 until it refills.',
  ],
  [
    'Response cache',
    'An optional cache of chat responses in NuclaDB. In exact mode (the default) only an identical conversation from the same caller is served from storage. In semantic mode earlier turns may be worded a little differently, but the last user message must still match exactly.',
  ],
  [
    'Embedding distance',
    'Used in semantic mode only. A number measuring how far apart two prompts are in meaning. 0 is identical, larger is less similar. A stored prompt matches when its distance to the new one is at most max_distance, so a smaller value is stricter.',
  ],
]

const configFields: [string, React.ReactNode][] = [
  ['listen_addr', 'The address inferoute itself listens on. Default ":8081".'],
  [
    'health_check_path, health_check_interval',
    'The path to GET on every backend to confirm it is alive, and how often to do it. Only a 2xx counts as healthy. Defaults: "/" every 10 seconds; use "/health" for vLLM and SGLang.',
  ],
  [
    'backends (required)',
    'The list of servers to route to. Each entry is { name, url, models, path_prefix?, api_key?, weight? }. "models" is the list of model names that server can handle; two backends listing the same model get load-balanced between. "path_prefix" is prepended to the forwarded path for servers that mount their API under a prefix (Groq serves its OpenAI-compatible API under "/openai", so path_prefix "/openai" turns "/v1/chat/completions" into "/openai/v1/chat/completions"). "api_key" is sent as that backend\'s Authorization header, overriding whatever the caller sent, so you can put a paid provider behind inferoute without callers knowing the key. "weight" (default 1) biases the "weighted" load-balancing strategy toward bigger boxes.',
  ],
  [
    'backends[].discover, discovery_interval',
    '"dns" makes one backend per address the URL\'s host name resolves to, named "name/address", so pods behind a Kubernetes headless Service join and leave the pool as they scale. Re-resolved every discovery_interval (default 10s); a failed lookup keeps the last answer. http:// URLs only, since a TLS certificate would not match an address.',
  ],
  [
    'load_balancing',
    'How to pick among a model\'s healthy backends: "round_robin" (default, even rotation), "least_pending" (fewest in-flight requests, best when request durations vary), "weighted" (random, biased by each backend\'s "weight"), "prefix_affinity" (the backend that already served the longest part of the conversation, for engines with prefix caching), or "least_latency" (lowest recent time to first byte times queue depth, for fleets where some backends are slower).',
  ],
  ['rate_limit.enabled', 'Turn per-key rate limiting on or off. Off by default.'],
  [
    'rate_limit.requests_per_second, .burst',
    'The steady refill rate and the reserve size. A caller can spend up to "burst" requests quickly, then is held to "requests_per_second" after that.',
  ],
  [
    'rate_limit.redis_addr',
    'Leave empty and each inferoute process keeps its own count (fine for a single instance). Set it to a Redis "host:port" and several inferoute instances behind a load balancer share one limit.',
  ],
  [
    'cache.enabled',
    'Turn response caching on or off. Off by default. Needs a running NuclaDB instance and api_keys (or cache.allow_without_api_keys, which keeps entries per client address).',
  ],
  [
    'cache.mode',
    '"exact" (default): only an identical conversation hits. "semantic": earlier turns can differ within max_distance, the last user message cannot.',
  ],
  [
    'cache.ttl, cache.encryption_key',
    'How long an entry may be served (default 24h); expired entries are deleted in the background. encryption_key seals stored responses with AES-GCM under a key per caller. Prompts are never stored, only hashes of them.',
  ],
  [
    'usage.budget_tokens, .budget_window',
    'How many tokens (prompt + completion) each caller may use per window. Default window "24h"; 0 tokens, the default, means no budget. Each request reserves its prompt estimate plus max_tokens (or usage.default_reserve_tokens, default 1024) before it is sent, so concurrent requests cannot run far past the budget. Over it, requests get 429 until the window resets.',
  ],
  [
    'usage.redis_addr',
    'Leave empty and each inferoute process keeps its own budget counts. Set it to a Redis address and several instances share them. If Redis goes down, each instance counts on its own and writes what it counted back when Redis returns; inferoute_redis_fallback is 1 meanwhile.',
  ],
  [
    'usage.fail_closed',
    'With usage.redis_addr set, answer 503 token_budget_unavailable while Redis is down instead of counting per instance. Off by default.',
  ],
  [
    'usage.stream_usage',
    'Ask streaming backends to report token usage so streams are counted. Always on while a budget is set. Clients then get one extra final chunk with an empty choices list.',
  ],
  [
    'cache.nucladb_addr, .nucladb_api_key',
    'Where that NuclaDB instance is, and the key to send it. Plain http:// is refused for anything but loopback unless cache.allow_plaintext is set.',
  ],
  [
    'cache.embedding_backend_addr, .embedding_model',
    'Which Ollama-compatible server and model turn a prompt into a vector. Exact mode only embeds when storing, because NuclaDB needs a vector for every entry.',
  ],
  [
    'cache.max_distance',
    'Semantic mode: how close a stored prompt must be to count as a hit. Unset means 0.05. This is a distance, not a similarity score: 0 means identical, and a smaller number is a stricter match. See the caching section below, this one is easy to set backwards.',
  ],
  ['cache.tenant_id', 'The NuclaDB tenant the cache vectors are stored under.'],
  [
    'model_aliases',
    'Maps a requested model name onto one your backends actually serve, for example {"gpt-4": "llama3"}. Empty by default (no aliasing).',
  ],
  [
    'model_fallbacks',
    'Maps a served model to others to use, in order, while none of its backends is healthy, for example {"llama3-70b": ["llama3-8b"]}. The first fallback with a healthy backend that the caller\'s key may use serves the request, and the response carries X-Inferoute-Fallback.',
  ],
  [
    'cors_origins',
    'Browser origins allowed to call the HTTP API directly. ["*"] allows any origin. Empty, the default, allows none. Non-browser clients send no Origin header and are never affected.',
  ],
  [
    'api_keys',
    'An allowlist of bearer tokens. When the list is non-empty, every /v1 route and /metrics require a listed "Authorization: Bearer <key>" and answer HTTP 401 otherwise. /healthz, /readyz and /docs stay public. Empty (the default) leaves the gateway open. Reloaded on SIGHUP. An address that sends 20 bad keys in a minute gets 429 for the rest of that minute. An entry can also be an object (next row).',
  ],
  [
    'api_keys[].key, .name, .models, .rate_limit, .budget_tokens, .max_concurrent, .priority',
    'A key with its own policy. "name" labels its token metrics. "models" limits it to those models, checked after model_aliases; anything else gets 403 model_not_allowed and is left out of /v1/models. "rate_limit", "budget_tokens" and "max_concurrent" replace the gateway-wide settings for this key, even when those are off. "priority" (default 0, higher first) orders the admission queue.',
  ],
  [
    'proxy_paths',
    'The paths forwarded to backends. Defaults to /v1/chat/completions, /v1/completions and /v1/embeddings; anything else under /v1/ gets 404, so a backend\'s admin or file routes are never reachable through the gateway.',
  ],
  [
    'tracing.otlp_endpoint, .headers, .sample_ratio, .service_name',
    'Send OpenTelemetry traces to an OTLP/HTTP collector, for example http://otel-collector:4318. Each request continues the caller\'s traceparent and records the model, queue wait, fallback and token counts; each backend attempt is a child span, and the backend receives a traceparent pointing at it. sample_ratio (default 1) applies to traces inferoute starts. Off by default, in which case a client\'s traceparent passes through untouched.',
  ],
  [
    'max_concurrent_requests, queue_size, queue_timeout',
    'Requests handled at once (default 1024). Past that, up to queue_size requests wait (default 0, refuse at once) for at most queue_timeout (default 10s). The highest key priority goes first, and callers take turns within a priority. A full queue drops its newest lowest-priority waiter to make room for a higher-priority request.',
  ],
  [
    'max_concurrent_per_caller',
    'Requests one caller may have in flight; more get 429. 0, the default, means no cap.',
  ],
  [
    'shutdown_drain_delay',
    'How long /readyz answers 503 after SIGTERM before the listener closes, so a load balancer stops sending traffic first. Default 0s.',
  ],
  ['tls_cert_file, tls_key_file', 'Serve HTTPS directly from these PEM files. Both or neither.'],
]

const endpoints: [string, React.ReactNode][] = [
  [
    'POST /v1/chat/completions',
    'The proxy itself. Reads "model" from the JSON body, resolves aliases, checks the cache when enabled, picks a healthy backend, and streams the response straight back. Returns 400 if the body is not JSON with a "model" field, 401 if an API key is required and missing, 404 if no backend serves that model, 429 if rate limited or over its token budget, 503 if no backend is available or the gateway is at capacity. If every attempt fails, the last backend\'s status and body are returned, or 502 if none answered.',
  ],
  [
    'GET /v1/models',
    'An OpenAI-compatible model list: every model a backend serves plus every alias clients can ask for. SDKs call this to fill a model picker.',
  ],
  ['GET /v1/backends', 'A JSON array of every backend with its name, url, models, and current health.'],
  [
    'GET /v1/config',
    'The active model aliases, the health-check interval, and whether rate limiting, caching, and API-key auth are on. This is what the dashboard reads to describe your gateway.',
  ],
  [
    'GET /admin/state, POST /admin/backends/{name}/drain, /undrain, POST /admin/reload',
    'Only when admin_key is set, and only for that key (client keys get 401). Inspect every backend and the queue, take a backend out of rotation while its running requests finish, and reload the config file with the result in the response (422 and the reason if it is rejected).',
  ],
  [
    'GET /v1/usage',
    'The calling key\'s token budget: budget_tokens, used_tokens, remaining, and resets_at. 404 when no budget is configured.',
  ],
  [
    'GET /metrics',
    'Prometheus text format: request counts and latency by model and backend, tokens used by model, backend and caller, responses charged an estimate (inferoute_unmetered_responses_total by reason: no_usage, truncated, timeout), whether Redis is down (inferoute_redis_fallback), and cache hit / miss / error counts.',
  ],
  ['GET /healthz', 'A liveness probe for load balancers and orchestrators. Always 200 while the process is running.'],
  ['GET /readyz', 'A readiness probe. Returns 503 while no backend can take traffic, and while the gateway is draining after SIGTERM.'],
  ['GET /docs', "inferoute's own documentation page, served straight from the binary."],
]

const headers: [string, React.ReactNode][] = [
  [
    'X-Inferoute-Backend',
    'The name of the backend that served the response, or "cache" when the answer came from the cache.',
  ],
  ['X-Inferoute-Cache', 'Set to "hit" when the response was served from the cache. Absent otherwise.'],
]


const field = (names: string[]) => names.map((n) => configFields.find(([k]) => k === n)!)

const configGroups: [string, string, [string, React.ReactNode][]][] = [
  ['Backends and routing', 'Where requests go and how a server is picked.', field(['backends (required)', 'backends[].discover, discovery_interval', 'load_balancing', 'health_check_path, health_check_interval', 'model_aliases', 'model_fallbacks'])],
  ['Server', 'How the gateway itself listens and shuts down.', field(['listen_addr', 'tls_cert_file, tls_key_file', 'proxy_paths', 'cors_origins', 'shutdown_drain_delay'])],
  ['Access', 'Who may call the gateway, and with what policy.', field(['api_keys', 'api_keys[].key, .name, .models, .rate_limit, .budget_tokens, .max_concurrent, .priority'])],
  ['Rate limits and capacity', 'How fast callers may send, and how much runs at once.', field(['rate_limit.enabled', 'rate_limit.requests_per_second, .burst', 'rate_limit.redis_addr', 'max_concurrent_requests, queue_size, queue_timeout', 'max_concurrent_per_caller'])],
  ['Token budgets', 'How many tokens each caller may use per window.', field(['usage.budget_tokens, .budget_window', 'usage.redis_addr', 'usage.fail_closed', 'usage.stream_usage'])],
  ['Cache', 'Answering repeat requests from storage.', field(['cache.enabled', 'cache.mode', 'cache.ttl, cache.encryption_key', 'cache.nucladb_addr, .nucladb_api_key', 'cache.embedding_backend_addr, .embedding_model', 'cache.max_distance', 'cache.tenant_id'])],
  ['Tracing', 'Sending OpenTelemetry traces.', field(['tracing.otlp_endpoint, .headers, .sample_ratio, .service_name'])],
]

const metrics: [string, React.ReactNode][] = [
  ['inferoute_requests_total{model, backend, status}', 'A counter of every proxied request. "backend" is the server name, or "cache" on a cache hit, or "none" when no backend could be reached. "status" is the HTTP status returned to the caller.'],
  ['inferoute_request_duration_seconds{model}', 'A latency histogram per model, measured from receiving the request to finishing the response. This dashboard reads percentiles off it.'],
  ['inferoute_time_to_first_byte_seconds{model, backend, stream}', 'From sending the request to a backend until its first byte. For a stream this is time to first token.'],
  ['inferoute_stream_chunk_interval_seconds{model}, inferoute_output_tokens_per_second{model, backend}', 'Gaps between streamed chunks, and completion tokens per second for streams whose backend reported usage.'],
  ['inferoute_backend_up, inferoute_backend_inflight_requests', 'Per-backend gauges read at scrape time: whether it can take traffic, and how many requests it is handling.'],
  ['inferoute_backend_latency_estimate_seconds{backend}', 'The peak-EWMA latency least_latency routes on.'],
  ['inferoute_failovers_total, inferoute_rejected_requests_total, inferoute_cache_writes_total', 'Failed backend attempts, requests refused by reason (unauthorized, rate_limited, model_not_allowed, overloaded, queue_timeout, queue_shed), and cache write outcomes.'],
  ['inferoute_cache_lookups_total{outcome}', 'A counter of cache lookups by outcome: "hit", "miss", or "error". Hit rate is hits over hits plus misses.'],
]

const CONFIG_EXAMPLE = `{
  "listen_addr": ":8081",
  "health_check_path": "/",
  "health_check_interval": "10s",
  "load_balancing": "round_robin",
  "backends": [
    { "name": "ollama-1", "url": "http://localhost:11434", "models": ["llama3"], "weight": 1 },
    { "name": "ollama-2", "url": "http://localhost:11435", "models": ["llama3"], "weight": 1 }
  ],
  "rate_limit": { "enabled": false, "requests_per_second": 5, "burst": 10, "redis_addr": "" },
  "cache": {
    "enabled": false,
    "nucladb_addr": "http://localhost:8080",
    "embedding_backend_addr": "http://localhost:11434",
    "embedding_model": "nomic-embed-text",
    "max_distance": 0.05,
    "tenant_id": "inferoute-cache"
  },
  "model_aliases": {},
  "cors_origins": [],
  "api_keys": []
}`


export default function Docs() {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-10 lg:grid-cols-[15rem_minmax(0,1fr)] xl:gap-16">
      <DocsNav groups={nav} />
      <article className="min-w-0 max-w-[46rem] pb-10">
        <div className="flex items-center gap-2 text-[13.5px] text-ink-dim">
          <span>Docs</span>
          <span aria-hidden>/</span>
          <span className="text-ink">Gateway</span>
          <span className="ml-auto rounded-full border border-line px-2.5 py-0.5 text-[12px]">v0.4.0</span>
        </div>
        <h1 className="mt-4 font-display text-[52px] font-medium leading-[1.05] tracking-[-0.035em] text-ink">inferoute documentation</h1>
        <p className="mt-4 text-[19px] leading-[1.6] text-ink-dim">
          Run one OpenAI-compatible endpoint in front of all your model servers. This guide covers setup, how a request
          moves through the gateway, and every setting in the config file.
        </p>

        <div className="mt-8 grid gap-3 sm:grid-cols-2">
          {[
            ['#quickstart', 'Quickstart', 'A gateway in front of two servers, in four steps.'],
            ['#config', 'Configuration', 'Every field in config.json, grouped by topic.'],
            ['#api', 'HTTP API', 'The proxy endpoint, introspection and admin routes.'],
            ['#deploying', 'Deploy to production', 'Health checks, keys, TLS and networking.'],
          ].map(([href, t, d]) => (
            <a key={href} href={href} className="group rounded-[20px] border border-transparent bg-panel-2 p-5 transition-colors hover:border-[#abc9ff] hover:bg-[#e6efff]">
              <div className="flex items-center justify-between text-[15px] font-semibold text-ink">
                {t}
                <span aria-hidden className="text-ink-dim transition-transform group-hover:translate-x-0.5 group-hover:text-route">
                  →
                </span>
              </div>
              <p className="mt-1 text-[14px] leading-6 text-ink-dim">{d}</p>
            </a>
          ))}
        </div>

        <details className="mt-8 rounded-[18px] bg-panel-2 lg:hidden">
          <summary className="cursor-pointer px-4 py-3 text-[14.5px] font-medium text-ink">On this page</summary>
          <div className="grid gap-4 border-t border-line px-4 py-4 sm:grid-cols-2">
            {nav.map((g) => (
              <div key={g.title}>
                <div className="mb-1 text-[12.5px] font-semibold text-ink">{g.title}</div>
                {g.items.map(([id, l]) => (
                  <a key={id} href={`#${id}`} className="block py-1 text-[14.5px] text-ink-dim hover:text-ink">
                    {l}
                  </a>
                ))}
              </div>
            ))}
          </div>
        </details>

        <H2 id="overview">Overview</H2>
        <P>
          inferoute is a gateway that sits in front of one or more large language model servers and makes them look like one
          endpoint. Your application talks to it with the ordinary OpenAI chat-completions API. inferoute decides which server
          handles each request, retries elsewhere when one fails, enforces per-caller limits, and can answer repeat questions
          from a cache without touching a model at all.
        </P>
        <P>
          It is one small Go binary, <Code>inferouted</Code>, with one JSON config file. It stores nothing on disk, holds no
          database of its own, and adds under a millisecond to a request. You run it next to your inference servers and point
          your clients at it instead of at them.
        </P>

        <H2 id="why">Why use it</H2>
        <P>vLLM, SGLang, llama.cpp and Ollama run the model. Once more than one team or more than one GPU is involved, you also need:</P>
        <List>
          <li>
            <B>One address for many servers.</B> Three boxes serve the same model and traffic should spread across them,
            without every client hard-coding three URLs.
          </li>
          <li>
            <B>Staying up when one dies.</B> A GPU node goes down and requests should move to the ones still up, not start
            failing.
          </li>
          <li>
            <B>Fair use.</B> One noisy script should not be able to starve everyone else of capacity.
          </li>
          <li>
            <B>Not paying twice for the same answer.</B> Support macros, test suites and retried prompts ask the same thing
            repeatedly. Serving those from a cache is far cheaper than running inference again.
          </li>
          <li>
            <B>Knowing what is going on.</B> Volume, latency and cache effectiveness per model and per backend, in a format
            Prometheus already understands.
          </li>
        </List>
        <Callout title="What it does not do">
          <p>inferoute does not run models, fine-tune them, or store your conversations.</p>
        </Callout>

        <H2 id="quickstart">Quickstart</H2>
        <P>By the end you will have a gateway in front of two model servers, with one request going through it.</P>
        <Steps>
          <Step title="Start something to route to">
            <P>You need at least one backend; two make load balancing and failover visible. Two local Ollama instances serving the same model:</P>
            <CodeBlock code={`OLLAMA_HOST=127.0.0.1:11434 ollama serve &\nOLLAMA_HOST=127.0.0.1:11435 ollama serve &\nollama pull llama3`} />
            <Callout type="tip" title="No GPU?">
              <p>
                <Code>./scripts/local-stack.sh</Code> in the repo builds and runs the gateway in front of two mock backends that
                echo prompts back (and can stream), so you can try routing, failover and this dashboard with only Go installed.
              </p>
            </Callout>
          </Step>
          <Step title="Install and run inferoute">
            <P>
              The install script downloads a checksummed release binary, or builds with Go if none is published. The sample
              config already points at those two ports.
            </P>
            <CodeBlock
              code={`curl -fsSL https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/install.sh | sh\ncurl -O https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/config.example.json\ninferouted -config config.example.json`}
            />
            <P>
              Or build from source with <Code>go build -o bin/inferouted ./cmd/inferouted</Code>. The binary takes{' '}
              <Code>-config</Code>, which defaults to <Code>./config.json</Code>, and <Code>-check</Code>, which validates the
              file and exits.
            </P>
          </Step>
          <Step title="Send a request">
            <P>Same shape as a call to OpenAI or Ollama. The only thing your application changes is the base URL.</P>
            <CodeBlock code={`curl localhost:8081/v1/chat/completions \\\n  -d '{"model":"llama3","messages":[{"role":"user","content":"hi"}]}'`} />
            <P>
              You get back exactly what the backend returned. The <Code>X-Inferoute-Backend</Code> response header names the
              server that handled it. Stop one <Code>ollama serve</Code> and send the request again: it fails over to the other
              one instead of erroring.
            </P>
          </Step>
          <Step title="Watch it here">
            <P>
              Sign in, open <A href="/connections">Connections</A> and add your gateway&apos;s URL. The{' '}
              <A href="/dashboard">dashboard</A> and <A href="/playground">playground</A> then read from it live. More in{' '}
              <A href="#dashboard">Use this dashboard</A>.
            </P>
          </Step>
        </Steps>

        <H2 id="lifecycle">Request lifecycle</H2>
        <P>
          Every call to <Code>POST /v1/chat/completions</Code> goes through the same steps, in the order the code runs them.
          Each step shows the response a request gets if it stops there.
        </P>
        <Lifecycle
          steps={[
            { title: 'Parse and identify', body: 'inferoute reads the JSON body and pulls out the "model" field. A body that is not valid JSON, or has no "model", is rejected with HTTP 400 before anything else runs. If the name matches a model alias, it is swapped for the real name here.', exit: '400' },
            { title: 'API-key check', body: 'If you configured an api_keys allowlist, the "Authorization: Bearer <key>" header must carry one of those keys. Otherwise the request gets HTTP 401. If the list is empty, this step does nothing.', exit: '401' },
            { title: 'Rate limit', body: "If rate limiting is on, the caller's token bucket (keyed on their API key, or their IP address if there is no key) must have a token available. If not, the caller gets HTTP 429 and the request stops here.", exit: '429' },
            { title: 'Cache lookup', body: 'If caching is on and the request offers no tools, inferoute looks for a stored answer to this conversation from this caller. In exact mode that is a lookup by hash; in semantic mode the prompt is embedded and a close match with the same last user message counts. A hit is replayed with a fresh id and created time, and no backend is contacted. The response carries X-Inferoute-Cache: hit.', exit: 'cache hit', ok: true },
            { title: 'Pick a backend', body: 'On a cache miss, inferoute takes the healthy backends that serve this model and picks one using the configured "load_balancing" strategy (round_robin by default). If none are healthy or none serve the model, the caller gets HTTP 503.', exit: '503' },
            { title: 'Forward and, if needed, fail over', body: 'The request is forwarded to the chosen backend. Only when that backend never started on it (connection refused, 429 or 503) is it tried on another, up to three attempts. A backend that may have the request keeps it: a timeout gets the caller a 504, and a 500, 502 or 504 is passed back, so a generation is never run twice.', exit: '504, no retry' },
            { title: 'Stream back and record', body: "The backend's response is written to the caller as it arrives, never buffered. The response gets X-Inferoute-Backend naming the server that handled it. A successful, non-streamed answer to a cacheable request is stored in the cache in the background. Counters and the latency histogram are updated.", exit: '200', ok: true },
          ]}
        />

        <H2 id="concepts">Glossary</H2>
        <P>Terms used throughout these docs, defined once.</P>
        <dl className="mt-5 divide-y divide-line border-y border-line">
          {concepts.map(([t, d]) => (
            <div key={t} className="grid gap-1.5 py-4 md:grid-cols-[11rem_minmax(0,1fr)] md:gap-6">
              <dt className="text-[15px] font-semibold text-ink">{t}</dt>
              <dd className="text-[15px] leading-7 text-ink-body">{d}</dd>
            </div>
          ))}
        </dl>

        <H2 id="config">Configuration</H2>
        <P>
          Everything lives in one JSON file passed with <Code>-config</Code>. Every field has a working default except{' '}
          <Code>backends</Code>. A complete example:
        </P>
        <CodeBlock code={CONFIG_EXAMPLE} lang="json" title="config.json" />
        <Callout type="tip">
          <p>
            Run <Code>inferouted -config config.json -check</Code> to validate a file without starting the gateway.
          </p>
        </Callout>
        {configGroups.map(([t, d, items]) => (
          <div key={t}>
            <H3>{t}</H3>
            <p className="mt-1 text-[15px] text-ink-dim">{d}</p>
            <Fields items={items} />
          </div>
        ))}

        <H2 id="api">HTTP API</H2>
        <P>One endpoint does the proxying. The rest are read-only views used by tools and by this dashboard, plus admin routes that are off unless you set an admin key.</P>
        <Endpoints items={endpoints} />

        <H2 id="headers">Response headers</H2>
        <P>
          Every proxied response says how it was handled. The <A href="/playground">playground</A> sends a real request and
          shows both headers along with the path it took.
        </P>
        <Fields items={headers} />

        <H2 id="metrics">Metrics</H2>
        <P>
          <Code>GET /metrics</Code> serves Prometheus text. Point Prometheus or Grafana at it. The{' '}
          <A href="/dashboard">dashboard</A> renders the same numbers live: throughput, latency, per-backend share and cache
          effectiveness.
        </P>
        <Fields items={metrics} />

        <H2 id="reload">Reload without downtime</H2>
        <P>
          Send the process <Code>SIGHUP</Code> to reload <Code>backends</Code>, <Code>load_balancing</Code>,{' '}
          <Code>model_aliases</Code>, <Code>model_fallbacks</Code>, <Code>api_keys</Code> and the health-check settings from the
          same file, with no restart and no dropped in-flight requests. This is how you add or drain a backend, or switch
          strategy, in production.
        </P>
        <CodeBlock code={`kill -HUP $(pgrep inferouted)`} />
        <Callout type="warning">
          <p>
            Changes to <Code>rate_limit</Code> and <Code>cache</Code> are not reloaded. Those need a full restart.
          </p>
        </Callout>

        <H2 id="rate-limiting">Rate limiting</H2>
        <P>
          Rate limiting protects your capacity from one runaway caller. It is off until you set <Code>rate_limit.enabled</Code>{' '}
          to true.
        </P>
        <P>
          Each caller gets a token bucket that refills at <Code>requests_per_second</Code> and holds up to <Code>burst</Code>{' '}
          tokens. Every request spends one. A caller who has been quiet can spend the whole reserve in a short spike, then is
          held to the steady rate. A caller with an empty bucket gets HTTP 429 and should retry after a moment.
        </P>
        <TokenBucket />
        <P>
          The bucket is keyed on the caller&apos;s API key from the <Code>Authorization: Bearer</Code> header. Requests with no
          key share a bucket keyed on the client IP address.
        </P>
        <Callout title="Running several instances">
          <p>
            By default each inferoute process counts on its own. To enforce one shared limit across instances behind a load
            balancer, set <Code>rate_limit.redis_addr</Code> to a Redis address.
          </p>
        </Callout>

        <H2 id="caching">Response caching</H2>
        <P>
          The cache lets inferoute answer a question it has effectively seen before without running inference again. It is off
          until you set <Code>cache.enabled</Code> to true, and it needs a running <A href="https://github.com/Rakshit-gen/NuclaDB">NuclaDB</A>{' '}
          instance to store vectors in.
        </P>
        <H3 id="cache-lookup">How a lookup works</H3>
        <List ordered>
          <li>
            <B>Exact mode (default).</B> The conversation, model and parameters are hashed, and NuclaDB is asked for that one
            entry, scoped to the caller.
          </li>
          <li>
            <B>Semantic mode.</B> The prompt is embedded at <Code>cache.embedding_backend_addr</Code> and NuclaDB returns the
            closest stored entry from the same caller with the same last user message. It hits if its distance is at most{' '}
            <Code>cache.max_distance</Code>.
          </li>
          <li>
            <B>Replay.</B> A hit is returned with a new <Code>id</Code> and <Code>created</Code>; a streamed answer keeps its
            SSE framing.
          </li>
          <li>
            <B>Store.</B> On a miss, once the backend has answered, the response (sealed when <Code>cache.encryption_key</Code>{' '}
            is set) and hashes of the prompt are written in the background. The prompt itself is never stored, and entries
            expire after <Code>cache.ttl</Code>.
          </li>
        </List>
        <Callout type="warning" title="Two settings that fail silently">
          <p>
            <B>max_distance is a distance, not a similarity.</B> NuclaDB&apos;s score is <Code>1 - cosine_similarity</Code>, so{' '}
            <Code>0</Code> means identical and a bigger number means further apart. A smaller max_distance is a stricter cache,
            the opposite of a similarity threshold.
          </p>
          <p>
            <B>The vector size must match your embedding model.</B> NuclaDB is started with a fixed vector size for the whole
            database. Point <Code>cache.embedding_model</Code> at a model whose output is exactly that length, or every insert
            is rejected.
          </p>
        </Callout>
        <P>
          Measured on 0.1.0 against the real binary, with a backend held at 700 ms to stand in for inference: a miss took 705.7
          ms and a hit 0.80 ms, over 20 trials. Hits were confirmed with the <Code>X-Inferoute-Cache: hit</Code> header, not
          inferred from timing.
        </P>

        <H2 id="deploying">Deploy to production</H2>
        <P>
          inferoute is a stateless HTTP proxy, so it deploys like any small web service, with no database or persistent disk of
          its own. A <Code>Dockerfile</Code> is at the repo root.
        </P>
        <List>
          <li>
            Put your real <Code>config.json</Code> on the host as a secret file and point <Code>-config</Code> at it. The
            image&apos;s default command expects it at <Code>/etc/secrets/config.json</Code>.
          </li>
          <li>
            Use <Code>/healthz</Code> for liveness and <Code>/readyz</Code> for readiness checks.
          </li>
          <li>
            Backends must be reachable from wherever inferoute runs. A <Code>localhost</Code> URL only works if the backend is on
            the same host.
          </li>
          <li>
            For HTTPS, set <Code>tls_cert_file</Code> and <Code>tls_key_file</Code>, or terminate TLS in a reverse proxy or your
            platform&apos;s load balancer.
          </li>
        </List>
        <Callout type="warning" title="Set keys before exposing a gateway">
          <p>
            Without <Code>api_keys</Code>, every endpoint is open, including <Code>/v1/backends</Code>, <Code>/v1/config</Code>{' '}
            and <Code>/metrics</Code>. With keys set, Prometheus needs one in its scrape config.
          </p>
        </Callout>

        <H2 id="dashboard">Use this dashboard</H2>
        <P>
          This dashboard is a separate application from the gateway. A gateway serves one tenant; the dashboard lets several
          people each watch their own gateways without seeing each other&apos;s.
        </P>
        <List ordered>
          <li>
            <B>Sign in.</B> Use Sign up at the top of the page. Authentication is handled by Clerk.
          </li>
          <li>
            <B>Add a connection.</B> On <A href="/connections">Connections</A>, enter your gateway&apos;s base URL and, if it has
            an <Code>api_keys</Code> allowlist, a key. The key is stored server-side and never sent to the browser. In
            production, private network addresses are refused unless the dashboard sets <Code>ALLOW_PRIVATE_GATEWAYS=true</Code>.
          </li>
          <li>
            <B>Watch it.</B> The dashboard and playground read from your active connection. You can register several gateways
            and switch between them.
          </li>
        </List>
        <Callout title="How requests reach your gateway">
          <p>
            Every request the dashboard makes goes through this app&apos;s own server, which attaches your connection and its
            key. One account&apos;s requests can never reach another account&apos;s gateway. The browser never talks to a gateway
            directly, so the gateway&apos;s <Code>cors_origins</Code> does not need to include the dashboard.
          </p>
        </Callout>

        <H2 id="benchmarks">Benchmarks</H2>
        <P>
          All numbers come from <Code>cmd/loadtest</Code> on one dev machine, with the load generator, the mock backends and the
          gateway sharing the same cores. Use them to compare one row with another, not as absolute capacity.
        </P>

        <H3>Overhead</H3>
        <P>64 connections, a backend that answers almost instantly, medians of 3 runs.</P>
        <Table
          head={['', 'Requests/sec', 'p50', 'p90', 'p99']}
          rows={[
            ['Direct to backend', '~140,000', '0.4 ms', '0.8 ms', '1.6 ms'],
            ['Through inferoute', '~65,000 (peak 80k)', '0.9 ms', '1.6 ms', '2.9 ms'],
            ['+ API-key auth', '~62,000', '0.9 ms', '1.6 ms', '2.9 ms'],
            ['+ rate limit, in-process', '~64,000', '0.9 ms', '1.6 ms', '2.9 ms'],
            ['+ rate limit, Redis', '~35,000', '1.9 ms', '2.4 ms', '3.3 ms'],
          ]}
        />
        <P>The gateway adds about 0.5 ms at p50 and 1.2 ms at p99, which is small next to inference itself. The Redis limiter adds one round trip per request.</P>

        <H3>Failover</H3>
        <P>Two backends, one killed mid-run: 0 failed requests out of about 700k.</P>

        <H3>Prefix affinity</H3>
        <P>
          <Code>go run ./cmd/loadtest -affinity -conns 32</Code>: 400 six-turn conversations against 4 mock engines. Each keeps
          an LRU of 512 prefixes and charges 20 ms per request plus 25 ms per 1000 uncached prompt characters, 8 requests at a
          time. That models vLLM-style prefix caching; it is not a GPU measurement. Medians of 5 runs.
        </P>
        <Table
          head={['Distinct conversations', 'Prefix hit', 'Mean', 'p50', 'p99', 'Busiest backend']}
          rows={[
            [<Code key="rr">round_robin</Code>, '71.5%', '52.6 ms', '44.9 ms', '115 ms', '25.0%'],
            [<Code key="lp">least_pending</Code>, '83.1%', '37.5 ms', '26.7 ms', '109 ms', '25.6%'],
            [<Code key="pa">prefix_affinity</Code>, '93.5%', '28.9 ms', '27.0 ms', '52.2 ms', '25.3%'],
          ]}
        />
        <Table
          head={['Same opening messages', 'Prefix hit', 'Mean', 'p50', 'p99', 'Busiest backend']}
          rows={[
            [<Code key="rr">round_robin</Code>, '78.9%', '44.8 ms', '42.3 ms', '100 ms', '25.0%'],
            [<Code key="lp">least_pending</Code>, '86.6%', '34.6 ms', '26.5 ms', '91.9 ms', '25.5%'],
            [<Code key="pa">prefix_affinity</Code>, '94.8%', '27.6 ms', '26.4 ms', '52.2 ms', '26.8%'],
          ]}
        />
        <P>
          With three gateway replicas and each turn sent to a random one, 94 to 97% of follow-up turns reached the backend that
          served the previous turn (random placement would give 33%). 30 of 30 conversations stayed put across a{' '}
          <Code>SIGHUP</Code>. Making replicas agree cost a little: p99 in the second table went from 46.2 ms to 52.2 ms. The
          other strategies still score high hit rates because the ~2 KB system prompt ends up cached everywhere; the gap is in
          the conversation turns.
        </P>

        <H3>One slow backend</H3>
        <P>
          <Code>go run ./cmd/loadtest -latency</Code>: 4 mock backends with 8 slots each and 40 ms per request, except one that
          takes 160 ms, like a backend sharing its GPU or a node with thermal throttling. Medians of 5 runs, 8 s each.
        </P>
        <Table
          head={['24 connections', 'Requests/sec', 'p50', 'p90', 'p99', 'Sent to the slow one']}
          rows={[
            [<Code key="rr">round_robin</Code>, '196', '41.1 ms', '360 ms', '441 ms', '25.0%'],
            [<Code key="lp">least_pending</Code>, '473', '41.3 ms', '42.0 ms', '161 ms', '7.9%'],
            [<Code key="ll">least_latency</Code>, '519', '40.5 ms', '41.4 ms', '161 ms', '4.0%'],
          ]}
        />
        <Table
          head={['48 connections', 'Requests/sec', 'p50', 'p90', 'p99', 'Sent to the slow one']}
          rows={[
            [<Code key="rr">round_robin</Code>, '197', '41.2 ms', '842 ms', '925 ms', '25.0%'],
            [<Code key="lp">least_pending</Code>, '624', '80.9 ms', '82.5 ms', '322 ms', '8.0%'],
            [<Code key="ll">least_latency</Code>, '622', '80.7 ms', '82.2 ms', '161 ms', '6.1%'],
          ]}
        />
        <P>
          At 24 connections the fast backends have room, so <Code>least_latency</Code> sends half as much to the slow one and
          gets 10% more throughput. At 48 every backend is full and throughput is the same, but <Code>least_pending</Code> still
          queues some requests behind the slow backend and doubles p99. Run-to-run spread was under 2% on requests/sec.
        </P>

        <H2 id="limits">Limitations</H2>
        <P>What inferoute does not do yet, so you can plan around it:</P>
        <List>
          <li>Prefix memory lives in each replica. Replicas agree by hashing, not by sharing what they have seen.</li>
          <li>Token counts for responses without a usage object are estimates, at four characters per token.</li>
          <li>
            Flaky backends are handled coarsely: three failures in a row take one out of rotation for 15 seconds. There is no
            error-rate circuit breaker.
          </li>
        </List>

        <div className="mt-16 flex flex-wrap items-center justify-between gap-4 border-t border-line pt-6 text-[14px] text-ink-dim">
          <span>
            Something wrong or missing? <A href={`${GITHUB}/issues`}>Open an issue</A>
          </span>
          <A href={`${GITHUB}/blob/main/web/app/docs/page.tsx`}>Edit this page on GitHub</A>
        </div>
      </article>
    </div>
  )
}
