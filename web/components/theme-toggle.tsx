'use client'

import { setTheme, useTheme } from '@/lib/theme'

export function ThemeToggle() {
  const t = useTheme()
  const next = t === 'dark' ? 'light' : 'dark'
  return (
    <button
      onClick={() => setTheme(next)}
      aria-label={`Switch to ${next} theme`}
      title={`Switch to ${next} theme`}
      className="key key-sm !h-8 w-8 justify-center !px-0"
    >
      {t === 'dark' ? (
        <svg viewBox="0 0 24 24" className="h-4 w-4 shrink-0" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" aria-hidden>
          <circle cx="12" cy="12" r="4.5" />
          <path d="M12 1.5v2.5M12 20v2.5M1.5 12H4M20 12h2.5M4.6 4.6l1.8 1.8M17.6 17.6l1.8 1.8M4.6 19.4l1.8-1.8M17.6 6.4l1.8-1.8" />
        </svg>
      ) : (
        <svg viewBox="0 0 24 24" className="h-4 w-4 shrink-0" fill="currentColor" aria-hidden>
          <path d="M20.7 15.1A9 9 0 0 1 8.9 3.3a.75.75 0 0 0-1-.9A10 10 0 1 0 21.6 16.1a.75.75 0 0 0-.9-1Z" />
        </svg>
      )}
    </button>
  )
}
