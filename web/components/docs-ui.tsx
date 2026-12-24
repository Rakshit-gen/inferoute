'use client'

import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'

export type NavGroup = { title: string; items: [id: string, label: string][] }

/* Sidebar: grouped sections, a filter box (⌘K / Ctrl K), and the section you are reading lit up. */
export function DocsNav({ groups }: { groups: NavGroup[] }) {
  const ids = useMemo(() => groups.flatMap((g) => g.items.map(([id]) => id)), [groups])
  const [at, setAt] = useState(ids[0])
  const [q, setQ] = useState('')
  const box = useRef<HTMLInputElement>(null)

  useEffect(() => {
    let raf = 0
    const read = () => {
      raf = 0
      const line = innerHeight * 0.25
      let cur = ids[0]
      for (const id of ids) {
        const t = document.getElementById(id)?.getBoundingClientRect().top ?? Infinity
        if (t <= line) cur = id
      }
      setAt(cur)
    }
    const on = () => raf || (raf = requestAnimationFrame(read))
    read()
    addEventListener('scroll', on, { passive: true })
    const key = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        box.current?.focus()
      }
    }
    addEventListener('keydown', key)
    return () => (removeEventListener('scroll', on), removeEventListener('keydown', key), cancelAnimationFrame(raf))
  }, [ids])

  const shown = groups
    .map((g) => ({ ...g, items: g.items.filter(([, l]) => l.toLowerCase().includes(q.trim().toLowerCase())) }))
    .filter((g) => g.items.length)

  return (
    <nav aria-label="Documentation" className="sticky top-6 hidden max-h-[calc(100vh-3rem)] overflow-y-auto pb-24 pr-3 lg:block">
      <label className="relative mb-6 block">
        <svg viewBox="0 0 20 20" className="pointer-events-none absolute left-2.5 top-1/2 h-4 w-4 -translate-y-1/2 text-ink-dim" fill="none" stroke="currentColor" strokeWidth="1.7" aria-hidden>
          <circle cx="9" cy="9" r="5.5" />
          <path d="m13.5 13.5 3 3" strokeLinecap="round" />
        </svg>
        <input
          ref={box}
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' && shown[0]) location.hash = shown[0].items[0][0]
            if (e.key === 'Escape') setQ('')
          }}
          placeholder="Search docs"
          aria-label="Search docs"
          className="h-9 w-full rounded-lg border border-line bg-panel pl-8 pr-12 text-[13.5px] text-ink outline-none placeholder:text-ink-dim focus:border-route"
        />
        <kbd className="pointer-events-none absolute right-2 top-1/2 -translate-y-1/2 rounded border border-line bg-panel-2 px-1.5 py-px font-sans text-[11px] text-ink-dim">
          ⌘K
        </kbd>
      </label>
      {shown.map((g) => (
        <div key={g.title} className="mb-6">
          <div className="mb-1.5 px-2.5 text-[12.5px] font-semibold text-ink">{g.title}</div>
          <ul>
            {g.items.map(([id, label]) => (
              <li key={id}>
                <a
                  href={`#${id}`}
                  aria-current={id === at ? 'location' : undefined}
                  className={`block rounded-md px-2.5 py-[5px] text-[14px] transition-colors ${
                    id === at ? 'bg-route/10 font-medium text-route' : 'text-ink-dim hover:bg-panel-2 hover:text-ink'
                  }`}
                >
                  {label}
                </a>
              </li>
            ))}
          </ul>
        </div>
      ))}
      {shown.length === 0 && <p className="px-2.5 text-[13.5px] text-ink-dim">Nothing matches.</p>}
    </nav>
  )
}

/* ------------------------------------------------------------ code blocks */

const JSON_TOKEN = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?)/g

function json(line: string, k: number) {
  const out: ReactNode[] = []
  let last = 0
  for (const m of line.matchAll(JSON_TOKEN)) {
    out.push(line.slice(last, m.index))
    const cls = m[2] ? 'text-route' : m[1] ? 'text-ok' : 'text-cache'
    out.push(
      <span key={`${k}-${m.index}`} className={cls}>
        {m[1] ?? m[0]}
      </span>,
    )
    if (m[2]) out.push(m[2])
    last = m.index! + m[0].length
  }
  out.push(line.slice(last))
  return out
}

function shell(line: string, k: number) {
  if (/^\s*#/.test(line)) return <span className="text-ink-dim">{line}</span>
  const out: ReactNode[] = []
  const parts = line.split(/('[^']*'|"[^"]*"|\s+)/)
  let first = true
  parts.forEach((p, i) => {
    if (!p) return
    if (/^\s+$/.test(p)) return out.push(p)
    let cls = ''
    if (first && !/^[A-Z_]+=/.test(p)) {
      cls = 'font-medium text-ink'
      first = false
    } else if (/^['"]/.test(p)) cls = 'text-ok'
    else if (/^-{1,2}\w/.test(p)) cls = 'text-route'
    else if (/^[A-Z_]+=/.test(p)) cls = 'text-cache'
    else if (p === '|' || p === '&' || p === '&&' || p === '\\') {
      cls = 'text-ink-dim'
      if (p === '|' || p === '&&') first = true
    }
    out.push(
      <span key={`${k}-${i}`} className={cls}>
        {p}
      </span>,
    )
  })
  return out
}

export function CodeBlock({ code, title, lang = 'shell' }: { code: string; title?: string; lang?: 'shell' | 'json' | 'text' }) {
  const [done, setDone] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code)
      setDone(true)
      setTimeout(() => setDone(false), 1400)
    } catch {}
  }
  return (
    <div className="group/code mt-5 overflow-hidden rounded-xl border border-line bg-panel">
      <div className="flex h-10 items-center justify-between border-b border-line bg-panel-2/60 pl-4 pr-2">
        <span className="text-[12.5px] font-medium text-ink-dim">{title ?? (lang === 'json' ? 'JSON' : lang === 'shell' ? 'Terminal' : 'Text')}</span>
        <button onClick={copy} className="flex h-7 items-center gap-1.5 rounded-md px-2 text-[12.5px] text-ink-dim transition-colors hover:bg-panel hover:text-ink">
          {done ? (
            <svg viewBox="0 0 16 16" className="h-3.5 w-3.5 text-ok" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden>
              <path d="m3.5 8.5 3 3 6-7" strokeLinecap="round" strokeLinejoin="round" />
            </svg>
          ) : (
            <svg viewBox="0 0 16 16" className="h-3.5 w-3.5" fill="none" stroke="currentColor" strokeWidth="1.5" aria-hidden>
              <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" />
              <path d="M10.5 3.5v-.5A1.5 1.5 0 0 0 9 1.5H4A1.5 1.5 0 0 0 2.5 3v5A1.5 1.5 0 0 0 4 9.5h.5" />
            </svg>
          )}
          {done ? 'Copied' : 'Copy'}
        </button>
      </div>
      <pre className="overflow-x-auto px-4 py-3.5 font-mono text-[13px] leading-[1.7] text-ink">
        {code.split('\n').map((l, i) => (
          <div key={i}>{lang === 'json' ? json(l, i) : lang === 'shell' ? shell(l, i) : l}{l === '' && '\u00a0'}</div>
        ))}
      </pre>
    </div>
  )
}
