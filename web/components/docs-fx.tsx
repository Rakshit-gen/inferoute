'use client'

import { useEffect, useRef, useState } from 'react'

/* Contents rail: the section you are reading is lit, with a bar showing how far through it you are. */
export function DocsToc({ toc }: { toc: [string, string][] }) {
  const [at, setAt] = useState(0)
  const [frac, setFrac] = useState(0)
  useEffect(() => {
    let raf = 0
    const read = () => {
      raf = 0
      const line = innerHeight * 0.3
      const tops = toc.map(([id]) => document.getElementById(id)?.getBoundingClientRect().top ?? Infinity)
      let i = 0
      tops.forEach((t, k) => t <= line && (i = k))
      const next = tops[i + 1] ?? document.documentElement.scrollHeight - scrollY
      const span = Math.max(1, next - tops[i])
      setAt(i)
      setFrac(Math.min(1, Math.max(0, (line - tops[i]) / span)))
    }
    const on = () => raf || (raf = requestAnimationFrame(read))
    read()
    addEventListener('scroll', on, { passive: true })
    addEventListener('resize', on)
    return () => (removeEventListener('scroll', on), removeEventListener('resize', on), cancelAnimationFrame(raf))
  }, [toc])
  return (
    <nav aria-label="On this page" className="sticky top-24 hidden max-h-[calc(100vh-8rem)] overflow-y-auto pr-2 lg:block">
      <div className="mb-3 text-[13px] font-medium text-ink">On this page</div>
      <ol className="border-l border-line">
        {toc.map(([id, label], i) => (
          <li key={id} className="relative">
            {i === at && (
              <span className="absolute -left-px top-0 w-px bg-route transition-[height] duration-150" style={{ height: `${Math.max(12, frac * 100)}%` }} />
            )}
            <a
              href={`#${id}`}
              aria-current={i === at ? 'location' : undefined}
              className={`block py-1.5 pl-4 text-[13px] leading-snug transition-colors ${i === at ? 'font-medium text-route' : 'text-ink-dim hover:text-ink'}`}
            >
              {label}
            </a>
          </li>
        ))}
      </ol>
    </nav>
  )
}

/* The request lifecycle: the step under the reading line is lit, and each step shows how a request can end there. */
export function Lifecycle({ steps }: { steps: { title: string; body: string; exit: string; ok?: boolean }[] }) {
  const ref = useRef<HTMLOListElement>(null)
  const [at, setAt] = useState(-1)
  const [fill, setFill] = useState(0)
  useEffect(() => {
    let raf = 0
    const read = () => {
      raf = 0
      const el = ref.current
      if (!el) return
      const line = innerHeight * 0.55
      const items = [...el.querySelectorAll<HTMLElement>('[data-step]')]
      let i = -1
      items.forEach((it, k) => it.getBoundingClientRect().top <= line && (i = k))
      setAt(i)
      const r = el.getBoundingClientRect()
      setFill(Math.min(1, Math.max(0, (line - r.top) / r.height)))
    }
    const on = () => raf || (raf = requestAnimationFrame(read))
    read()
    addEventListener('scroll', on, { passive: true })
    return () => (removeEventListener('scroll', on), cancelAnimationFrame(raf))
  }, [])
  return (
    <ol ref={ref} className="relative mt-6">
      <span aria-hidden className="absolute bottom-3 left-[11px] top-3 w-px bg-line" />
      <span aria-hidden className="absolute left-[11px] top-3 w-px origin-top bg-route" style={{ height: `calc((100% - 1.5rem) * ${fill})` }} />
      {steps.map((s, i) => {
        const lit = i <= at
        return (
          <li key={s.title} data-step className="relative flex gap-5 pb-7 last:pb-0">
            <span
              className={`relative z-10 mt-0.5 grid h-6 w-6 shrink-0 place-items-center rounded-full border font-mono text-[11px] transition-colors duration-300 ${
                i === at ? 'border-route bg-route text-void' : lit ? 'border-ink bg-void text-ink' : 'border-line bg-void text-ink-dim'
              }`}
            >
              {i + 1}
            </span>
            <div className={`min-w-0 flex-1 transition-opacity duration-300 ${lit ? 'opacity-100' : 'opacity-55'}`}>
              <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
                <div className="font-display text-[15px] font-semibold text-ink">{s.title}</div>
                <span
                  className={`rounded border px-1.5 py-px font-mono text-[11px] ${
                    s.ok ? 'border-ok/40 text-ok' : 'border-line text-ink-dim'
                  }`}
                >
                  {s.exit}
                </span>
              </div>
              <p className="mt-1.5 text-sm leading-relaxed text-ink-dim">{s.body}</p>
            </div>
          </li>
        )
      })}
    </ol>
  )
}

/*
 * A token bucket you can watch: an example with burst 5, refilling 2 tokens a second. Requests arrive
 * at random, sometimes in a burst; each takes a token, and one that finds the bucket empty gets 429.
 */
export function TokenBucket() {
  const BURST = 5
  const ref = useRef<HTMLDivElement>(null)
  const [tokens, setTokens] = useState(BURST)
  const [log, setLog] = useState<{ id: number; ok: boolean }[]>([])
  useEffect(() => {
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) return
    let tk = BURST,
      id = 0,
      refill = 0,
      arrive = 0,
      timer = 0
    const push = (ok: boolean) => setLog((l) => [...l.slice(-13), { id: id++, ok }])
    const step = () => {
      // 100 ms ticks: +1 token every 500 ms, arrivals vary between quiet and bursty
      refill += 1
      if (refill >= 5 && tk < BURST) (tk++, (refill = 0))
      arrive -= 1
      if (arrive <= 0) {
        const n = Math.random() < 0.18 ? 4 + Math.floor(Math.random() * 3) : 1
        for (let k = 0; k < n; k++) {
          if (tk > 0) (tk--, push(true))
          else push(false)
        }
        arrive = 3 + Math.floor(Math.random() * 6)
      }
      setTokens(tk)
    }
    const io = new IntersectionObserver(([e]) => {
      clearInterval(timer)
      if (e.isIntersecting) timer = window.setInterval(step, 100)
    })
    if (ref.current) io.observe(ref.current)
    return () => (io.disconnect(), clearInterval(timer))
  }, [])
  return (
    <div ref={ref} className="panel mt-5 overflow-hidden">
      <div className="flex items-center justify-between border-b border-line px-4 py-2.5 text-[13px]">
        <span className="text-ink">one caller&apos;s bucket</span>
        <span className="text-ink-dim">example: burst 5, 2 per second</span>
      </div>
      <div className="grid gap-6 p-5 sm:grid-cols-[auto_1fr] sm:items-center">
        <div>
          <div className="flex gap-1.5" aria-label={`${tokens} of ${BURST} tokens`}>
            {Array.from({ length: BURST }, (_, i) => (
              <span
                key={i}
                className={`h-8 w-5 rounded-[3px] border transition-colors duration-200 ${i < tokens ? 'border-ink bg-ink' : 'border-line bg-transparent'}`}
              />
            ))}
          </div>
          <div className="mt-2 text-[12px] text-ink-dim">
            {tokens} of {BURST} tokens
          </div>
        </div>
        <div className="flex min-h-[2rem] flex-wrap items-center gap-1.5" aria-hidden>
          {log.map((r) => (
            <span
              key={r.id}
              className={`rounded border px-1.5 py-px font-mono text-[11px] ${r.ok ? 'border-line text-ink' : 'border-alert/50 text-alert'}`}
            >
              {r.ok ? '200' : '429'}
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}
