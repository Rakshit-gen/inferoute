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
              <span className="absolute -left-px top-0 w-px bg-ink transition-[height] duration-150" style={{ height: `${Math.max(12, frac * 100)}%` }} />
            )}
            <a
              href={`#${id}`}
              aria-current={i === at ? 'location' : undefined}
              className={`block py-1.5 pl-4 text-[13px] leading-snug transition-colors ${i === at ? 'text-ink' : 'text-ink-dim hover:text-ink'}`}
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
      <span aria-hidden className="absolute left-[11px] top-3 w-px origin-top bg-ink" style={{ height: `calc((100% - 1.5rem) * ${fill})` }} />
      {steps.map((s, i) => {
        const lit = i <= at
        return (
          <li key={s.title} data-step className="relative flex gap-5 pb-7 last:pb-0">
            <span
              className={`relative z-10 mt-0.5 grid h-6 w-6 shrink-0 place-items-center rounded-full border font-mono text-[11px] transition-colors duration-300 ${
                i === at ? 'border-ink bg-ink text-void' : lit ? 'border-ink bg-void text-ink' : 'border-line bg-void text-ink-dim'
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
