import Link from 'next/link'
import { Arrow } from '@/components/arrow'
import { Owl } from '@/components/owl'

export default function NotFound() {
  return (
    <div className="relative flex min-h-[70vh] flex-col items-center justify-center text-center">
      {/* The blue system's Surface gradient */}
      <div aria-hidden className="absolute -top-6 bottom-0 left-1/2 w-screen -translate-x-1/2 bg-[radial-gradient(110%_95%_at_0%_108%,#5681C2_0%,#9DBBF0_22%,#D5E4FF_48%,#F5F9FF_74%,#FFFFFF_100%)]" />
      <div className="relative">
        <Owl className="mx-auto h-28 w-28 drop-shadow-[0_14px_24px_rgba(42,85,146,0.3)]" />
        <p className="mt-8 text-[13px] text-ink-dim">404</p>
        <h1 className="mt-2 font-display text-[44px] font-medium leading-[1.05] tracking-[-0.035em] text-ink sm:text-[52px]">This page flew off</h1>
        <p className="mx-auto mt-3 max-w-sm text-ink-dim">The link may be old, or the address has a typo. Everything else is where you left it.</p>
        <div className="mt-8 flex flex-wrap justify-center gap-3">
          <Link href="/" className="key key-ink h-11 gap-2 pl-5 pr-4">
            Back home
            <Arrow />
          </Link>
          <Link href="/docs" className="key h-11 px-5">
            Read the docs
          </Link>
        </div>
      </div>
    </div>
  )
}
