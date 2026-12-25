'use client'

import Link from 'next/link'
import { Owl } from '@/components/owl'

export default function ErrorPage({ reset }: { error: Error; reset: () => void }) {
  return (
    <div className="flex min-h-[60vh] flex-col items-center justify-center text-center">
      <Owl className="h-24 w-24 drop-shadow-[0_12px_20px_rgba(37,106,232,0.28)]" />
      <h1 className="mt-8 font-display text-[40px] font-medium leading-[1.05] tracking-[-0.035em] text-ink">Something went wrong</h1>
      <p className="mt-2 max-w-sm text-ink-dim">This page hit an error. Your connections are not affected.</p>
      <div className="mt-7 flex gap-3">
        <button onClick={reset} className="key key-ink h-10 px-5">
          Try again
        </button>
        <Link href="/" className="key h-10 px-5">
          Back home
        </Link>
      </div>
    </div>
  )
}
