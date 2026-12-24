'use client'

import { useEffect, useRef, useState } from 'react'

/*
 * "Ready for production": each row carries a small line drawing of what that feature does.
 * Drawings loop only while their row is on screen (the .on class); reduced motion shows the end state.
 */

const T = { fontFamily: 'var(--font-sans), sans-serif', fontSize: 11 } as const
const C = { ...T, textAnchor: 'middle' } as const

const ART: Record<string, React.ReactNode> = {
  '/metrics': (
    <>
      <path d="M2 44 H198" className="opacity-25" />
      <path pathLength={1} className="ops-draw" d="M2 38 L18 33 L32 36 L50 24 L66 29 L84 18 L100 25 L118 13 L134 20 L152 10 L168 16 L186 7" />
      <circle cx="186" cy="7" r="2.6" className="ops-blink fill-current" />
    </>
  ),
  OTLP: (
    <>
      <rect x="2" y="6" width="190" height="6" rx="1.5" className="ops-grow fill-current stroke-none opacity-30" />
      <rect x="2" y="21" width="48" height="6" rx="1.5" className="ops-grow fill-[var(--alert)] stroke-none" style={{ animationDelay: '.35s' }} />
      <rect x="56" y="36" width="136" height="6" rx="1.5" className="ops-grow fill-current stroke-none" style={{ animationDelay: '.8s' }} />
    </>
  ),
  SIGHUP: (
    <>
      <rect x="2" y="10" width="92" height="28" rx="4" />
      <text x="48" y="28" style={C} className="fill-current stroke-none">v1 serving</text>
      <g className="ops-refuse">
        <rect x="106" y="10" width="92" height="28" rx="4" className="stroke-[var(--alert)]" />
        <text x="152" y="28" style={C} className="fill-[var(--alert)] stroke-none">v2 broken</text>
      </g>
    </>
  ),
  SIGTERM: (
    <>
      {[48, 124, 84, 140].map((w, i) => (
        <rect key={i} x="2" y={5 + i * 10} width={w} height="5" rx="1.5" className="ops-drain fill-current stroke-none" style={{ animationDelay: `${0.3 + i * 0.35}s` }} />
      ))}
      <text x="152" y="28" style={T} className="ops-late fill-current stroke-none">exit 0</text>
    </>
  ),
  '/admin/': (
    <>
      {['a', 'b', 'c'].map((n, i) => (
        <g key={n} className={i === 1 ? 'ops-drainbox' : ''}>
          <rect x={2 + i * 68} y="4" width="58" height="26" rx="4" />
          <circle cx={16 + i * 68} cy="17" r="2.8" className={i === 1 ? 'ops-dot stroke-none' : 'fill-[var(--ok)] stroke-none'} />
          <text x={38 + i * 68} y="21" style={C} className="fill-current stroke-none">{n}</text>
        </g>
      ))}
      <text x="99" y="45" style={C} className="ops-late fill-current stroke-none opacity-70">b draining</text>
    </>
  ),
  '-check': (
    <>
      <text x="2" y="28" style={T} className="fill-current stroke-none">config.json</text>
      <path pathLength={1} d="M92 22 l6 6 l12 -14" className="ops-draw stroke-[var(--ok)] [stroke-width:1.8]" />
      <text x="118" y="28" style={T} className="ops-late fill-[var(--ok)] stroke-none">ok</text>
    </>
  ),
}

export function OpsList({ ops }: { ops: { k: string; v: string }[] }) {
  const ref = useRef<HTMLDListElement>(null)
  const [on, setOn] = useState<Set<number>>(new Set())
  useEffect(() => {
    const rows = ref.current?.querySelectorAll<HTMLElement>('[data-row]')
    if (!rows) return
    const io = new IntersectionObserver(
      (es) =>
        setOn((prev) => {
          const n = new Set(prev)
          for (const e of es) {
            const i = Number((e.target as HTMLElement).dataset.row)
            e.isIntersecting ? n.add(i) : n.delete(i)
          }
          return n
        }),
      { rootMargin: '-10% 0px' },
    )
    rows.forEach((r) => io.observe(r))
    return () => io.disconnect()
  }, [])
  return (
    <dl ref={ref} className="mt-10 grid gap-x-14 sm:grid-cols-2">
      {ops.map((o, i) => (
        <div key={o.k} data-row={i} className={`grid grid-cols-[5rem_1fr] gap-x-5 border-t border-line py-5 ${on.has(i) ? 'on' : ''}`}>
          <dt className="font-mono text-[13px] text-ink">{o.k}</dt>
          <dd className="text-sm leading-relaxed text-ink-dim">
            {o.v}
            <svg viewBox="0 0 200 48" aria-hidden className="ops-art mt-4 h-12 w-[200px] overflow-visible fill-none stroke-current text-ink" strokeWidth={1.2}>
              {ART[o.k]}
            </svg>
          </dd>
        </div>
      ))}
    </dl>
  )
}
