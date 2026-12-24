import Link from 'next/link'
import { Arrow } from '@/components/arrow'
import { HeroShader } from '@/components/hero-shader'
import { Owl } from '@/components/owl'

export default function NotFound() {
  return (
    <div className="relative flex min-h-[70vh] flex-col items-center justify-center text-center">
      <HeroShader className="absolute -top-6 left-1/2 h-full w-screen -translate-x-1/2 [mask-image:linear-gradient(to_bottom,black_70%,transparent)]" />
      <div className="relative">
        <Owl className="mx-auto h-28 w-28 drop-shadow-[0_14px_24px_rgba(37,106,232,0.3)]" />
        <p className="mt-8 text-[13px] text-ink-dim">404</p>
        <h1 className="mt-2 font-display text-3xl font-semibold tracking-tight text-ink sm:text-4xl">This page flew off</h1>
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
