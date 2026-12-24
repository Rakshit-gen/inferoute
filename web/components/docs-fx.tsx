'use client'

import { useEffect, useRef, useState } from 'react'

/* Contents rail: the section you are reading is lit, with a bar showing how far through it you are. */
export function DocsToc({ toc }: { toc: [string, string][] }) {
  const [at, setAt] = useState(0)
  const [frac, setFrac] = useState(0)
  useEffect(() => {
    let raf = 0
    const read = () => {
      raf = 0
      const line = innerHeight * 0.3
      const tops = toc.map(([id]) => document.getElementById(id)?.getBoundingClientRect().top ?? Infinity)
      let i = 0
      tops.forEach((t, k) => t <= line && (i = k))
      const next = tops[i + 1] ?? document.documentElement.scrollHeight - scrollY
      const span = Math.max(1, next - tops[i])
      setAt(i)
      setFrac(Math.min(1, Math.max(0, (line - tops[i]) / span)))
    }
    const on = () => raf || (raf = requestAnimationFrame(read))
    read()
    addEventListener('scroll', on, { passive: true })
    addEventListener('resize', on)
    return () => (removeEventListener('scroll', on), removeEventListener('resize', on), cancelAnimationFrame(raf))
  }, [toc])
  return (
    <nav aria-label="On this page" className="sticky top-24 hidden max-h-[calc(100vh-8rem)] overflow-y-auto pr-2 lg:block">
      <div className="mb-3 text-[13px] font-medium text-ink">On this page</div>
      <ol className="border-l border-line">
        {toc.map(([id, label], i) => (
          <li key={id} className="relative">
            {i === at && (
              <span className="absolute -left-px top-0 w-px bg-ink transition-[height] duration-150" style={{ height: `${Math.max(12, frac * 100)}%` }} />
            )}
            <a
              href={`#${id}`}
              aria-current={i === at ? 'location' : undefined}
              className={`block py-1.5 pl-4 text-[13px] leading-snug transition-colors ${i === at ? 'text-ink' : 'text-ink-dim hover:text-ink'}`}
            >
              {label}
            </a>
          </li>
        ))}
      </ol>
    </nav>
  )
}
