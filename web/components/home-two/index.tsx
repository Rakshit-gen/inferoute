'use client'

import { forwardRef, memo, useEffect, useRef, type RefObject } from 'react'
import Lenis from 'lenis'
import { useAuth } from '@clerk/nextjs'
import MARKUP from './markup'

/* eslint-disable @typescript-eslint/no-explicit-any */

// Loads a script once; the three files must run in order (three.js, the 3D scenes, the page logic).
// One promise per file, so a second mount (React dev, coming back to /) waits for the same load
// instead of running before the script has finished.
const loads = new Map<string, Promise<void>>()
function load(src: string) {
  let p = loads.get(src)
  if (!p) {
    p = new Promise<void>((ok, fail) => {
      const s = document.createElement('script')
      s.src = src
      s.onload = () => ok()
      s.onerror = () => {
        loads.delete(src)
        s.remove()
        fail(new Error('could not load ' + src))
      }
      document.body.appendChild(s)
    })
    loads.set(src, p)
  }
  return p
}

// The markup must never be rendered twice: React would put the original HTML back and throw away the live DOM
// the logic and 3D scenes are attached to. A fixed __html object and memo keep this div out of every re-render.
const HTML = { __html: MARKUP }
const Markup = memo(
  forwardRef<HTMLDivElement>(function Markup(_, ref) {
    return <div ref={ref} data-home2 suppressHydrationWarning dangerouslySetInnerHTML={HTML} />
  }),
)

// The header in the markup always says Sign in; once signed in, the same link (to /dashboard) says Dashboard.
// Kept in its own component so an auth change re-renders only this, never the markup.
function SignInLabel({ box }: { box: RefObject<HTMLDivElement> }) {
  const { isSignedIn } = useAuth()
  useEffect(() => {
    const a = box.current?.querySelector<HTMLAnchorElement>('[data-signin]')
    if (a) a.textContent = isSignedIn ? 'Dashboard' : 'Sign in'
  }, [box, isSignedIn])
  return null
}

// Homepage 2, as designed. The markup arrives pre-filled for a wide screen; this binds the design's logic to it.
export function HomeTwo() {
  const box = useRef<HTMLDivElement>(null)

  // Smooth, eased wheel scrolling on the homepage; in-page links glide too. Off with reduced motion.
  useEffect(() => {
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) return
    const lenis = new Lenis({ lerp: 0.16, anchors: { offset: -72 } })
    let raf = requestAnimationFrame(function tick(t) {
      lenis.raf(t)
      raf = requestAnimationFrame(tick)
    })
    return () => {
      cancelAnimationFrame(raf)
      lenis.destroy()
    }
  }, [])

  useEffect(() => {
    let L: any
    let gone = false
    const offs: (() => void)[] = []
    ;(async () => {
      await load('/home2/home2.js')
      if (gone || !box.current) return
      const el = box.current
      L = new (window as any).Home2Logic()
      const vals = () => L.renderVals()
      const fill = (t: string, v: any) => t.replace(/\[\[(\w+)\]\]/g, (_, k) => String(v[k]))

      const attrs = [...el.querySelectorAll<HTMLElement>('[data-b]')].map((e) => ({ e, b: JSON.parse(e.dataset.b!) as [string, string][] }))
      const texts = [...el.querySelectorAll<HTMLElement>('[data-bt]')]
      const ifs = [...el.querySelectorAll<HTMLElement>('[data-if]')]
      L.__apply = () => {
        const v = vals()
        for (const { e, b } of attrs)
          for (const [name, t] of b) {
            if (name !== 'style') e.setAttribute(name, fill(t, v))
            else
              for (const d of t.split(';')) {
                const i = d.indexOf(':')
                e.style.setProperty(d.slice(0, i).trim(), fill(d.slice(i + 1), v).trim())
              }
          }
        for (const e of texts) {
          const s = String(v[e.dataset.bt!])
          if (e.textContent !== s) e.textContent = s
        }
        for (const e of ifs) e.style.display = v[e.dataset.if!] ? 'contents' : 'none'
      }
      for (const kind of ['click', 'input']) {
        el.querySelectorAll<HTMLElement>(`[data-on-${kind}]`).forEach((e) => {
          const h = (ev: Event) => vals()[e.getAttribute(`data-on-${kind}`)!](ev)
          e.addEventListener(kind, h)
          offs.push(() => e.removeEventListener(kind, h))
        })
      }
      L.root(el.querySelector('[data-root]'))
      L.__apply()
      L.componentDidMount()
      // The 3D scenes wait for window.IR3D, so they can arrive after the page is already working.
      load('/home2/three.min.js').then(() => load('/home2/ir3d.js')).catch(() => {})
    })()
    return () => {
      gone = true
      offs.forEach((f) => f())
      L?.componentWillUnmount?.()
    }
  }, [])

  return (
    <>
      <Markup ref={box} />
      <SignInLabel box={box} />
    </>
  )
}
