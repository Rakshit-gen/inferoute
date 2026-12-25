'use client'

import { usePathname } from 'next/navigation'

// The homepage carries this line in its own footer.
export function Credit() {
  if (usePathname() === '/') return null
  return (
    <footer className="relative z-10 border-t border-line">
      <p className="mx-auto max-w-6xl px-4 py-5 text-sm text-ink-dim sm:px-6">
        Frontend designed by{' '}
        <a
          href="https://www.linkedin.com/in/manya-srivastava-2b0983293/"
          target="_blank"
          rel="noreferrer"
          className="font-medium text-ink underline underline-offset-4 hover:text-route"
        >
          Manya
        </a>
      </p>
    </footer>
  )
}
