'use client'

import { Arrow } from '@/components/arrow'
import Link from 'next/link'
import { usePathname } from 'next/navigation'
import { useQuery } from '@tanstack/react-query'
import { SignedIn, SignedOut, SignInButton, SignUpButton, UserButton, useAuth } from '@clerk/nextjs'
import { fetchMetricsText } from '@/lib/api'
import { Owl } from '@/components/owl'
import { parsePrometheus, summarize } from '@/lib/metrics'
import { useEffect, useRef, useState } from 'react'
import { setTheme, useTheme } from '@/lib/theme'

const GITHUB = 'https://github.com/Rakshit-gen/inferoute'
const PAGES = [
  { href: '/docs', label: 'Docs' },
  { href: '/dashboard', label: 'Dashboard' },
  { href: '/playground', label: 'Playground' },
  { href: '/connections', label: 'Connections' },
  { href: '/settings', label: 'Settings' },
]

function useReqRate(enabled: boolean) {
  const { data } = useQuery({
    queryKey: ['metrics-nav'],
    queryFn: fetchMetricsText,
    refetchInterval: 4000,
    enabled,
    retry: false,
  })
  const prev = useRef<{ t: number; total: number } | null>(null)
  const [rate, setRate] = useState<number | null>(null)

  useEffect(() => {
    if (!data) return
    const total = summarize(parsePrometheus(data)).totalRequests
    const now = performance.now()
    if (prev.current) {
      const dt = (now - prev.current.t) / 1000
      if (dt > 0) setRate(Math.max(0, (total - prev.current.total) / dt))
    }
    prev.current = { t: now, total }
  }, [data])

  return rate
}

export function Nav() {
  const pathname = usePathname()
  const { isSignedIn } = useAuth()
  const onLivePage = pathname.startsWith('/dashboard') || pathname.startsWith('/playground')
  const rate = useReqRate(Boolean(isSignedIn) && onLivePage)

  // The homepage brings its own sticky bar.
  if (pathname === '/') return null

  const theme = useTheme()
  const links = (
    <>
      {PAGES.map((p) => {
        const on = pathname.startsWith(p.href)
        return (
          <Link
            key={p.href}
            href={p.href}
            aria-current={on ? 'page' : undefined}
            className={`shrink-0 rounded-md px-2.5 py-1.5 text-[13px] transition-colors ${on ? 'bg-panel-2 text-ink' : 'text-ink-dim hover:text-ink'}`}
          >
            {p.label}
          </Link>
        )
      })}
    </>
  )

  return (
    <header className="relative z-20 border-b border-line bg-void">
      <div className="mx-auto flex max-w-6xl items-center gap-4 px-4 py-3 sm:px-6">
        <Link href="/" className="flex shrink-0 items-center gap-2 font-display text-lg font-bold tracking-tight text-ink">
          <Owl className="h-7 w-7" />
          <span>infer<span className="text-route">oute</span></span>
        </Link>
        <nav aria-label="Pages" className="hidden items-center gap-0.5 md:flex">
          {links}
        </nav>
        <div className="ml-auto flex items-center gap-3 text-xs text-ink-dim">
          {isSignedIn && onLivePage && (
            <span className="mono-num hidden sm:inline">
              {rate === null ? '-' : rate.toFixed(rate < 10 ? 1 : 0)} req/s
            </span>
          )}
          <a href={GITHUB} target="_blank" rel="noreferrer" aria-label="GitHub" className="hidden rounded-md p-1.5 text-ink-dim hover:text-ink sm:block">
            <svg viewBox="0 0 16 16" className="h-[18px] w-[18px]" fill="currentColor" aria-hidden>
              <path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" />
            </svg>
          </a>
          <button
            type="button"
            onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
            aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            className="rounded-md p-1.5 text-ink-dim hover:text-ink"
          >
            <svg viewBox="0 0 24 24" className="h-[18px] w-[18px]" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" aria-hidden>
              {theme === 'dark' ? (
                <>
                  <circle cx="12" cy="12" r="4" />
                  <path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
                </>
              ) : (
                <path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z" />
              )}
            </svg>
          </button>
          <SignedOut>
            <SignInButton mode="modal" forceRedirectUrl="/dashboard">
              <button className="key key-sm">Sign in</button>
            </SignInButton>
            <SignUpButton mode="modal" forceRedirectUrl="/dashboard">
              <button className="key key-ink key-sm pr-2.5">
                Sign up
                <Arrow size={13} />
              </button>
            </SignUpButton>
          </SignedOut>
          <SignedIn>
            <UserButton afterSignOutUrl="/" />
          </SignedIn>
        </div>
      </div>
      <nav aria-label="Pages" className="flex gap-0.5 overflow-x-auto border-t border-line px-3 py-1.5 [scrollbar-width:none] md:hidden">
        {links}
      </nav>
    </header>
  )
}
