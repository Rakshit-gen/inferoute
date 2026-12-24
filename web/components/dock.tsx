'use client'

import Link from 'next/link'
import { usePathname } from 'next/navigation'
import { useEffect, useRef, type ReactNode } from 'react'
import { setTheme, useTheme } from '@/lib/theme'

/*
 * A dock along the bottom edge. Tiles swell as the pointer passes, the way the macOS dock does:
 * each tile's size falls off with its distance from the pointer, so neighbours grow a little too.
 * Sizes are written straight to the elements; no re-render per mouse move.
 */

const BASE = 46
const MAX = 76
const RANGE = 170

const I = {
  home: <path d="M3.5 10.5 12 3.5l8.5 7V20a1 1 0 0 1-1 1H15v-6H9v6H4.5a1 1 0 0 1-1-1z" />,
  docs: (
    <>
      <path d="M5 4.5A1.5 1.5 0 0 1 6.5 3H19v15H6.5A1.5 1.5 0 0 0 5 19.5z" />
      <path d="M5 19.5A1.5 1.5 0 0 0 6.5 21H19M9 7.5h6M9 11h4" />
    </>
  ),
  dashboard: (
    <>
      <rect x="3.5" y="3.5" width="7" height="9" rx="1.5" />
      <rect x="13.5" y="3.5" width="7" height="5" rx="1.5" />
      <rect x="13.5" y="11.5" width="7" height="9" rx="1.5" />
      <rect x="3.5" y="15.5" width="7" height="5" rx="1.5" />
    </>
  ),
  playground: (
    <>
      <rect x="3" y="4" width="18" height="16" rx="2.5" />
      <path d="m7.5 9.5 3 2.5-3 2.5M12.5 15h4" />
    </>
  ),
  connections: (
    <>
      <rect x="3.5" y="4" width="17" height="6.5" rx="1.5" />
      <rect x="3.5" y="13.5" width="17" height="6.5" rx="1.5" />
      <path d="M7.5 7.25h.01M7.5 16.75h.01M11 7.25h2M11 16.75h2" />
    </>
  ),
  settings: (
    <>
      <path d="M4 7h9M17 7h3M4 12h3M11 12h9M4 17h11M19 17h1" />
      <circle cx="15" cy="7" r="2" />
      <circle cx="9" cy="12" r="2" />
      <circle cx="17" cy="17" r="2" />
    </>
  ),
  sun: (
    <>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4" />
    </>
  ),
  moon: <path d="M20 14.5A8 8 0 0 1 9.5 4a8 8 0 1 0 10.5 10.5z" />,
}

const GH =
  'M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z'

// each tile gets its own colour, like apps in a dock
const pages = [
  { href: '/', label: 'Home', icon: I.home, g: '#62a8ff,#1d5fe0' },
  { href: '/docs', label: 'Docs', icon: I.docs, g: '#ffbe5c,#ee6d12' },
  { href: '/dashboard', label: 'Dashboard', icon: I.dashboard, g: '#4a4a52,#141417' },
  { href: '/playground', label: 'Playground', icon: I.playground, g: '#4ade9b,#0a8f62' },
  { href: '/connections', label: 'Connections', icon: I.connections, g: '#b69cff,#6a2fe0' },
  { href: '/settings', label: 'Settings', icon: I.settings, g: '#cfcfd4,#85858c' },
]

function Tile({ label, g, active, children }: { label: string; g: string; active?: boolean; children: ReactNode }) {
  return (
    <span className="dock-item">
      <span role="tooltip" className="dock-tip">
        {label}
      </span>
      <span className="dock-tile" style={{ '--g': `linear-gradient(180deg,${g})` } as React.CSSProperties}>
        {children}
      </span>
      <span aria-hidden data-on={active} className="dock-dot" />
    </span>
  )
}

const svg = (icon: ReactNode) => (
  <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
    {icon}
  </svg>
)

export function Dock() {
  const path = usePathname()
  const theme = useTheme()
  const bar = useRef<HTMLDivElement>(null)
  const st = useRef({ x: null as number | null, cur: [] as number[], raf: 0 })

  // one spring per tile: every frame read all centres, then write all sizes
  const tick = () => {
    const s = st.current
    s.raf = 0
    const items = bar.current ? [...bar.current.querySelectorAll<HTMLElement>('.dock-item')] : []
    const mids = items.map((el) => {
      const r = el.getBoundingClientRect()
      return r.left + r.width / 2
    })
    let moving = false
    items.forEach((el, i) => {
      const d = s.x === null ? RANGE : Math.abs(s.x - mids[i])
      const want = d < RANGE ? BASE + ((MAX - BASE) * (Math.cos((d / RANGE) * Math.PI) + 1)) / 2 : BASE
      const now = s.cur[i] ?? BASE
      const next = Math.abs(want - now) < 0.2 ? want : now + (want - now) * 0.32
      if (next !== want) moving = true
      s.cur[i] = next
      el.style.setProperty('--s', `${next}px`)
    })
    if (moving) s.raf = requestAnimationFrame(tick)
  }
  const aim = (x: number | null) => {
    if (x !== null && !matchMedia('(hover: hover) and (min-width: 640px)').matches) return
    st.current.x = x
    if (!st.current.raf) st.current.raf = requestAnimationFrame(tick)
  }
  useEffect(() => () => cancelAnimationFrame(st.current.raf), [])

  // a short hop on click, like an app launching
  const hop = (e: React.MouseEvent) => {
    const t = (e.currentTarget as HTMLElement).querySelector<HTMLElement>('.dock-tile')
    if (!t || matchMedia('(prefers-reduced-motion: reduce)').matches) return
    t.classList.remove('dock-hop')
    void t.offsetWidth
    t.classList.add('dock-hop')
  }

  return (
    <nav
      aria-label="Dock"
      className="pointer-events-none fixed inset-x-0 bottom-3 z-40 flex justify-center px-2 print:hidden"
    >
      <div
        ref={bar}
        className="dock pointer-events-auto"
        onMouseMove={(e) => aim(e.clientX)}
        onMouseLeave={() => aim(null)}
      >
        {pages.map((p) => {
          const active = p.href === '/' ? path === '/' : path === p.href || path.startsWith(p.href + '/')
          return (
            <Link key={p.href} href={p.href} aria-label={p.label} aria-current={active ? 'page' : undefined} onClick={hop} className="outline-none">
              <Tile label={p.label} g={p.g} active={active}>
                {svg(p.icon)}
              </Tile>
            </Link>
          )
        })}
        <span aria-hidden className="dock-sep" />
        <a href="https://github.com/Rakshit-gen/inferoute" target="_blank" rel="noreferrer" aria-label="GitHub" onClick={hop} className="outline-none">
          <Tile label="GitHub" g="#3a3a40,#0b0b0d">
            <svg viewBox="0 0 16 16" fill="currentColor" aria-hidden className="!h-[46%] !w-[46%]">
              <path d={GH} />
            </svg>
          </Tile>
        </a>
        <button
          onClick={(e) => {
            hop(e)
            setTheme(theme === 'dark' ? 'light' : 'dark')
          }}
          aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`}
          className="outline-none"
        >
          <Tile label={theme === 'dark' ? 'Light theme' : 'Dark theme'} g={theme === 'dark' ? '#ffd76a,#f59e0b' : '#5b5fc7,#1e1b4b'}>{svg(theme === 'dark' ? I.sun : I.moon)}</Tile>
        </button>
      </div>
    </nav>
  )
}
