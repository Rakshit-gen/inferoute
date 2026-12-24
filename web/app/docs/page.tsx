import Link from 'next/link'
import { DocsToc } from '@/components/docs-fx'

const GITHUB = 'https://github.com/Rakshit-gen/inferoute'

function H2({ id, children }: { id: string; children: React.ReactNode }) {
  return (
    <h2 id={id} className="mt-14 scroll-mt-24 font-display text-xl font-semibold tracking-tight">
      {children}
    </h2>
  )
}

function H3({ children }: { children: React.ReactNode }) {
  return <h3 className="mt-8 font-display text-base font-semibold tracking-tight text-ink">{children}</h3>
}

function P({ children }: { children: React.ReactNode }) {
  return <p className="mt-3 text-sm leading-relaxed text-ink-dim">{children}</p>
}

function Code({ children }: { children: React.ReactNode }) {
  return (
    <code className="rounded bg-panel-2 px-1.5 py-0.5 font-mono text-[0.85em] text-ink">{children}</code>
  )
}

function Pre({ children }: { children: string }) {
  return (
    <pre className="panel mt-3 overflow-x-auto p-4 font-mono text-xs leading-relaxed text-ink-dim">
      {children}
    </pre>
  )
}

function DefList({ items }: { items: [string, React.ReactNode][] }) {
  return (
    <dl className="mt-4 space-y-3">
      {items.map(([term, desc]) => (
        <div key={term} className="panel p-3">
          <dt className="font-mono text-sm text-ink">{term}</dt>
          <dd className="mt-1 text-sm leading-relaxed text-ink-dim">{desc}</dd>
        </div>
      ))}
    </dl>
  )
}

function Table({ head, rows }: { head: string[]; rows: React.ReactNode[][] }) {
  return (
    <div className="panel mt-4 overflow-x-auto">
      <table className="w-full text-sm">
        <thead>
          <tr className="border-b border-line text-xs text-ink-dim">
            {head.map((h, i) => (
              <th key={h} className={`px-3 py-2 font-medium ${i ? 'text-right' : 'text-left'}`}>
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, r) => (
            <tr key={r} className="border-b border-line last:border-0">
              {row.map((cell, i) => (
                <td
                  key={i}
                  className={i ? 'mono-num px-3 py-2 text-right text-ink-dim' : 'px-3 py-2 text-ink'}
                >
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

const toc: [string, string][] = [
  ['what-is-it', 'What inferoute is'],
  ['the-problem', 'The problem it solves'],
  ['lifecycle', 'What happens to a request'],
  ['concepts', 'Concepts and vocabulary'],
  ['getting-started', 'Getting started'],
  ['config', 'Configuration reference'],
  ['api', 'HTTP API reference'],
  ['headers', 'Response headers'],
  ['reload', 'Changing config without downtime'],
  ['rate-limiting', 'Rate limiting in depth'],
  ['caching', 'Response caching in depth'],
  ['metrics', 'Metrics and observability'],
  ['deploying', 'Deploying to production'],
  ['dashboard', 'Using this dashboard'],
  ['benchmarks', 'Benchmarks'],
  ['limits', 'Current limitations'],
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
    'inferoute tries another backend (up to three attempts) only when the first could not have done the work: no connection could be made, or it answered 429, 502, 503 or 504. Once a backend has the request it is never sent elsewhere, so a generation is never paid for twice: a backend that runs past upstream_timeout gets the caller a 504, and a 500 is passed straight back. Retries are capped at about 20% of traffic.',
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

export default function Docs() {
  return (
    <div className="grid gap-12 lg:grid-cols-[13rem_minmax(0,1fr)] xl:gap-16">
      <DocsToc toc={toc} />
    <article className="max-w-3xl">
      <p className="eyebrow">reference</p>
      <h1 className="mt-3 font-display text-3xl font-bold tracking-tight">Documentation</h1>
      <P>
        This page explains what inferoute does, the ideas behind it, and every knob it exposes. No
        prior context needed. The source and issue tracker live on{' '}
        <a href={GITHUB} className="text-route hover:underline">
          GitHub
        </a>
        .
      </P>

      <nav className="panel mt-6 p-4 lg:hidden">
        <div className="eyebrow mb-2">on this page</div>
        <ol className="grid gap-1 text-sm sm:grid-cols-2">
          {toc.map(([id, label], i) => (
            <li key={id}>
              <a href={`#${id}`} className="text-ink-dim hover:text-route">
                <span className="mono-num mr-2 text-xs">{String(i + 1).padStart(2, '0')}</span>
                {label}
              </a>
            </li>
          ))}
        </ol>
      </nav>

      <H2 id="what-is-it">What inferoute is</H2>
      <P>
        inferoute is a gateway that sits in front of one or more large language model servers and
        makes them look like one endpoint. Your application talks to inferoute using
        the ordinary OpenAI chat-completions API. inferoute decides which server actually handles each
        request, retries elsewhere when one fails, enforces per-caller rate limits, and can answer
        repeat questions from a cache without touching a model at all.
      </P>
      <P>
        It is one small Go binary (<Code>inferouted</Code>) with one JSON config file. It stores
        nothing on disk, holds no database of its own, and adds under a millisecond to a request. You
        run it next to your inference servers and point your clients at it instead of at them.
      </P>

      <H2 id="the-problem">The problem it solves</H2>
      <P>
        vLLM, SGLang, llama.cpp and Ollama run the model. Once more than one team or more than one
        GPU is involved, you also need:
      </P>
      <ul className="mt-3 space-y-2 text-sm text-ink-dim">
        <li>
          <span className="text-ink">One address for many servers.</span> You have three Ollama boxes
          serving the same model and want traffic spread across them without every client hard-coding
          three URLs.
        </li>
        <li>
          <span className="text-ink">Staying up when one dies.</span> A GPU node falls over at 3am and
          requests should quietly move to the survivors, not start failing.
        </li>
        <li>
          <span className="text-ink">Fair use.</span> One noisy script should not be able to starve
          everyone else of capacity.
        </li>
        <li>
          <span className="text-ink">Not paying twice for the same answer.</span> Support macros, test
          suites, and retried prompts ask the same thing repeatedly. Serving those from a cache is far
          cheaper than re-running inference.
        </li>
        <li>
          <span className="text-ink">Knowing what is going on.</span> Request volume, latency, and
          cache effectiveness per model and per backend, in a format Prometheus already understands.
        </li>
      </ul>
      <P>
        inferoute does those things. It does not run models, fine-tune them, or
        store your conversations.
      </P>

      <H2 id="lifecycle">What happens to a request</H2>
      <P>
        Every call to <Code>POST /v1/chat/completions</Code> goes through the same sequence, in the
        order the code runs it.
      </P>
      <ol className="mt-4 space-y-4">
        {[
          [
            'Parse and identify',
            'inferoute reads the JSON body and pulls out the "model" field. A body that is not valid JSON, or has no "model", is rejected with HTTP 400 before anything else runs. If the name matches a model alias, it is swapped for the real name here.',
          ],
          [
            'API-key check',
            'If you configured an api_keys allowlist, the "Authorization: Bearer <key>" header must carry one of those keys. Otherwise the request gets HTTP 401. If the list is empty, this step does nothing.',
          ],
          [
            'Rate limit',
            'If rate limiting is on, the caller\'s token bucket (keyed on their API key, or their IP address if there is no key) must have a token available. If not, the caller gets HTTP 429 and the request stops here.',
          ],
          [
            'Cache lookup',
            'If caching is on and the request offers no tools, inferoute looks for a stored answer to this conversation from this caller. In exact mode that is a lookup by hash; in semantic mode the prompt is embedded and a close match with the same last user message counts. A hit is replayed with a fresh id and created time, and no backend is contacted. The response carries X-Inferoute-Cache: hit.',
          ],
          [
            'Pick a backend',
            'On a cache miss, inferoute takes the healthy backends that serve this model and picks one using the configured "load_balancing" strategy (round_robin by default). If none are healthy or none serve the model, the caller gets HTTP 503.',
          ],
          [
            'Forward and, if needed, fail over',
            'The request is forwarded to the chosen backend. Only when it could not have done the work (no connection, or 429, 502, 503, 504) is it tried on another backend, up to three attempts. A backend that has the request keeps it: a timeout gets the caller a 504 and a 500 is passed back, so a generation is never run twice.',
          ],
          [
            'Stream back and record',
            'The backend\'s response is written to the caller as it arrives, never buffered. The response gets X-Inferoute-Backend naming the server that handled it. A successful, non-streamed answer to a cacheable request is stored in the cache in the background. Counters and the latency histogram are updated.',
          ],
        ].map(([title, body], i) => (
          <li key={title} className="flex gap-4">
            <span className="mono-num shrink-0 text-sm text-ink-dim">{String(i + 1).padStart(2, '0')}</span>
            <div className="border-l border-line pl-4">
              <div className="font-display text-sm font-semibold text-ink">{title}</div>
              <p className="mt-1 text-sm leading-relaxed text-ink-dim">{body}</p>
            </div>
          </li>
        ))}
      </ol>

      <H2 id="concepts">Concepts and vocabulary</H2>
      <P>Terms this documentation uses, defined once.</P>
      <DefList items={concepts} />

      <H2 id="getting-started">Getting started</H2>
      <P>
        The goal of this walk-through is a running gateway in front of two model servers, with one
        request going through it.
      </P>

      <H3>1. Have something to route to</H3>
      <P>
        You need at least one backend. Two makes load balancing and failover visible. Two local
        Ollama instances serving the same model:
      </P>
      <Pre>{`OLLAMA_HOST=127.0.0.1:11434 ollama serve &
OLLAMA_HOST=127.0.0.1:11435 ollama serve &
ollama pull llama3`}</Pre>

      <H3>2. Install and run inferoute</H3>
      <P>One command (it downloads a checksummed release binary, or builds with Go if none is published), plus the sample config, which already points at those two ports:</P>
      <Pre>{`curl -fsSL https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/install.sh | sh
curl -O https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/config.example.json
inferouted -config config.example.json`}</Pre>
      <P>
        Or build from source with <Code>go build -o bin/inferouted ./cmd/inferouted</Code>. The
        binary takes <Code>-config</Code>, which defaults to <Code>./config.json</Code>, and <Code>-check</Code>, which validates the file and exits.
      </P>
      <P>
        No GPUs to hand? <Code>./scripts/local-stack.sh</Code> in the repo builds and runs the
        gateway in front of two mock backends that echo prompts back (and can stream), so you can
        try routing, failover, and this dashboard with only Go installed.
      </P>

      <H3>3. Send a request</H3>
      <P>
        Same shape as a call to OpenAI or Ollama. The only change your application ever makes is the
        base URL.
      </P>
      <Pre>{`curl localhost:8081/v1/chat/completions \\
  -d '{"model":"llama3","messages":[{"role":"user","content":"hi"}]}'`}</Pre>
      <P>
        You get back exactly what the backend returned. inferoute only chose which of the two servers
        handled it, which you can confirm from the <Code>X-Inferoute-Backend</Code> response header.
        Kill one <Code>ollama serve</Code> and send the request again: it fails over to the survivor
        instead of erroring.
      </P>

      <H3>4. Watch it here</H3>
      <P>
        Sign in to this dashboard, open <Link href="/connections" className="text-route hover:underline">Connections</Link>,
        and add your gateway&apos;s URL. The dashboard and the{' '}
        <Link href="/playground" className="text-route hover:underline">playground</Link> then read
        from it live. See <a href="#dashboard" className="text-route hover:underline">Using this dashboard</a>.
      </P>

      <H2 id="config">Configuration reference</H2>
      <P>
        Everything is one JSON file passed with <Code>-config</Code>. Every field has a working
        default except <Code>backends</Code>, which is required. A complete example:
      </P>
      <Pre>{`{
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
}`}</Pre>
      <DefList items={configFields} />

      <H2 id="api">HTTP API reference</H2>
      <P>
        One endpoint does the proxying, the rest are read-only introspection used by tools and
        by this dashboard.
      </P>
      <DefList items={endpoints} />

      <H2 id="headers">Response headers</H2>
      <P>
        Every proxied response tells you how it was handled. The{' '}
        <Link href="/playground" className="text-route hover:underline">playground</Link> sends a real
        request and shows both headers along with the path it took.
      </P>
      <DefList items={headers} />

      <H2 id="reload">Changing config without downtime</H2>
      <P>
        Sending the process a <Code>SIGHUP</Code> reloads the <Code>backends</Code>,{' '}
        <Code>load_balancing</Code>, <Code>model_aliases</Code>, <Code>model_fallbacks</Code>, <Code>api_keys</Code>, and health-check settings
        from the same file, with no restart and no dropped in-flight requests. This is how you add or
        drain a backend, or switch strategy, in production.
      </P>
      <Pre>{`kill -HUP $(pgrep inferouted)`}</Pre>
      <P>
        Changes to <Code>rate_limit</Code> and <Code>cache</Code> are not hot-reloaded. Those take a
        full restart.
      </P>

      <H2 id="rate-limiting">Rate limiting in depth</H2>
      <P>
        Rate limiting protects your capacity from a single runaway caller. It is off until you set{' '}
        <Code>rate_limit.enabled</Code> to true.
      </P>
      <P>
        Each caller gets a token bucket. The bucket refills at{' '}
        <Code>requests_per_second</Code> and can hold up to <Code>burst</Code> tokens in reserve.
        Every request spends one token. A caller who has been quiet can spend their whole reserve in a
        short spike, then is held to the steady rate. A caller with an empty bucket gets HTTP 429 and
        should retry after a moment.
      </P>
      <P>
        The bucket is keyed on the caller&apos;s API key, taken from the{' '}
        <Code>Authorization: Bearer</Code> header. Requests with no key share a bucket keyed on the
        client IP address instead.
      </P>
      <P>
        By default the counting happens in memory, inside the one inferoute process. If you run
        several inferoute instances behind a load balancer and want them to enforce one shared limit,
        set <Code>rate_limit.redis_addr</Code> to a Redis address and they will all count against the
        same buckets.
      </P>

      <H2 id="caching">Response caching in depth</H2>
      <P>
        The cache lets inferoute answer a question it has effectively seen before without running
        inference again. It is off until you set <Code>cache.enabled</Code> to true, and it needs a
        running <a href="https://github.com/Rakshit-gen/NuclaDB" className="text-route hover:underline">NuclaDB</a>{' '}
        instance to store vectors in.
      </P>
      <P>How a lookup works:</P>
      <ol className="mt-3 space-y-2 text-sm text-ink-dim">
        <li>
          <span className="text-ink">Exact mode (default).</span> The conversation, model and
          parameters are hashed, and NuclaDB is asked for that one entry, scoped to the caller.
        </li>
        <li>
          <span className="text-ink">Semantic mode.</span> The prompt is embedded at{' '}
          <Code>cache.embedding_backend_addr</Code> and NuclaDB returns the closest stored entry from
          the same caller with the same last user message. It hits if its distance is at most{' '}
          <Code>cache.max_distance</Code>.
        </li>
        <li>
          <span className="text-ink">Replay.</span> A hit is returned with a new <Code>id</Code> and{' '}
          <Code>created</Code>; a streamed answer keeps its SSE framing.
        </li>
        <li>
          <span className="text-ink">Store.</span> On a miss, once the backend has answered, the
          response (sealed when <Code>cache.encryption_key</Code> is set) and hashes of the prompt are
          written in the background. The prompt itself is never stored, and entries expire after{' '}
          <Code>cache.ttl</Code>.
        </li>
      </ol>
      <div className="panel mt-4 border-warn/40 p-4">
        <div className="eyebrow mb-2 text-warn">two things that fail silently if set wrong</div>
        <p className="text-sm leading-relaxed text-ink-dim">
          <span className="text-ink">max_distance is a distance, not a similarity.</span> NuclaDB&apos;s
          score is <Code>1 - cosine_similarity</Code>, so <Code>0</Code> means identical and a bigger
          number means further apart. A <span className="text-ink">smaller</span> max_distance is a{' '}
          <span className="text-ink">stricter</span> cache. This is the opposite of what a
          &quot;similarity threshold&quot; would do, and it was the first version&apos;s bug.
        </p>
        <p className="mt-2 text-sm leading-relaxed text-ink-dim">
          <span className="text-ink">NuclaDB&apos;s vector dimension must match your embedding
          model.</span> NuclaDB is started with a fixed vector size for the whole database. Point{' '}
          <Code>cache.embedding_model</Code> at a model whose output is exactly that length, or every
          insert is rejected.
        </p>
      </div>
      <P>
        Measured effect, against the real binary with a backend held at 700ms to stand in for
        inference time: a miss took about 705ms, a hit took about 0.8ms. That is roughly 880 times
        faster on a hit, confirmed from the <Code>X-Inferoute-Cache: hit</Code> header, not from
        timing alone.
      </P>

      <H2 id="metrics">Metrics and observability</H2>
      <P>
        <Code>GET /metrics</Code> serves Prometheus text. Point Prometheus or Grafana at it. The
        collectors:
      </P>
      <DefList
        items={[
          [
            'inferoute_backend_up, inferoute_backend_inflight_requests',
            'Per-backend gauges read at scrape time: whether it can take traffic, and how many requests it is handling.',
          ],
          [
            'inferoute_failovers_total, inferoute_rejected_requests_total, inferoute_cache_writes_total',
            'Failed backend attempts, requests refused by reason (unauthorized, rate_limited, model_not_allowed, overloaded, queue_timeout, queue_shed), and cache write outcomes.',
          ],
          [
            'inferoute_requests_total{model, backend, status}',
            'A counter of every proxied request. "backend" is the server name, or "cache" on a cache hit, or "none" when no backend could be reached. "status" is the HTTP status returned to the caller.',
          ],
          [
            'inferoute_request_duration_seconds{model}',
            'A latency histogram per model, measured from receiving the request to finishing the response. This dashboard reads percentiles off it.',
          ],
          [
            'inferoute_time_to_first_byte_seconds{model, backend, stream}',
            'From sending the request to a backend until its first byte. For a stream this is time to first token.',
          ],
          [
            'inferoute_stream_chunk_interval_seconds{model}, inferoute_output_tokens_per_second{model, backend}',
            'Gaps between streamed chunks, and completion tokens per second for streams whose backend reported usage.',
          ],
          [
            'inferoute_backend_latency_estimate_seconds{backend}',
            'The peak-EWMA latency least_latency routes on.',
          ],
          [
            'inferoute_cache_lookups_total{outcome}',
            'A counter of cache lookups by outcome: "hit", "miss", or "error". Hit rate is hits over hits plus misses.',
          ],
        ]}
      />
      <P>
        The <Link href="/dashboard" className="text-route hover:underline">dashboard</Link> renders
        all of this live: throughput, latency, per-backend share, and cache effectiveness.
      </P>

      <H2 id="deploying">Deploying to production</H2>
      <P>
        inferoute is a stateless HTTP proxy, so it deploys like any other small web service, with no
        database or persistent disk of its own. A container image is provided (<Code>Dockerfile</Code>{' '}
        at the repo root).
      </P>
      <ul className="mt-3 space-y-2 text-sm text-ink-dim">
        <li>
          Put your real <Code>config.json</Code> on the host as a secret file and point{' '}
          <Code>-config</Code> at it. The image&apos;s default command already expects it at{' '}
          <Code>/etc/secrets/config.json</Code>.
        </li>
        <li>Use <Code>/healthz</Code> as the health check path for your load balancer or platform.</li>
        <li>
          Your backends must be reachable from wherever inferoute runs. A <Code>localhost</Code> URL
          only works if the backend is on the same host. Use private networking or public addresses.
        </li>
        <li>
          inferoute does not terminate TLS. Put it behind a reverse proxy or your platform&apos;s
          load balancer for HTTPS.
        </li>
        <li>
          Without <Code>api_keys</Code>, every endpoint is open, including{' '}
          <Code>/v1/backends</Code>, <Code>/v1/config</Code>, and <Code>/metrics</Code>. Set keys before
          exposing a gateway. Prometheus then needs a key in its scrape config.
        </li>
      </ul>

      <H2 id="dashboard">Using this dashboard</H2>
      <P>
        This dashboard is a separate application from the gateway. The gateway serves one tenant; the
        dashboard lets several people each watch their own gateways without seeing each other&apos;s.
      </P>
      <ol className="mt-3 space-y-2 text-sm text-ink-dim">
        <li>
          <span className="text-ink">Sign in.</span> Use the Sign up button in the nav. Authentication
          is handled by Clerk.
        </li>
        <li>
          <span className="text-ink">Add a connection.</span> On the{' '}
          <Link href="/connections" className="text-route hover:underline">Connections</Link> page,
          enter your gateway&apos;s base URL and, if it has an <Code>api_keys</Code> allowlist, a key.
          The key is stored server-side and never sent to the browser. In production, private
          network addresses are refused unless the dashboard sets{' '}
          <Code>ALLOW_PRIVATE_GATEWAYS=true</Code>.
        </li>
        <li>
          <span className="text-ink">Watch it.</span> The Dashboard and Playground read from your
          active connection. You can register several gateways and switch between them.
        </li>
      </ol>
      <P>
        Every request the dashboard makes to a gateway goes through this app&apos;s own server, which
        attaches your connection and its key. One account&apos;s requests can never be routed to
        another account&apos;s gateway. Because the browser talks only to this app and never to a
        gateway directly, the gateway&apos;s <Code>cors_origins</Code> does not need to include the
        dashboard.
      </P>

      <H2 id="benchmarks">Benchmarks</H2>
      <P>
        All numbers come from <Code>cmd/loadtest</Code> on one dev machine, with the load generator,
        the mock backends and the gateway sharing the same cores. Use them to compare one row with
        another, not as absolute capacity.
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
      <P>
        The gateway adds about 0.5 ms at p50 and 1.2 ms at p99, which is small next to inference
        itself. The Redis limiter adds one round trip per request.
      </P>

      <H3>Failover</H3>
      <P>Two backends, one killed mid-run: 0 failed requests out of about 700k.</P>

      <H3>Prefix affinity</H3>
      <P>
        <Code>go run ./cmd/loadtest -affinity -conns 32</Code>: 400 six-turn conversations against
        4 mock engines. Each one keeps an LRU of 512 prefixes and charges 20 ms per request plus 25
        ms per 1000 uncached prompt characters, 8 requests at a time. That models vLLM-style prefix
        caching. It is not a GPU measurement. Medians of 5 runs.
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
        With three gateway replicas and each turn sent to a random one, 94 to 97% of follow-up
        turns reached the backend that served the previous turn (random placement would give 33%).
        30 of 30 conversations stayed put across a <Code>SIGHUP</Code>. Making replicas agree cost a
        little: p99 in the second table went from 46.2 ms to 52.2 ms.
      </P>
      <P>
        The other strategies still score high hit rates because the ~2 KB system prompt ends up
        cached everywhere. The gap is in the conversation turns.
      </P>

      <H3>One slow backend</H3>
      <P>
        <Code>go run ./cmd/loadtest -latency</Code>: 4 mock backends with 8 slots each and 40 ms per
        request, except one that takes 160 ms. That is a backend sharing its GPU, or a node with
        thermal throttling. Medians of 5 runs, 8 s each.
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
        At 24 connections the fast backends have room, so <Code>least_latency</Code> sends half as
        much to the slow one and gets 10% more throughput. At 48 every backend is full and
        throughput is the same, but <Code>least_pending</Code> still queues some requests behind the
        slow backend and doubles p99. Run-to-run spread was under 2% on requests/sec.
      </P>

      <H3>Cache</H3>
      <P>
        Measured on 0.1.0, backend delayed 700 ms, 20 trials: a miss took 705.7 ms and a hit 0.80
        ms. Hits were confirmed with the <Code>X-Inferoute-Cache: hit</Code> header, not inferred
        from timing.
      </P>

      <H2 id="limits">Current limitations</H2>
      <P>Things inferoute does not do yet, so you can plan around them:</P>
      <ul className="mt-3 space-y-2 text-sm text-ink-dim">
        <li>
          Flaky backends are only handled coarsely: three 5xx responses in a row remove one for 15
          seconds. There is no error-rate based circuit breaker.
        </li>
        <li>
          The cache has no eviction or TTL. A long-running gateway&apos;s cache tenant grows forever,
          so prune it out of band for now.
        </li>
        <li>Cache writes are one per miss, done in the background. No batching for very high miss rates.</li>
        <li>No built-in TLS. Terminate it in front.</li>
      </ul>

      <footer className="mt-16 border-t border-line pt-6 text-xs text-ink-dim">
        Source on GitHub:{' '}
        <a href={GITHUB} className="hover:text-ink">
          github.com/Rakshit-gen/inferoute
        </a>
      </footer>
    </article>
    </div>
  )
}
