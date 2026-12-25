'use client'

import Link from 'next/link'
import type { ReactNode } from 'react'
import { useEffect, useState } from 'react'
import { Arrow } from '@/components/arrow'
import { InstallLine } from '@/components/install-line'
import { Owl } from '@/components/owl'
import { CONN_HINT, useConnections } from '@/lib/use-connections'

/** Grey blocks shaped like the page that is loading. */
export function Skeleton({ layout = 'dashboard' }: { layout?: 'dashboard' | 'playground' | 'list' }) {
  if (layout === 'list')
    return (
      <div className="divide-y divide-line">
        {[0, 1].map((i) => (
          <div key={i} className="flex items-center gap-3 p-4">
            <span className="skel h-2.5 w-2.5 rounded-full" />
            <span className="skel h-3.5 w-32" />
            <span className="skel ml-2 hidden h-3.5 w-56 sm:block" />
            <span className="skel ml-auto h-7 w-20 rounded-lg" />
          </div>
        ))}
      </div>
    )
  if (layout === 'playground')
    return (
      <div aria-hidden className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <div className="skel h-80" />
        <div className="skel h-80" />
      </div>
    )
  return (
    <div aria-hidden className="space-y-6">
      <div className="skel h-28" />
      <div className="skel h-56" />
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="skel h-72" />
        <div className="skel h-72" />
      </div>
    </div>
  )
}

/** Shown on data pages when the account has no gateway yet: what to do, in order, over a ghost of the page. */
export function EmptyGateway({
  title,
  body,
  layout = 'dashboard',
}: {
  title: string
  body: string
  layout?: 'dashboard' | 'playground'
}) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)]">
      <div aria-hidden className="pointer-events-none opacity-60 [grid-area:1/1] [mask-image:linear-gradient(to_bottom,black,transparent_85%)]">
        <Skeleton layout={layout} />
      </div>
      <div className="relative z-10 flex justify-center self-start pt-6 [grid-area:1/1] sm:px-1 sm:pt-10">
        <div className="panel w-full min-w-0 max-w-2xl p-5 shadow-[0_24px_60px_-24px_rgb(0_0_0/0.25)] sm:p-8">
          <div className="flex items-start gap-4">
            <Owl className="h-12 w-12 shrink-0 drop-shadow-[0_6px_12px_rgba(37,106,232,0.3)]" />
            <div>
              <h2 className="font-display text-[28px] font-medium tracking-[-0.02em] text-ink">{title}</h2>
              <p className="mt-1 text-[15px] leading-relaxed text-ink-dim">{body}</p>
            </div>
          </div>
          <ol className="mt-7 space-y-5">
            <Step n={1} title="Start a gateway">
              <p className="mb-2">On any machine that can reach your model servers:</p>
              <InstallLine />
            </Step>
            <Step n={2} title="Add its address here">
              Paste the gateway URL, and its API key if it has one, on the Connections page. It stays private to your account.
            </Step>
            <Step n={3} title="Come back">
              This page fills in on its own once the gateway answers.
            </Step>
          </ol>
          <div className="mt-8 flex flex-wrap items-center gap-3">
            <Link href="/connections" className="key key-ink h-10 gap-2 pl-4 pr-3">
              Add a connection
              <Arrow />
            </Link>
            <Link href="/docs#getting-started" className="key h-10 px-4">
              Setup guide
            </Link>
            <span className="text-[13px] text-ink-dim">No GPU? The guide runs it against mock servers.</span>
          </div>
        </div>
      </div>
    </div>
  )
}

function Step({ n, title, children }: { n: number; title: string; children: ReactNode }) {
  return (
    <li className="flex gap-4">
      <span className="mt-px grid h-6 w-6 shrink-0 place-items-center rounded-full border border-line bg-panel-2 text-[12px] font-medium text-ink">
        {n}
      </span>
      <div className="min-w-0 flex-1 text-[14px] leading-relaxed text-ink-dim">
        <div className="mb-0.5 font-medium text-ink">{title}</div>
        {children}
      </div>
    </li>
  )
}

/**
 * Page header plus whichever body is right: the empty state when there is no gateway, grey blocks
 * while the list loads, the page otherwise. If the last visit had no connections, the empty state
 * shows at once instead of after the fetch.
 */
export function GatewayGate({
  title,
  blurb,
  empty,
  layout = 'dashboard',
  children,
}: {
  title: string
  blurb: string
  empty: { title: string; body: string }
  layout?: 'dashboard' | 'playground'
  children: ReactNode
}) {
  const { active, isLoading } = useConnections()
  const [hint, setHint] = useState<string | null>(null)
  useEffect(() => {
    try {
      setHint(localStorage.getItem(CONN_HINT))
    } catch {}
  }, [])
  const none = isLoading ? hint === '0' : !active

  return (
    <div className="space-y-6">
      <div>
        <h1 className="font-display text-[40px] font-medium leading-[1.05] tracking-[-0.035em]">{title}</h1>
        <p className="text-sm text-ink-dim">{blurb}</p>
      </div>
      {none ? <EmptyGateway {...empty} layout={layout} /> : isLoading ? <Skeleton layout={layout} /> : children}
    </div>
  )
}
