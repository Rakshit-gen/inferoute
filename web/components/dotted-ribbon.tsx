'use client'

import { useEffect, useRef } from 'react'

const THREADS = 22
const STEP = 9 // px between dots along a thread
const BACK = [196, 196, 190] // light grey, far side of the twist
const FRONT = [38, 38, 36] // near black, near side

/**
 * Ambient background: a ribbon of dotted threads twisting across the page.
 * Each thread sits at an offset across the ribbon; the ribbon rotates along
 * its length, so dots on the near side grow and brighten, far side fades.
 * Canvas 2D, one rAF loop, still frame under prefers-reduced-motion.
 */
export function DottedRibbon({ className = '' }: { className?: string }) {
  const ref = useRef<HTMLCanvasElement>(null)

  useEffect(() => {
    const cv = ref.current
    const g = cv?.getContext('2d')
    if (!cv || !g) return
    const reduce = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    let w = 0
    let h = 0
    let raf = 0

    const resize = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2)
      w = cv.clientWidth
      h = cv.clientHeight
      cv.width = Math.round(w * dpr)
      cv.height = Math.round(h * dpr)
      g.setTransform(dpr, 0, 0, dpr, 0, 0)
    }
    resize()
    addEventListener('resize', resize)
    // Only animate while the hero is on screen.
    let visible = true
    const io = new IntersectionObserver(([en]) => {
      visible = en.isIntersecting
      if (visible && !reduce && !raf) raf = requestAnimationFrame(frame)
    })
    io.observe(cv)

    const draw = (t: number) => {
      g.clearRect(0, 0, w, h)
      const half = Math.min(h * 0.16, 150)
      // Hero copy is centred: keep the ribbon faint behind it so text stays readable.
      const narrow = w < 768
      for (let x = -STEP; x < w + STEP; x += STEP) {
        const e = Math.min(1, Math.abs(x / w - 0.5) / 0.32)
        const fade = narrow ? 0.22 : 0.1 + 0.9 * e * e * (3 - 2 * e)
        const cy = h * 0.42 + Math.sin(x * 0.0035 + t * 0.35) * h * 0.14 + Math.sin(x * 0.009 - t * 0.22) * h * 0.04
        const twist = x * 0.005 + t * 0.6
        const c = Math.cos(twist)
        const s = Math.sin(twist)
        for (let i = 0; i < THREADS; i++) {
          const v = (i / (THREADS - 1)) * 2 - 1
          const z = (v * s + 1) / 2 // 0 far .. 1 near
          const y = cy + v * c * half
          const k = z * z
          g.fillStyle = `rgba(${BACK[0] + (FRONT[0] - BACK[0]) * k | 0},${BACK[1] + (FRONT[1] - BACK[1]) * k | 0},${BACK[2] + (FRONT[2] - BACK[2]) * k | 0},${(0.28 + 0.72 * z) * fade})`
          g.beginPath()
          g.arc(x, y, 0.7 + 1.7 * z, 0, Math.PI * 2)
          g.fill()
        }
      }
    }

    const t0 = performance.now()
    const frame = (now: number) => {
      draw((now - t0) / 1000)
      raf = !reduce && visible ? requestAnimationFrame(frame) : 0
    }
    raf = requestAnimationFrame(frame)

    return () => {
      cancelAnimationFrame(raf)
      removeEventListener('resize', resize)
      io.disconnect()
    }
  }, [])

  return <canvas ref={ref} aria-hidden className={`pointer-events-none ${className}`} />
}
