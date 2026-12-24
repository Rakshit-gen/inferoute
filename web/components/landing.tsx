'use client'

import { useEffect, useRef, useState } from 'react'
import { Streamgraph } from '@/components/vendor/arc/streamgraph/streamgraph'
import { FAILOVER_RUN } from '@/lib/failover-run'
import { Logo } from '@/components/logo'

// Colour rules for the whole page: lime is the path inferoute chose, violet is
// the cache, red is a refused attempt. Everything else stays graphite.

const reduced = () => window.matchMedia('(prefers-reduced-motion: reduce)').matches
const clamp01 = (n: number) => Math.max(0, Math.min(1, n))

/**
 * Progress 0..1 of a tall section scrolling past a sticky child. Below lg, or
 * with reduced motion, the section is not sticky and reads as finished (1).
 */
function useScrollProgress<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [p, setP] = useState(1)
  useEffect(() => {
    const el = ref.current
    if (!el || reduced()) return
    const wide = window.matchMedia('(min-width: 1024px)')
    let raf = 0
    const read = () => {
      cancelAnimationFrame(raf)
      raf = requestAnimationFrame(() => {
        if (!wide.matches) return setP(1)
        const r = el.getBoundingClientRect()
        setP(clamp01(-r.top / Math.max(1, r.height - innerHeight)))
      })
    }
    read()
    addEventListener('scroll', read, { passive: true })
    addEventListener('resize', read)
    return () => {
      cancelAnimationFrame(raf)
      removeEventListener('scroll', read)
      removeEventListener('resize', read)
    }
  }, [])
  return [ref, p] as const
}

/** True once the element has been on screen. */
function useSeen<T extends HTMLElement>() {
  const ref = useRef<T>(null)
  const [seen, setSeen] = useState(false)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    if (reduced()) return setSeen(true)
    const io = new IntersectionObserver(([e]) => e.isIntersecting && (setSeen(true), io.disconnect()), {
      threshold: 0.35,
    })
    io.observe(el)
    return () => io.disconnect()
  }, [])
  return [ref, seen] as const
}

/* ---------------------------------------------------------------- panel */

/** The one container on the page: graphite box, mono header bar, optional footer bar. */
export function Panel({
  title,
  meta,
  footer,
  flush,
  children,
}: {
  title: React.ReactNode
  meta?: React.ReactNode
  footer?: React.ReactNode
  flush?: boolean
  children: React.ReactNode
}) {
  return (
    <div className="min-w-0 overflow-hidden rounded-md border border-line bg-panel">
      <div className="flex h-10 items-center justify-between gap-4 border-b border-line px-4 font-mono text-[12px] text-ink-dim">
        <span className="min-w-0 truncate text-ink">{title}</span>
        {meta && <span className="shrink-0">{meta}</span>}
      </div>
      <div className={flush ? '' : 'p-4 sm:p-5'}>{children}</div>
      {footer && (
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 border-t border-line px-4 py-2.5 font-mono text-[12px] text-ink-dim">
          {footer}
        </div>
      )}
    </div>
  )
}

/** Copy a command, with a short confirmation. */
function useCopy() {
  const [copied, setCopied] = useState(false)
  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 1400)
    } catch {
      /* clipboard blocked: the text is still selectable */
    }
  }
  return [copied, copy, () => setCopied(false)] as const
}

const INSTALL_ONE = 'curl -fsSL https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/install.sh | sh'

/** The install one-liner as a single copyable row. */
export function InstallLine() {
  const [copied, copy] = useCopy()
  return (
    <button
      onClick={() => copy(INSTALL_ONE)}
      className="group flex w-full max-w-xl items-center gap-3 rounded-md border border-line bg-panel px-4 py-3 text-left font-mono text-[12.5px] transition-colors hover:border-ink-dim"
    >
      <span className="text-ink-dim">$</span>
      <span className="min-w-0 flex-1 truncate text-ink">{INSTALL_ONE}</span>
      <span className="shrink-0 text-[12px] text-ink-dim transition-colors group-hover:text-ink">
        {copied ? 'copied' : 'copy'}
      </span>
    </button>
  )
}

/* -------------------------------------------------------- hero diagram */

const CLIENTS = ['OpenAI SDK', 'LangChain', 'curl']
const SERVERS = [
  { name: 'vllm-a', engine: 'vLLM', model: 'llama3:70b' },
  { name: 'vllm-b', engine: 'vLLM', model: 'llama3:70b' },
  { name: 'sglang-a', engine: 'SGLang', model: 'qwen2.5' },
  { name: 'ollama', engine: 'Ollama', model: 'nomic-embed' },
]
const DOES = ['route', 'retry', 'limit', 'cache', 'trace']

/**
 * What inferoute is, in one picture: your apps on the left, one endpoint in the
 * middle, your own servers on the right. A slow dash shows which way requests go.
 */
export function GatewayDiagram() {
  const W = 1000
  const H = 360
  const GX = 380
  const GW = 240
  const GY = 70
  const GH = 250
  const MID = GY + 44 + 2.5 * 38 + 6 // vertical centre of the capability rows
  const cy = [125, 195, 265]
  const sy = [100, 165, 230, 295]
  const BOX = { w: 200, h: 48 }
  return (
    <div className="rounded-md border border-line bg-panel">
      <div className="flex h-10 items-center justify-between border-b border-line px-4 font-mono text-[12px] text-ink-dim">
        <span className="text-ink">your apps → one endpoint → your servers</span>
        <span className="hidden sm:inline">OpenAI API in, OpenAI API out</span>
      </div>

      {/* wide layout */}
      <div className="relative hidden h-[300px] md:block">
        <svg className="absolute inset-0 h-full w-full" viewBox="0 0 1000 300" preserveAspectRatio="none" aria-hidden>
          {cy.map((y, i) => (
            <path
              key={`c${i}`}
              d={`M 230 ${y * 3} C 320 ${y * 3}, 330 150, 410 150`}
              fill="none"
              stroke="var(--line)"
              strokeWidth="1.5"
              vectorEffect="non-scaling-stroke"
            />
          ))}
          {sy.map((y, i) => (
            <g key={`s${i}`}>
              <path
                d={`M 590 150 C 670 150, 680 ${y * 3}, 770 ${y * 3}`}
                fill="none"
                stroke="var(--line)"
                strokeWidth="1.5"
                vectorEffect="non-scaling-stroke"
              />
              <path
                className="flow"
                d={`M 590 150 C 670 150, 680 ${y * 3}, 770 ${y * 3}`}
                fill="none"
                stroke="var(--route)"
                strokeWidth="1.5"
                strokeOpacity="0.7"
                vectorEffect="non-scaling-stroke"
                style={{ animationDelay: `${i * -0.7}s` }}
              />
            </g>
          ))}
        </svg>

        {CLIENTS.map((c, i) => (
          <span
            key={c}
            className="absolute left-[4%] w-[19%] -translate-y-1/2 rounded border border-line bg-void px-3 py-2 font-mono text-xs text-ink-dim"
            style={{ top: `${cy[i]}%` }}
          >
            {c}
          </span>
        ))}

        <div className="absolute left-[41%] top-1/2 w-[18%] -translate-y-1/2 rounded-md border border-route/60 bg-void p-3 text-center shadow-[0_0_0_4px_rgba(198,242,78,0.06)]">
          <Logo className="mx-auto h-6 w-6 text-ink" />
          <div className="mt-1.5 font-display text-sm font-semibold text-ink">inferoute</div>
          <div className="mt-0.5 font-mono text-[10px] text-ink-dim">:8081/v1</div>
          <div className="mt-2.5 flex flex-wrap justify-center gap-1">
            {DOES.map((d) => (
              <span key={d} className="rounded-[3px] border border-line px-1.5 py-0.5 font-mono text-[10px] text-ink-dim">
                {d}
              </span>
            ))}
          </div>
        </div>

        {SERVERS.map((s, i) => (
          <span
            key={s.name}
            className="absolute left-[77%] w-[19%] -translate-y-1/2 rounded border border-line bg-void px-3 py-1.5 font-mono"
            style={{ top: `${sy[i]}%` }}
          >
            <span className="flex items-center justify-between gap-2 text-xs">
              <span className="text-ink">{s.name}</span>
              <span className="text-[10px] text-ink-dim">{s.engine}</span>
            </span>
            <span className="block truncate text-[10px] text-ink-dim">{s.model}</span>
          </span>
        ))}
      </div>

      {/* narrow layout: the same three groups, stacked */}
      <div className="space-y-3 p-4 font-mono text-xs md:hidden">
        <div className="flex flex-wrap gap-1.5">
          {CLIENTS.map((c) => (
            <span key={c} className="rounded border border-line bg-void px-2 py-1 text-ink-dim">
              {c}
            </span>
          ))}
        </div>
        <div className="text-center text-ink-dim">↓</div>
        <div className="rounded-md border border-route/60 bg-void p-3 text-center">
          <span className="font-display text-sm font-semibold text-ink">inferoute</span>
          <span className="ml-2 text-[10px] text-ink-dim">{DOES.join(' · ')}</span>
        </div>
        <div className="text-center text-ink-dim">↓</div>
        <div className="grid grid-cols-2 gap-1.5">
          {SERVERS.map((s) => (
            <span key={s.name} className="rounded border border-line bg-void px-2 py-1.5">
              <span className="text-ink">{s.name}</span> <span className="text-[10px] text-ink-dim">{s.engine}</span>
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}

/* ---------------------------------------------------- one request, traced */

type Tone = 'route' | 'alert' | 'cache'

const STEPS: { label: string; title: string; body: string; at: [number, number]; tone?: Tone }[] = [
  {
    label: 'parse body',
    title: 'Read the model',
    body: 'The model field picks the pool, after model_aliases, so gpt-4o-mini can mean llama3. A body that repeats a field gets a 400 instead of slipping past an allowlist.',
    at: [0, 3],
  },
  {
    label: 'key + limits',
    title: 'Check the key',
    body: "Token bucket per key, a model allowlist, and a token budget that reserves max_tokens up front so a burst of parallel calls can't run far past it.",
    at: [3, 7],
  },
  {
    label: 'admission',
    title: 'Wait your turn, fairly',
    body: 'Past max_concurrent_requests, requests queue instead of failing. Higher priority keys go first, and callers at the same priority take turns.',
    at: [7, 14],
  },
  {
    label: 'cache lookup',
    title: 'Look in the cache',
    body: 'An exact-match lookup in NuclaDB, scoped per caller. Prompts are never stored. This one is a miss.',
    at: [14, 18],
    tone: 'cache',
  },
  {
    label: 'pick backend',
    title: 'Pick the cheapest backend',
    body: 'least_latency keeps a peak-EWMA of each backend’s time to first byte, multiplies by what is already queued there, and takes the cheaper of two random picks.',
    at: [18, 21],
  },
  {
    label: 'vllm-a',
    title: 'Refused. Try the next one.',
    body: 'A refused connection, a 429 or a 503 means the request never started, so another backend is safe. Retries are capped at about 20% of traffic.',
    at: [21, 27],
    tone: 'alert',
  },
  {
    label: 'vllm-b',
    title: 'Stream it straight through',
    body: 'Chunks are flushed as they arrive, never buffered. Once a backend might have the request, it keeps it: no second generation, no double bill.',
    at: [27, 96],
    tone: 'route',
  },
  {
    label: 'settle',
    title: 'Settle the bill',
    body: 'The reserved budget settles to the usage the backend reported. Each attempt was its own OpenTelemetry span, with a traceparent sent to the backend.',
    at: [96, 100],
  },
]

const TONE: Record<Tone | 'none', string> = {
  route: 'var(--route)',
  alert: 'var(--alert)',
  cache: 'var(--cache)',
  none: 'var(--ink-dim)',
}

export function RequestTrace({ heading }: { heading: React.ReactNode }) {
  const [ref, p] = useScrollProgress<HTMLDivElement>()
  const N = STEPS.length
  const active = Math.min(N - 1, Math.floor(p * N * 0.999))
  return (
    <div ref={ref} className="relative lg:h-[320vh]">
      <div className="lg:sticky lg:top-0 lg:flex lg:h-screen lg:items-center">
        <div className="grid w-full gap-10 [&>*]:min-w-0 lg:grid-cols-[0.9fr_1.1fr] lg:gap-14">
          <div>
            {heading}
            <ol className="mt-8">
              {STEPS.map((s, i) => {
                const on = i === active
                return (
                  <li
                    key={s.label}
                    className={`border-l py-2 pl-4 transition-colors duration-300 ${on ? 'border-route' : 'border-line'}`}
                  >
                    <div className={`text-[15px] font-medium transition-colors ${on ? 'text-ink' : 'text-ink-dim'}`}>
                      <span className="mono-num mr-3 text-[12px] text-ink-dim">{String(i + 1).padStart(2, '0')}</span>
                      {s.title}
                    </div>
                    <p
                      className={`grid text-sm leading-relaxed text-ink-dim transition-all duration-500 ${
                        on ? 'mt-1.5 grid-rows-[1fr] opacity-100' : 'grid-rows-[0fr] opacity-0'
                      } max-lg:mt-1.5 max-lg:grid-rows-[1fr] max-lg:opacity-100`}
                    >
                      <span className="overflow-hidden">{s.body}</span>
                    </p>
                  </li>
                )
              })}
            </ol>
          </div>

          <div className="self-center">
            <Panel
              title="POST /v1/chat/completions"
              meta="model llama3"
              footer={
                <>
                  <span>
                    answered by <span className={active >= 6 ? 'text-route' : ''}>{active >= 6 ? 'vllm-b' : '·'}</span>
                  </span>
                  <span>{active >= 6 ? '2 attempts, 1 generation' : active === 5 ? 'retrying' : 'in the gateway'}</span>
                </>
              }
            >
              <div className="relative">
                <div className="pointer-events-none absolute inset-y-0 left-[108px] right-0 grid grid-cols-4">
                  {[0, 1, 2, 3].map((i) => (
                    <span key={i} className="border-l border-dashed border-line" />
                  ))}
                </div>
                <ul className="relative space-y-2.5">
                  {STEPS.map((s, i) => {
                    const f = clamp01(p * N - i)
                    const [a, b] = s.at
                    return (
                      <li key={s.label} className="flex items-center gap-3">
                        <span
                          className={`w-[96px] shrink-0 truncate font-mono text-xs transition-colors ${
                            i === active ? 'text-ink' : f > 0 ? 'text-ink-dim' : 'text-ink-dim/40'
                          }`}
                        >
                          {s.label}
                        </span>
                        <span className="relative h-3 flex-1">
                          <span
                            className="absolute inset-y-0 rounded-[2px]"
                            style={{
                              left: `${a}%`,
                              width: `${Math.max(0.8, (b - a) * f)}%`,
                              background: TONE[s.tone ?? 'none'],
                              opacity: f > 0 ? (i === active ? 1 : 0.5) : 0,
                            }}
                          />
                          {s.tone === 'route' && f > 0.04 && (
                            <span
                              className="stream-ticks absolute inset-y-0 rounded-[2px]"
                              style={{ left: `${a}%`, width: `${(b - a) * f}%` }}
                            />
                          )}
                        </span>
                      </li>
                    )
                  })}
                </ul>
              </div>
            </Panel>
          </div>
        </div>
      </div>
    </div>
  )
}

/* ------------------------------------------------------- prefix affinity */

const CONVS = 6
const TURNS = 6
// round_robin: a shared counter hands each turn to whoever is next, with other
// conversations interleaved. prefix_affinity: turn one goes wherever is free,
// every later turn follows its prefix back.
const rr = (c: number, t: number) => (c * 7 + t * 5 + (t % 3)) % 4
const pa = (c: number) => (c * 3 + 1) % 4

function TurnGrid({ seen, pick }: { seen: boolean; pick: (c: number, t: number) => number }) {
  return (
    <div className="space-y-1.5">
      <div className="flex items-center gap-1.5 font-mono text-[11px] text-ink-dim">
        <span className="w-11 shrink-0" />
        {Array.from({ length: TURNS }, (_, t) => (
          <span key={t} className="flex-1 text-center">
            t{t + 1}
          </span>
        ))}
      </div>
      {Array.from({ length: CONVS }, (_, c) => (
        <div key={c} className="flex items-center gap-1.5">
          <span className="w-11 shrink-0 font-mono text-[12px] text-ink-dim">conv {c + 1}</span>
          {Array.from({ length: TURNS }, (_, t) => {
            const b = pick(c, t)
            const hit = t > 0 && pick(c, t - 1) === b
            return (
              <span
                key={t}
                className={`grid h-6 flex-1 place-items-center rounded-[3px] border font-mono text-[11px] transition-colors duration-500 ${
                  seen && hit ? 'border-route bg-route text-void' : 'border-line text-ink-dim'
                }`}
                style={{ transitionDelay: `${(t * CONVS + c) * 18}ms` }}
              >
                {'abcd'[b]}
              </span>
            )
          })}
        </div>
      ))}
    </div>
  )
}

export function AffinityGrids() {
  const [ref, seen] = useSeen<HTMLDivElement>()
  return (
    <div ref={ref} className="space-y-3">
      <div className="grid gap-4 sm:grid-cols-2">
        <Panel title="round_robin" footer={<><span>cache hit 71.5%</span><span>p99 115 ms</span></>}>
          <TurnGrid seen={seen} pick={rr} />
        </Panel>
        <Panel
          title="prefix_affinity"
          footer={
            <>
              <span className="text-route">cache hit 93.5%</span>
              <span className="text-route">p99 52.2 ms</span>
            </>
          }
        >
          <TurnGrid seen={seen} pick={(c) => pa(c)} />
        </Panel>
      </div>
      <p className="flex flex-wrap items-center gap-x-4 gap-y-1 font-mono text-[12px] text-ink-dim">
        <span className="inline-flex items-center gap-2">
          <span className="h-3 w-3 rounded-[2px] bg-route" /> turn went back to the backend that has its prefix cached
        </span>
        <span>letters are backends a to d</span>
      </p>
    </div>
  )
}

/* ------------------------------------------------------- one slow backend */

const SLOW = [
  { name: 'round_robin', p99: 925, share: 25.0 },
  { name: 'least_pending', p99: 322, share: 8.0 },
  { name: 'least_latency', p99: 161, share: 6.1 },
]

export function SlowBackendChart() {
  const [ref, seen] = useSeen<HTMLDivElement>()
  return (
    <div ref={ref}>
      <Panel
        title="p99 latency with one slow backend"
        meta="traffic it still got"
        footer={<span>4 backends at 40 ms, 1 at 160 ms, 48 connections, medians of 5 runs</span>}
      >
        <div className="grid grid-cols-[104px_1fr_48px] items-center gap-x-4 gap-y-4 sm:grid-cols-[120px_1fr_56px]">
          {SLOW.map((s, i) => {
            const best = s.name === 'least_latency'
            const delay = i * 140
            const w = (s.p99 / 925) * 78
            return (
              <div key={s.name} className="contents">
                <span className={`font-mono text-xs ${best ? 'text-ink' : 'text-ink-dim'}`}>{s.name}</span>
                <span className="relative h-6">
                  <span
                    className="absolute inset-y-0 left-0 rounded-[2px] transition-[width] duration-[1100ms] ease-out"
                    style={{
                      width: seen ? `${w}%` : '0%',
                      transitionDelay: `${delay}ms`,
                      background: best ? 'var(--route)' : 'var(--line)',
                    }}
                  />
                  <span
                    className={`mono-num absolute inset-y-0 flex items-center pl-2 text-xs transition-opacity duration-500 ${best ? 'text-ink' : 'text-ink-dim'}`}
                    style={{ left: `${w}%`, opacity: seen ? 1 : 0, transitionDelay: `${delay + 900}ms` }}
                  >
                    {s.p99} ms
                  </span>
                </span>
                <span className={`mono-num text-right text-xs ${best ? 'text-route' : 'text-ink-dim'}`}>
                  {s.share.toFixed(1)}%
                </span>
              </div>
            )
          })}
        </div>
      </Panel>
    </div>
  )
}

/* -------------------------------------------------- a server goes down */

const RUN_SERIES = [
  { key: 'vllm-a', label: 'vllm-a' },
  { key: 'vllm-b', label: 'vllm-b' },
  { key: 'vllm-c', label: 'vllm-c (slow)' },
]

/** Measured requests per second per backend while one of them is killed and restarted. */
export function FailoverStream() {
  return (
    <Panel
      title="requests per second, by backend"
      meta="measured, 35 s"
      footer={
        <>
          <span>vllm-b killed at 12 s, restarted at 24 s, back in rotation at 26 s</span>
          <span>3 mock backends · least_latency · 12 clients</span>
        </>
      }
    >
      <div className="arc-theme">
        <Streamgraph
          data={FAILOVER_RUN}
          series={RUN_SERIES}
          label="Requests per second by backend during a failover"
          unit="req/s"
          height={240}
          categoryLabel="Time"
        />
      </div>
    </Panel>
  )
}

/* ------------------------------------------------------------ install */

const INSTALL = [
  {
    tab: 'Binary',
    code: `${INSTALL_ONE}
curl -O https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/config.example.json
inferouted -config config.example.json`,
    note: 'Checks the release against checksums.txt, and its cosign signature if cosign is installed.',
  },
  {
    tab: 'Docker',
    code: `docker run -p 8081:8081 \\
  -v $PWD/config.json:/etc/secrets/config.json \\
  ghcr.io/rakshit-gen/inferoute:0.4.0`,
    note: 'Multi-arch, signed with cosign, SBOM and provenance attached.',
  },
  {
    tab: 'Helm',
    code: `helm install gw deploy/helm/inferoute -f values.yaml`,
    note: 'Config in a Secret, /readyz for readiness, a PodDisruptionBudget, optional alerts and a Grafana dashboard.',
  },
  {
    tab: 'No GPU',
    code: `git clone https://github.com/Rakshit-gen/inferoute && cd inferoute
./scripts/local-stack.sh`,
    note: 'The gateway in front of two mock backends that echo prompts back, streaming included, on :8091.',
  },
]

export function InstallTabs() {
  const [i, setI] = useState(0)
  const [copied, copy, reset] = useCopy()
  const cur = INSTALL[i]
  return (
    <Panel
      flush
      title={
        <span role="tablist" className="-ml-4 flex">
          {INSTALL.map((t, k) => (
            <button
              key={t.tab}
              role="tab"
              aria-selected={k === i}
              onClick={() => (setI(k), reset())}
              className={`relative h-10 px-4 transition-colors ${k === i ? 'text-ink' : 'text-ink-dim hover:text-ink'}`}
            >
              {t.tab}
              <span
                className={`absolute inset-x-3 -bottom-px h-px bg-route transition-transform duration-300 ${k === i ? 'scale-x-100' : 'scale-x-0'}`}
              />
            </button>
          ))}
        </span>
      }
      meta={
        <button onClick={() => copy(cur.code)} className="transition-colors hover:text-ink">
          {copied ? 'copied' : 'copy'}
        </button>
      }
      footer={<span>{cur.note}</span>}
    >
      <pre key={i} className="tab-in overflow-x-auto p-4 font-mono text-[12.5px] leading-relaxed text-ink sm:p-5">
        {cur.code}
      </pre>
    </Panel>
  )
}
