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

  // Page links, GitHub and the theme switch live in the dock; the bar keeps the brand and the account.
  return (
    <header className="relative z-20 border-b border-line bg-void">
      <div className="mx-auto flex max-w-6xl items-center gap-4 px-4 py-3 sm:px-6">
        <Link href="/" className="flex shrink-0 items-center gap-2 font-display text-lg font-bold tracking-tight text-ink">
          <Owl className="h-7 w-7" />
          <span>infer<span className="text-route">oute</span></span>
        </Link>
        <div className="ml-auto flex items-center gap-3 text-xs text-ink-dim">
          {isSignedIn && onLivePage && (
            <span className="mono-num hidden sm:inline">
              {rate === null ? '-' : rate.toFixed(rate < 10 ? 1 : 0)} req/s
            </span>
          )}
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
    </header>
  )
}
