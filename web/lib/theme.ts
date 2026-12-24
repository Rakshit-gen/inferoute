'use client'

import { useEffect, useState } from 'react'

export type Theme = 'light' | 'dark'

/** Runs in <head> before paint: the saved choice, else the system setting. */
export const THEME_INIT = `try{var t=localStorage.getItem('theme');if(t!=='light'&&t!=='dark')t=matchMedia('(prefers-color-scheme: dark)').matches?'dark':'light';document.documentElement.dataset.theme=t}catch(e){}`

export function setTheme(t: Theme) {
  document.documentElement.dataset.theme = t
  try {
    localStorage.setItem('theme', t)
  } catch {}
}

/** The current theme, updated when it changes. */
export function useTheme(): Theme {
  const [t, setT] = useState<Theme>('light')
  useEffect(() => {
    const el = document.documentElement
    const read = () => setT(el.dataset.theme === 'dark' ? 'dark' : 'light')
    read()
    const mo = new MutationObserver(read)
    mo.observe(el, { attributes: true, attributeFilter: ['data-theme'] })
    return () => mo.disconnect()
  }, [])
  return t
}
