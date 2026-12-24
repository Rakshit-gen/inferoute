'use client'

import Lenis from 'lenis'
import 'lenis/dist/lenis.css'
import { useEffect, useRef, useState } from 'react'
import { useTheme } from '@/lib/theme'

/*
 * Scroll effects for the homepage. One requestAnimationFrame loop drives all of them: Lenis moves the
 * page first, then every effect reads the same scroll position in the same frame, so a canvas and the
 * HTML laid over it can never disagree about where the page is.
 */

type Frame = (now: number) => void
const frames = new Set<Frame>()

function useFrame(fn: Frame) {
  const ref = useRef(fn)
  ref.current = fn
  useEffect(() => {
    const f: Frame = (t) => ref.current(t)
    frames.add(f)
    return () => {
      frames.delete(f)
    }
  }, [])
}

const clamp = (v: number) => Math.max(0, Math.min(1, v))
const smooth = (v: number) => {
  v = clamp(v)
  return v * v * (3 - 2 * v)
}
const reducedMotion = () => typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches

/** 0 when a tall section's top reaches the top of the screen, 1 when its bottom reaches the bottom. */
function pinProgress(el: HTMLElement | null) {
  if (!el) return 0
  const r = el.getBoundingClientRect()
  return clamp(-r.top / Math.max(1, r.height - innerHeight))
}

/** Smooth scrolling for the page, and the shared frame loop. Mount once. */
export function ScrollLoop() {
  useEffect(() => {
    const lenis = reducedMotion()
      ? null
      : new Lenis({
          lerp: 0.1,
          anchors: { offset: -80 },
          // Let sign-in dialogs and anything marked data-lenis-prevent scroll on their own.
          prevent: (node) => !!node.closest?.('.cl-rootBox, .cl-modalContent, [role="dialog"]'),
        })
    let raf = 0
    const loop = (t: number) => {
      lenis?.raf(t)
      frames.forEach((f) => f(t))
      raf = requestAnimationFrame(loop)
    }
    raf = requestAnimationFrame(loop)
    return () => {
      cancelAnimationFrame(raf)
      lenis?.destroy()
    }
  }, [])
  return null
}

/* Words that go from grey to ink as the paragraph moves up the screen. */
export function WordReveal({ text, className = '' }: { text: string; className?: string }) {
  const box = useRef<HTMLParagraphElement>(null)
  const words = text.split(' ')
  const prev = useRef<number[]>([])

  useFrame(() => {
    const el = box.current
    if (!el) return
    const r = el.getBoundingClientRect()
    if (r.bottom < -100 || r.top > innerHeight + 100) return
    // Starts when the top is 85% down the screen, done when the bottom reaches 45%.
    const p = reducedMotion() ? 1 : clamp((innerHeight * 0.85 - r.top) / (innerHeight * 0.4 + r.height))
    const spans = el.children
    for (let i = 0; i < spans.length; i++) {
      const o = 0.16 + 0.84 * clamp(p * words.length * 1.1 - i)
      if (Math.abs((prev.current[i] ?? -1) - o) > 0.005) {
        ;(spans[i] as HTMLElement).style.opacity = o.toFixed(3)
        prev.current[i] = o
      }
    }
  })

  return (
    <p ref={box} className={className}>
      <span className="sr-only">{text}</span>
      {words.map((w, i) => (
        <span key={i} aria-hidden style={{ opacity: 0.16 }}>
          {w}{' '}
        </span>
      ))}
    </p>
  )
}

/* The failover run as an image sequence: 120 pre-rendered frames, scroll picks the frame. */
const SEQ = 120
// Frame numbers follow lib/failover-run.ts: 35 one-second samples over 120 frames.
const EVENTS = [
  { at: 0, text: 'Three servers behind least_latency. vllm-c is the slow one, so it gets very little.' },
  { at: 38, text: 'At 12 s vllm-b is killed. New requests stop going to it.' },
  { at: 42, text: 'Within a second vllm-a has taken over its share. Nothing waits on the dead server.' },
  { at: 80, text: 'At 24 s vllm-b starts again. It gets nothing until it passes a health check.' },
  { at: 88, text: 'By 26 s it is back in rotation, and the split is what it was before.' },
]

export function FailoverSequence() {
  const sec = useRef<HTMLElement>(null)
  const cv = useRef<HTMLCanvasElement>(null)
  const imgs = useRef<HTMLImageElement[]>([])
  const last = useRef(-1)
  const bar = useRef<HTMLDivElement>(null)
  const [step, setStep] = useState(0)
  const stepRef = useRef(0)
  const theme = useTheme()

  useEffect(() => {
    imgs.current = []
    last.current = -1
    const dir = theme === 'dark' ? 'failover-dark' : 'failover'
    const load = (i: number) => {
      if (imgs.current[i]) return
      const im = new Image()
      im.decoding = 'async'
      im.onload = () => {
        if (i === 0 || i === last.current) last.current = -1
      }
      im.src = `/${dir}/${String(i).padStart(3, '0')}.webp`
      imgs.current[i] = im
    }
    load(0)
    // The other frames load once the section is a screen or so away.
    const io = new IntersectionObserver(
      ([e]) => {
        if (!e.isIntersecting) return
        for (let i = 1; i < SEQ; i++) load(i)
        io.disconnect()
      },
      { rootMargin: '150% 0px' },
    )
    if (sec.current) io.observe(sec.current)
    return () => io.disconnect()
  }, [theme])

  useFrame(() => {
    const c = cv.current
    if (!c) return
    const p = pinProgress(sec.current)
    let i = Math.round(p * (SEQ - 1))
    let s = 0
    EVENTS.forEach((e, k) => {
      if (i >= e.at) s = k
    })
    if (stepRef.current !== s) setStep((stepRef.current = s))
    if (bar.current) bar.current.style.transform = `scaleX(${p})`
    // A frame that has not arrived yet: draw the nearest earlier one that has.
    while (i > 0 && !imgs.current[i]?.complete) i--
    const im = imgs.current[i]
    if (!im?.complete || !im.naturalWidth || i === last.current) return
    last.current = i
    c.getContext('2d')!.drawImage(im, 0, 0, c.width, c.height)
  })

  return (
    <section ref={sec} className="relative h-[210vh]" aria-label="vllm-b is killed and restarted, replayed as you scroll">
      <div className="sticky top-0 flex h-screen flex-col justify-center gap-6 py-16">
        <canvas ref={cv} width={1200} height={720} className="mx-auto aspect-[5/3] w-full max-w-5xl mix-blend-multiply" />
        <div className="mx-auto w-full max-w-3xl">
          <div className="relative h-px bg-line">
            <div ref={bar} className="absolute inset-0 origin-left bg-ink" style={{ transform: 'scaleX(0)' }} />
            {EVENTS.slice(1).map((e, k) => (
              <span
                key={e.at}
                className={`absolute top-1/2 h-2 w-2 -translate-x-1/2 -translate-y-1/2 rounded-full border transition-colors ${
                  step > k ? 'border-ink bg-ink' : 'border-line bg-void'
                }`}
                style={{ left: `${(e.at / (SEQ - 1)) * 100}%` }}
              />
            ))}
          </div>
          <p aria-live="polite" className="mt-5 min-h-[3rem] text-center text-[15px] leading-relaxed text-ink sm:text-base">
            {EVENTS[step].text}
          </p>
        </div>
      </div>
    </section>
  )
}

/* The five routing strategies, moving sideways while the page scrolls down. */
const RAIL: { k: string; v: string; when: string; alt: string; dflt?: boolean }[] = [
  {
    k: 'round_robin',
    v: 'Even rotation. Each request goes to the next server in turn.',
    when: 'Servers that are all the same size.',
    alt: 'Four servers numbered 1 to 4. The request goes to server 3, the next in turn.',
    dflt: true,
  },
  {
    k: 'least_pending',
    v: 'Sends the request to the server with the fewest requests still open.',
    when: 'Request lengths that vary a lot.',
    alt: 'Four servers with 3, 1, 4 and 2 open requests. The request goes to the one with 1.',
  },
  {
    k: 'weighted',
    v: 'Random, biased by each server’s weight, so a bigger GPU takes more.',
    when: 'A mixed fleet of large and small GPUs.',
    alt: 'One wider server with weight 2 gets most of the requests, the three with weight 1 get a few.',
  },
  {
    k: 'prefix_affinity',
    v: 'Sends a chat to the server that already served the longest part of its conversation.',
    when: 'Long chats, so the prompt cache is reused.',
    alt: 'One server has the conversation cached on top. The next turn goes to it.',
  },
  {
    k: 'least_latency',
    v: 'Of two random servers, the one with the lower time to first byte times queued requests.',
    when: 'Some servers slower than others.',
    alt: 'Two servers are picked at random. The request goes to the cheaper of the two.',
  },
]

export function StrategyRail({ heading }: { heading: React.ReactNode }) {
  const sec = useRef<HTMLElement>(null)
  const track = useRef<HTMLDivElement>(null)
  const dist = useRef(0)

  useEffect(() => {
    const measure = () => {
      if (track.current) dist.current = Math.max(0, track.current.scrollWidth - innerWidth)
    }
    measure()
    const ro = new ResizeObserver(measure)
    if (track.current) ro.observe(track.current)
    addEventListener('resize', measure)
    return () => {
      ro.disconnect()
      removeEventListener('resize', measure)
    }
  }, [])

  useFrame(() => {
    if (!track.current) return
    // Hold still for the first and last tenth so the first and last card each get a moment.
    const p = smooth((pinProgress(sec.current) - 0.08) / 0.84)
    track.current.style.transform = `translate3d(${-p * dist.current}px,0,0)`
  })

  return (
    <section ref={sec} className="relative h-[260vh]">
      <div className="sticky top-0 ml-[calc(50%-50vw)] flex h-screen w-screen flex-col justify-center overflow-hidden">
        <div className="mx-auto w-full max-w-6xl px-4 sm:px-6">{heading}</div>
        <div ref={track} className="mt-10 flex w-max gap-4 px-[max(1rem,calc(50vw-36rem+1.5rem))] will-change-transform sm:gap-5">
          {RAIL.map((s, i) => (
            <article
              key={s.k}
              className="flex w-[82vw] shrink-0 flex-col rounded-xl border border-line bg-panel p-6 shadow-[0_1px_2px_rgba(0,0,0,0.04)] sm:w-[25rem]"
            >
              <div className="flex items-center justify-between font-mono text-[11px] text-ink-dim">
                <span>
                  {String(i + 1).padStart(2, '0')} / {String(RAIL.length).padStart(2, '0')}
                </span>
                {s.dflt && <span className="rounded border border-line px-1.5 py-0.5">default</span>}
              </div>
              {/* pre-rendered: inferoute in front of four servers, the one it picks drawn in ink */}
              <img
                src={`/strategies/${s.k}.webp`}
                alt={s.alt}
                width={800}
                height={500}
                loading="lazy"
                className="-mx-2 mt-3 aspect-[8/5] w-[calc(100%+1rem)] max-w-none mix-blend-multiply dark:hidden"
              />
              <img
                src={`/strategies/${s.k}-dark.webp`}
                alt={s.alt}
                width={800}
                height={500}
                loading="lazy"
                className="-mx-2 mt-3 hidden aspect-[8/5] w-[calc(100%+1rem)] max-w-none dark:block"
              />
              <h3 className="mt-5 font-mono text-[17px] font-medium text-ink">{s.k}</h3>
              <p className="mt-2 text-sm leading-relaxed text-ink-dim">{s.v}</p>
              <p className="mt-auto border-t border-line pt-4 text-sm text-ink">
                <span className="text-ink-dim">Best for </span>
                {s.when.charAt(0).toLowerCase() + s.when.slice(1)}
              </p>
            </article>
          ))}
        </div>
      </div>
    </section>
  )
}
