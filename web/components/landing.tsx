'use client'

import { useEffect, useRef, useState } from 'react'
import { Streamgraph } from '@/components/vendor/arc/streamgraph/streamgraph'
import { FAILOVER_RUN } from '@/lib/failover-run'

// Colour rules for the whole page: black is the path inferoute chose, violet is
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
    <div className="flex min-w-0 flex-col overflow-hidden rounded-md border border-line bg-panel">
      <div className="flex h-10 items-center justify-between gap-4 border-b border-line px-4 font-mono text-[12px] text-ink-dim">
        <span className="min-w-0 truncate text-ink">{title}</span>
        {meta && <span className="shrink-0">{meta}</span>}
      </div>
      <div className={`flex-1 ${flush ? '' : 'p-4 sm:p-5'}`}>{children}</div>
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

const CLIENTS = [
  { name: 'OpenAI SDK', sub: 'Python, Node' },
  { name: 'LangChain', sub: 'ChatOpenAI' },
  { name: 'curl', sub: 'any HTTP client' },
]
const SERVERS = [
  { name: 'vllm-a', engine: 'vLLM', model: 'llama3:70b' },
  { name: 'vllm-b', engine: 'vLLM', model: 'llama3:70b' },
  { name: 'sglang-a', engine: 'SGLang', model: 'qwen2.5' },
  { name: 'ollama', engine: 'Ollama', model: 'nomic-embed' },
]
const DOES = [
  ['route', 'to a healthy, fast server'],
  ['retry', 'only if it never started'],
  ['limit', 'rate and budget per key'],
  ['cache', 'exact match, per caller'],
  ['trace', 'one span per attempt'],
]

// Elbow connector with rounded corners: across to xm, down or up to y2, across to x2.
function elbow(x1: number, y1: number, xm: number, y2: number, x2: number) {
  const dy = y2 - y1
  if (Math.abs(dy) < 1) return `M ${x1} ${y1} H ${x2}`
  const r = Math.min(10, Math.abs(dy) / 2)
  const sy = Math.sign(dy)
  const sx = Math.sign(x2 - x1)
  return `M ${x1} ${y1} H ${xm - sx * r} Q ${xm} ${y1} ${xm} ${y1 + sy * r} V ${y2 - sy * r} Q ${xm} ${y2} ${xm + sx * r} ${y2} H ${x2}`
}

const MONO = { fontFamily: 'var(--font-mono), monospace' }
const SANS = { fontFamily: 'var(--font-sans), sans-serif' }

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

      <svg viewBox={`0 0 ${W} ${H}`} className="hidden h-auto w-full md:block" role="img" aria-label="Apps send requests to inferoute, which forwards them to your GPU servers">
        <defs>
          <marker id="gw-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" orient="auto">
            <path d="M0 0 L8 4 L0 8 Z" fill="var(--ink-dim)" />
          </marker>
        </defs>

        {/* column labels */}
        <g style={MONO} fontSize="12" fill="var(--ink-dim)">
          <text x="40" y="40">your apps</text>
          <text x={GX + GW / 2} y="40" textAnchor="middle">gateway</text>
          <text x="760" y="40">your servers</text>
        </g>

        {/* apps into the gateway */}
        {cy.map((y, i) => (
          <g key={`c${i}`}>
            <path d={elbow(40 + BOX.w, y, 310, MID, GX)} fill="none" stroke="var(--line)" strokeWidth="1.5" markerEnd={i === 1 ? 'url(#gw-arrow)' : undefined} />
            <path className="flow" d={elbow(40 + BOX.w, y, 310, MID, GX - 8)} fill="none" stroke="var(--ink-dim)" strokeWidth="4" style={{ animationDelay: `${i * -0.8}s` }} />
          </g>
        ))}

        {/* gateway out to servers */}
        {sy.map((y, i) => (
          <g key={`s${i}`}>
            <path d={elbow(GX + GW, MID, 690, y, 760)} fill="none" stroke="var(--line)" strokeWidth="1.5" markerEnd="url(#gw-arrow)" />
            <path className="flow" d={elbow(GX + GW, MID, 690, y, 750)} fill="none" stroke="var(--ink)" strokeWidth="4" style={{ animationDelay: `${i * -0.55}s` }} />
          </g>
        ))}

        {/* apps */}
        {CLIENTS.map((c, i) => (
          <g key={c.name} transform={`translate(40 ${cy[i] - BOX.h / 2})`}>
            <rect width={BOX.w} height={BOX.h} rx="6" fill="var(--panel)" stroke="var(--line)" />
            <text x="14" y="21" fontSize="13" fill="var(--ink)" style={MONO}>{c.name}</text>
            <text x="14" y="37" fontSize="11" fill="var(--ink-dim)" style={MONO}>{c.sub}</text>
          </g>
        ))}

        {/* dithered halo behind the gateway, densest at its centre */}
        <defs>
          <pattern id="gw-dots" width="4" height="4" patternUnits="userSpaceOnUse">
            <circle cx="2" cy="2" r="0.9" fill="var(--ink)" />
          </pattern>
          <radialGradient id="gw-fade">
            <stop offset="0" stopColor="#fff" stopOpacity="0.35" />
            <stop offset="1" stopColor="#fff" stopOpacity="0" />
          </radialGradient>
          <mask id="gw-mask">
            <ellipse cx={GX + GW / 2} cy={GY + GH / 2} rx={GW * 0.95} ry={GH * 0.72} fill="url(#gw-fade)" />
          </mask>
        </defs>
        <rect x={GX - GW / 2} y={GY - 40} width={GW * 2} height={GH + 80} fill="url(#gw-dots)" mask="url(#gw-mask)" />

        {/* the gateway */}
        <g transform={`translate(${GX} ${GY})`}>
          <rect x="-5" y="-5" width={GW + 10} height={GH + 10} rx="11" fill="none" stroke="var(--line)" strokeDasharray="3 4" />
          <rect width={GW} height={GH} rx="8" fill="var(--panel)" stroke="var(--ink)" strokeWidth="1.25" />
          <text x="16" y="28" fontSize="15" fontWeight="600" fill="var(--ink)" style={SANS}>inferoute</text>
          <text x={GW - 16} y="28" fontSize="11" fill="var(--ink-dim)" textAnchor="end" style={MONO}>:8081/v1</text>
          <line x1="0" x2={GW} y1="44" y2="44" stroke="var(--line)" />
          {DOES.map(([k, v], i) => (
            <g key={k} transform={`translate(16 ${44 + 14 + i * 38})`}>
              <text y="12" fontSize="12" fill="var(--ink)" style={MONO}>{k}</text>
              <text y="27" fontSize="11" fill="var(--ink-dim)" style={SANS}>{v}</text>
            </g>
          ))}
        </g>

        {/* servers */}
        {SERVERS.map((s, i) => (
          <g key={s.name} transform={`translate(760 ${sy[i] - BOX.h / 2})`}>
            <rect width={BOX.w} height={BOX.h} rx="6" fill="var(--panel)" stroke="var(--line)" />
            <circle cx="16" cy="17" r="3.5" fill="var(--ok)" />
            <text x="28" y="21" fontSize="13" fill="var(--ink)" style={MONO}>{s.name}</text>
            <text x={BOX.w - 14} y="21" fontSize="11" fill="var(--ink-dim)" textAnchor="end" style={MONO}>{s.engine}</text>
            <text x="28" y="37" fontSize="11" fill="var(--ink-dim)" style={MONO}>{s.model}</text>
          </g>
        ))}
      </svg>

      {/* narrow layout: the same three groups, stacked */}
      <div className="space-y-3 p-4 font-mono text-xs md:hidden">
        <div className="grid grid-cols-3 gap-1.5">
          {CLIENTS.map((c) => (
            <span key={c.name} className="truncate rounded border border-line px-2 py-1.5 text-center text-ink">
              {c.name}
            </span>
          ))}
        </div>
        <div className="mx-auto h-4 w-px bg-line" />
        <div className="rounded-md border border-ink p-3">
          <div className="flex items-baseline justify-between">
            <span className="font-display text-sm font-semibold text-ink">inferoute</span>
            <span className="text-[11px] text-ink-dim">:8081/v1</span>
          </div>
          <div className="mt-2 text-[11px] text-ink-dim">{DOES.map(([k]) => k).join(' · ')}</div>
        </div>
        <div className="mx-auto h-4 w-px bg-line" />
        <div className="grid grid-cols-2 gap-1.5">
          {SERVERS.map((s) => (
            <span key={s.name} className="flex items-center gap-2 rounded border border-line px-2 py-1.5">
              <span className="h-1.5 w-1.5 rounded-full bg-ok" />
              <span className="text-ink">{s.name}</span>
              <span className="ml-auto text-[11px] text-ink-dim">{s.engine}</span>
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
    <div ref={ref} className="relative lg:h-[200vh]">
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
                    <span key={i} className="border-l border-line" />
                  ))}
                </div>
                <ul className="relative space-y-3">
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
                        <span className="relative h-2.5 flex-1">
                          <span
                            className="absolute inset-y-0 rounded-[2px] transition-colors duration-300"
                            style={{
                              left: `${a}%`,
                              width: `${Math.max(0.8, (b - a) * f)}%`,
                              opacity: f > 0 ? 1 : 0,
                              ...(i === active
                                ? { background: TONE[s.tone ?? 'none'] }
                                : {
                                    backgroundImage: `radial-gradient(circle, ${TONE[s.tone ?? 'none']} 0.9px, transparent 1.2px)`,
                                    backgroundSize: '3px 3px',
                                    boxShadow: `inset 0 0 0 1px color-mix(in srgb, ${TONE[s.tone ?? 'none']} 35%, transparent)`,
                                  }),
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
        footer={<span>p99 in ms · 4 backends at 40 ms, 1 at 160 ms, 48 connections, medians of 5 runs</span>}
      >
        <div className="grid grid-cols-[104px_1fr_48px] items-center gap-x-4 gap-y-4 sm:grid-cols-[120px_1fr_56px]">
          <span className="font-mono text-[11px] text-ink-dim">policy</span>
          <span className="relative h-4 font-mono text-[11px] text-ink-dim">
            {[0, 250, 500, 750, 1000].map((t) => (
              <span key={t} className="absolute -translate-x-1/2" style={{ left: `${t / 10}%` }}>
                {t}
              </span>
            ))}
          </span>
          <span className="text-right font-mono text-[11px] text-ink-dim">share</span>
          {SLOW.map((s, i) => {
            const best = s.name === 'least_latency'
            const delay = i * 140
            const w = s.p99 / 10
            return (
              <div key={s.name} className="contents">
                <span className={`font-mono text-xs ${best ? 'text-ink' : 'text-ink-dim'}`}>{s.name}</span>
                <span className="relative h-6 bg-[linear-gradient(to_right,var(--line)_1px,transparent_1px)] bg-[length:25%_100%]">
                  <span
                    className={`absolute inset-y-1 left-0 rounded-[2px] transition-[width] duration-[1100ms] ease-out ${
                      best ? 'bg-route' : 'dither shadow-[inset_0_0_0_1px_var(--line)]'
                    }`}
                    style={{ width: seen ? `${w}%` : '0%', transitionDelay: `${delay}ms` }}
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

/* ------------------------------------------------- benchmarks, sketched */

// Seeded so the server and the browser draw the same wobble.
function rng(seed: number) {
  return () => {
    seed = (seed + 0x6d2b79f5) | 0
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed)
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

// A pen line: a slight bow in the middle and ends that miss by a pixel.
function pen(r: () => number, x1: number, y1: number, x2: number, y2: number) {
  const j = () => (r() - 0.5) * 2
  const len = Math.hypot(x2 - x1, y2 - y1)
  const bow = Math.min(3, len * 0.015)
  const nx = -(y2 - y1) / (len || 1)
  const ny = (x2 - x1) / (len || 1)
  const cx = (x1 + x2) / 2 + nx * bow * j()
  const cy = (y1 + y2) / 2 + ny * bow * j()
  return `M ${x1 + j()} ${y1 + j()} Q ${cx} ${cy} ${x2 + j()} ${y2 + j()}`
}

function penBox(r: () => number, x: number, y: number, w: number, h: number) {
  return [pen(r, x, y, x + w, y), pen(r, x + w, y, x + w, y + h), pen(r, x + w, y + h, x, y + h), pen(r, x, y + h, x, y)].join(' ')
}

type SketchRow = { label: string; value: number; text: string; us?: boolean }

/** Horizontal bars drawn like a whiteboard sketch: hatched fill, double pen outline, hand-written values. */
function SketchBars({ id, rows, max, note }: { id: string; rows: SketchRow[]; max: number; note?: React.ReactNode }) {
  const [ref, seen] = useSeen<HTMLDivElement>()
  const W = 520
  const LX = 150
  const BW = 290
  const RH = 38
  const H = rows.length * RH + 16
  const r = rng(id.length * 9973 + rows.length)
  return (
    <div ref={ref}>
      <svg viewBox={`0 0 ${W} ${H}`} className="h-auto w-full overflow-visible" role="img" aria-label={rows.map((x) => `${x.label} ${x.text}`).join(', ')}>
        <path d={pen(r, LX, 4, LX, H - 4)} fill="none" stroke="var(--ink-dim)" strokeWidth="1.2" strokeLinecap="round" />
        {rows.map((row, i) => {
          const y = 10 + i * RH
          const w = Math.max(3, (row.value / max) * BW)
          const h = RH - 14
          const ink = row.us ? 'var(--ink)' : 'var(--ink-dim)'
          const gap = row.us ? 4 : 6
          const hatch = []
          for (let k = -h; k < w; k += gap) hatch.push(pen(r, LX + k, y + h, LX + k + h, y))
          const delay = `${i * 160}ms`
          return (
            <g key={row.label}>
              <text x={LX - 12} y={y + h / 2 + 4} textAnchor="end" fontSize="12.5" fill={row.us ? 'var(--ink)' : 'var(--ink-dim)'} style={MONO}>
                {row.label}
              </text>
              <clipPath id={`${id}-c${i}`}>
                <rect x={LX} y={y} height={h} width={seen ? w : 0} style={{ transition: `width 900ms cubic-bezier(.2,.8,.2,1) ${delay}` }} />
              </clipPath>
              <g clipPath={`url(#${id}-c${i})`}>
                <path d={hatch.join(' ')} fill="none" stroke={ink} strokeWidth={row.us ? 1.3 : 1} strokeOpacity={row.us ? 0.85 : 0.55} strokeLinecap="round" />
                <path d={penBox(r, LX, y, w, h)} fill="none" stroke={ink} strokeWidth="1.4" strokeLinecap="round" />
                <path d={penBox(r, LX, y, w, h)} fill="none" stroke={ink} strokeWidth="0.8" strokeOpacity="0.6" strokeLinecap="round" />
              </g>
              <text
                x={LX + w + 10}
                y={y + h / 2 + 6}
                fontSize="20"
                fill={row.us ? 'var(--ink)' : 'var(--ink-dim)'}
                className="font-hand transition-opacity duration-500"
                style={{ opacity: seen ? 1 : 0, transitionDelay: `${i * 160 + 700}ms` }}
              >
                {row.text}
              </text>
            </g>
          )
        })}
      </svg>
      {note && <p className="mt-2 font-hand text-[19px] leading-snug text-ink-dim">{note}</p>}
    </div>
  )
}

const BENCH: { id: string; title: string; meta: string; max: number; rows: SketchRow[]; note: React.ReactNode; foot: string }[] = [
  {
    id: 'ovh',
    title: 'requests per second, 64 connections',
    meta: 'more is better',
    max: 140000,
    rows: [
      { label: 'direct', value: 140000, text: '~140k' },
      { label: 'inferoute', value: 65000, text: '~65k', us: true },
      { label: '+ auth', value: 62000, text: '~62k' },
      { label: '+ redis limit', value: 35000, text: '~35k' },
    ],
    note: 'still tens of thousands a second, far more than any GPU behind it',
    foot: 'near-zero-latency mock backend · medians of 3 runs',
  },
  {
    id: 'aff',
    title: 'p99, multi-turn chats',
    meta: 'less is better',
    max: 120,
    rows: [
      { label: 'round_robin', value: 115, text: '115 ms' },
      { label: 'least_pending', value: 109, text: '109 ms' },
      { label: 'prefix_affinity', value: 52.2, text: '52.2 ms', us: true },
    ],
    note: 'sending turns back to the warm cache halves the tail',
    foot: '400 six-turn chats · 4 mock engines with prefix caching · medians of 5',
  },
  {
    id: 'slow',
    title: 'throughput with one slow backend',
    meta: 'more is better',
    max: 560,
    rows: [
      { label: 'round_robin', value: 196, text: '196/s' },
      { label: 'least_pending', value: 473, text: '473/s' },
      { label: 'least_latency', value: 519, text: '519/s', us: true },
    ],
    note: 'round robin keeps feeding the slow one and everything waits',
    foot: '24 connections · 3 backends at 40 ms, 1 at 160 ms · medians of 5',
  },
  {
    id: 'cache',
    title: 'same prompt, asked twice',
    meta: 'less is better',
    max: 706,
    rows: [
      { label: 'cache miss', value: 705.7, text: '705.7 ms' },
      { label: 'cache hit', value: 0.8, text: '0.80 ms', us: true },
    ],
    note: 'a hit never reaches the GPU',
    foot: 'measured on 0.1.0 · backend delayed 700 ms · 20 trials',
  },
]

export function BenchmarkSketches() {
  return (
    <div className="grid gap-4 md:grid-cols-2">
      {BENCH.map((b) => (
        <Panel key={b.id} title={b.title} meta={b.meta} footer={<span>{b.foot}</span>}>
          <SketchBars id={b.id} rows={b.rows} max={b.max} note={b.note} />
        </Panel>
      ))}
    </div>
  )
}
