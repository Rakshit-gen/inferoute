'use client'

import Lenis from 'lenis'
import 'lenis/dist/lenis.css'
import { useEffect, useRef, useState } from 'react'

/*
 * Scroll lab: six scroll effects side by side, so they can be judged before any goes on the homepage.
 * Everything runs off one requestAnimationFrame loop. Lenis moves the page first, then every effect
 * reads the same scroll position in the same frame, which is what keeps the WebGL and DOM in step.
 */

type Frame = () => void
const frames = new Set<Frame>()

function useFrame(fn: Frame) {
  const ref = useRef(fn)
  ref.current = fn
  useEffect(() => {
    const f = () => ref.current()
    frames.add(f)
    return () => {
      frames.delete(f)
    }
  }, [])
}

const clamp = (v: number) => Math.max(0, Math.min(1, v))

/** 0 when the section's top reaches the top of the screen, 1 when its bottom reaches the bottom. */
function pinProgress(el: HTMLElement | null) {
  if (!el) return 0
  const r = el.getBoundingClientRect()
  return clamp(-r.top / Math.max(1, r.height - innerHeight))
}

function Label({ n, name, children }: { n: string; name: string; children: React.ReactNode }) {
  return (
    <div className="mx-auto max-w-5xl px-5">
      <div className="flex items-baseline gap-3 font-mono text-xs text-ink-dim">
        <span>{n}</span>
        <span className="h-px flex-1 bg-line" />
      </div>
      <h2 className="mt-3 font-display text-2xl font-semibold tracking-[-0.02em] sm:text-3xl">{name}</h2>
      <p className="mt-2 max-w-xl text-sm leading-relaxed text-ink-dim">{children}</p>
    </div>
  )
}

/* 1. Image sequence: 90 pre-rendered frames of a dotted sphere, drawn to a canvas by scroll position. */
const SEQ = 90
function ImageSequence() {
  const sec = useRef<HTMLElement>(null)
  const cv = useRef<HTMLCanvasElement>(null)
  const imgs = useRef<HTMLImageElement[]>([])
  const last = useRef(-1)
  const [loaded, setLoaded] = useState(0)

  useEffect(() => {
    let n = 0
    imgs.current = Array.from({ length: SEQ }, (_, i) => {
      const im = new Image()
      im.decoding = 'async'
      im.onload = () => {
        n++
        if (n % 10 === 0 || n === SEQ) setLoaded(n)
        if (i === 0) last.current = -1
      }
      im.src = `/lab/seq/${String(i).padStart(3, '0')}.webp`
      return im
    })
  }, [])

  useFrame(() => {
    const c = cv.current
    if (!c) return
    let i = Math.round(pinProgress(sec.current) * (SEQ - 1))
    // A frame that has not arrived yet: show the nearest earlier one that has.
    while (i > 0 && !imgs.current[i]?.complete) i--
    const im = imgs.current[i]
    if (!im?.complete || i === last.current) return
    last.current = i
    const ctx = c.getContext('2d')!
    ctx.drawImage(im, 0, 0, c.width, c.height)
  })

  return (
    <section ref={sec} className="relative h-[300vh]">
      <div className="sticky top-0 flex h-screen items-center justify-center">
        <canvas ref={cv} width={720} height={720} className="aspect-square w-[min(80vw,64vh)]" />
        <span className="absolute bottom-6 font-mono text-xs text-ink-dim">
          {loaded < SEQ ? `loading frames ${loaded}/${SEQ}` : `${SEQ} frames, 3.5 MB`}
        </span>
      </div>
    </section>
  )
}

/* 2. Video scrubbed by scroll. Encoded with every frame a keyframe, so seeking never has to decode forward. */
function VideoScrub() {
  const sec = useRef<HTMLElement>(null)
  const vid = useRef<HTMLVideoElement>(null)
  const cur = useRef(0)

  useFrame(() => {
    const v = vid.current
    if (!v || !v.duration || v.readyState < 2) return
    const target = pinProgress(sec.current) * (v.duration - 0.05)
    // Ease toward the target instead of jumping, and skip seeks smaller than a frame.
    cur.current += (target - cur.current) * 0.25
    if (Math.abs(v.currentTime - cur.current) > 1 / 60 && !v.seeking) v.currentTime = cur.current
  })

  return (
    <section ref={sec} className="relative h-[300vh]">
      <div className="sticky top-0 flex h-screen items-center justify-center px-5">
        <video
          ref={vid}
          src="/lab/ribbon.mp4"
          muted
          playsInline
          preload="auto"
          className="w-full max-w-4xl rounded-xl border border-line"
        />
      </div>
    </section>
  )
}

/* 4. WebGL and DOM on one scroll. A wave of points in WebGL, labels in HTML pinned to three of its points. */
const VS = `
attribute vec2 a;
uniform float t;
uniform float asp;
uniform float dpr;
varying float d;
void main() {
  float h = sin(a.x * 3.0 + t * 6.0) * 0.18 + sin(a.y * 4.0 - t * 4.0) * 0.12;
  float z = a.y * 1.4 + 3.0;
  gl_Position = vec4(a.x * 1.8 / z * 2.0 / asp, (h - 0.5) / z * 2.0 + 0.2, 0.0, 1.0);
  d = 1.0 - (z - 1.6) / 2.8;
  gl_PointSize = (1.5 + 3.5 * d) * dpr;
}`
const FS = `
precision mediump float;
varying float d;
void main() {
  vec2 q = gl_PointCoord - 0.5;
  if (dot(q, q) > 0.25) discard;
  float c = mix(0.78, 0.12, d);
  gl_FragColor = vec4(vec3(c), 1.0);
}`
/** The same maths as the shader, so an HTML label can sit exactly on a point. */
function project(ax: number, ay: number, t: number, asp: number) {
  const h = Math.sin(ax * 3 + t * 6) * 0.18 + Math.sin(ay * 4 - t * 4) * 0.12
  const z = ay * 1.4 + 3
  return [((ax * 1.8) / z) * 2 / asp, ((h - 0.5) / z) * 2 + 0.2]
}
const PINS = [
  { a: [-0.55, 0.3], name: 'vllm-a' },
  { a: [0.05, -0.45], name: 'vllm-b' },
  { a: [0.6, 0.15], name: 'sglang-c' },
]

function WebGLSync() {
  const sec = useRef<HTMLElement>(null)
  const cv = useRef<HTMLCanvasElement>(null)
  const pins = useRef<(HTMLDivElement | null)[]>([])
  const gl = useRef<{ g: WebGLRenderingContext; u: Record<string, WebGLUniformLocation | null>; n: number } | null>(null)
  const prevT = useRef(0)
  const [lag, setLag] = useState(false)
  const lagRef = useRef(lag)
  lagRef.current = lag

  useEffect(() => {
    const c = cv.current!
    const g = c.getContext('webgl', { antialias: true, premultipliedAlpha: false })
    if (!g) return
    const sh = (type: number, src: string) => {
      const s = g.createShader(type)!
      g.shaderSource(s, src)
      g.compileShader(s)
      return s
    }
    const p = g.createProgram()!
    g.attachShader(p, sh(g.VERTEX_SHADER, VS))
    g.attachShader(p, sh(g.FRAGMENT_SHADER, FS))
    g.linkProgram(p)
    g.useProgram(p)
    const pts: number[] = []
    const NX = 110,
      NY = 48
    for (let y = 0; y < NY; y++) for (let x = 0; x < NX; x++) pts.push((x / (NX - 1)) * 2 - 1, (y / (NY - 1)) * 2 - 1)
    g.bindBuffer(g.ARRAY_BUFFER, g.createBuffer())
    g.bufferData(g.ARRAY_BUFFER, new Float32Array(pts), g.STATIC_DRAW)
    const loc = g.getAttribLocation(p, 'a')
    g.enableVertexAttribArray(loc)
    g.vertexAttribPointer(loc, 2, g.FLOAT, false, 0, 0)
    gl.current = {
      g,
      n: NX * NY,
      u: { t: g.getUniformLocation(p, 't'), asp: g.getUniformLocation(p, 'asp'), dpr: g.getUniformLocation(p, 'dpr') },
    }
  }, [])

  useFrame(() => {
    const s = gl.current,
      c = cv.current
    if (!s || !c) return
    const r = c.getBoundingClientRect()
    if (r.bottom < 0 || r.top > innerHeight) return
    const dpr = Math.min(2, devicePixelRatio)
    const W = Math.round(r.width * dpr),
      H = Math.round(r.height * dpr)
    if (c.width !== W || c.height !== H) {
      c.width = W
      c.height = H
    }
    const t = pinProgress(sec.current) * 1.5
    const asp = r.width / r.height
    const { g, u } = s
    g.viewport(0, 0, W, H)
    g.clearColor(0, 0, 0, 0)
    g.clear(g.COLOR_BUFFER_BIT)
    g.uniform1f(u.t, t)
    g.uniform1f(u.asp, asp)
    g.uniform1f(u.dpr, dpr)
    g.drawArrays(g.POINTS, 0, s.n)
    // Labels use this frame's value, or last frame's when the lag switch is on, to show the drift.
    const lt = lagRef.current ? prevT.current : t
    PINS.forEach((p, i) => {
      const [x, y] = project(p.a[0], p.a[1], lt, asp)
      const el = pins.current[i]
      if (el) el.style.transform = `translate(${(x * 0.5 + 0.5) * r.width}px, ${(0.5 - y * 0.5) * r.height}px)`
    })
    prevT.current = lagRef.current ? prevT.current + (t - prevT.current) * 0.15 : t
  })

  return (
    <section ref={sec} className="relative h-[250vh]">
      <div className="sticky top-0 flex h-screen flex-col items-center justify-center px-5">
        <div className="relative h-[60vh] w-full max-w-5xl">
          <canvas ref={cv} className="absolute inset-0 h-full w-full" />
          {PINS.map((p, i) => (
            <div
              key={p.name}
              ref={(el) => {
                pins.current[i] = el
              }}
              className="pointer-events-none absolute left-0 top-0 will-change-transform"
            >
              <span className="absolute -left-[5px] -top-[5px] h-2.5 w-2.5 rounded-full border-2 border-ink bg-void" />
              <span className="absolute -top-9 left-0 h-7 w-px bg-ink/40" />
              <span className="absolute -top-[3.4rem] -translate-x-1/2 whitespace-nowrap rounded-md border border-line bg-panel px-2 py-1 font-mono text-[11px] shadow-sm">
                {p.name}
              </span>
            </div>
          ))}
        </div>
        <label className="mt-4 flex cursor-pointer items-center gap-2 font-mono text-xs text-ink-dim">
          <input type="checkbox" checked={lag} onChange={(e) => setLag(e.target.checked)} className="accent-ink" />
          let the labels read the scroll late, like two scroll sources would
        </label>
      </div>
    </section>
  )
}

/* 5. Horizontal panels driven by vertical scroll. */
const STRATEGIES = [
  { k: 'round_robin', v: 'Each request goes to the next backend in turn.' },
  { k: 'least_pending', v: 'Goes to the backend with the fewest requests still open.' },
  { k: 'weighted', v: 'Splits traffic by the weights in the config, so a bigger GPU takes more.' },
  { k: 'prefix_affinity', v: 'Sends a follow-up turn back to the backend that already has its prefix cached.' },
  { k: 'least_latency', v: 'Tracks each backend’s time to first byte and picks the cheaper of two random backends.' },
]

function Horizontal() {
  const sec = useRef<HTMLElement>(null)
  const track = useRef<HTMLDivElement>(null)
  const dist = useRef(0)

  useEffect(() => {
    const measure = () => {
      if (track.current) dist.current = Math.max(0, track.current.scrollWidth - innerWidth)
    }
    measure()
    addEventListener('resize', measure)
    return () => removeEventListener('resize', measure)
  }, [])

  useFrame(() => {
    if (track.current) track.current.style.transform = `translate3d(${-pinProgress(sec.current) * dist.current}px,0,0)`
  })

  return (
    <section ref={sec} className="relative" style={{ height: `${STRATEGIES.length * 70}vh` }}>
      <div className="sticky top-0 ml-[calc(50%-50vw)] flex h-screen w-screen items-center overflow-hidden">
        <div ref={track} className="flex gap-5 px-[8vw] will-change-transform">
          {STRATEGIES.map((s, i) => (
            <article
              key={s.k}
              className="flex h-[52vh] w-[78vw] shrink-0 flex-col justify-between rounded-2xl border border-line bg-panel p-7 sm:w-[42vw] lg:w-[30vw]"
            >
              <span className="font-mono text-xs text-ink-dim">0{i + 1} / 05</span>
              <div>
                <h3 className="font-mono text-xl font-medium">{s.k}</h3>
                <p className="mt-3 text-sm leading-relaxed text-ink-dim">{s.v}</p>
              </div>
            </article>
          ))}
        </div>
      </div>
    </section>
  )
}

/* Best 2. Word by word reveal. */
const REVEAL =
  'Point your OpenAI client at one address. inferoute picks the GPU server that will answer fastest, sends a follow-up turn back to the server that already has its prefix cached, and when a server dies halfway through a reply, retries on another one before the first token is lost.'

function WordReveal() {
  const box = useRef<HTMLParagraphElement>(null)
  const words = REVEAL.split(' ')
  const prev = useRef<number[]>([])

  useFrame(() => {
    const el = box.current
    if (!el) return
    const r = el.getBoundingClientRect()
    // Starts when the paragraph's top is 85% down the screen, done when its bottom reaches 40%.
    const p = clamp((innerHeight * 0.85 - r.top) / (innerHeight * 0.45 + r.height))
    const spans = el.children
    for (let i = 0; i < spans.length; i++) {
      const o = 0.14 + 0.86 * clamp(p * words.length * 1.15 - i)
      if (Math.abs((prev.current[i] ?? -1) - o) > 0.01) {
        ;(spans[i] as HTMLElement).style.opacity = String(o)
        prev.current[i] = o
      }
    }
  })

  return (
    <section className="mx-auto max-w-4xl px-5 py-[30vh]">
      <p ref={box} className="font-display text-[1.7rem] font-medium leading-[1.3] tracking-[-0.02em] sm:text-[2.6rem]">
        {words.map((w, i) => (
          <span key={i} style={{ opacity: 0.14 }}>
            {w}{' '}
          </span>
        ))}
      </p>
    </section>
  )
}

export default function Lab() {
  const [smooth, setSmooth] = useState(true)

  useEffect(() => {
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) setSmooth(false)
  }, [])

  useEffect(() => {
    const lenis = smooth ? new Lenis({ lerp: 0.09 }) : null
    let raf = 0
    const loop = (t: number) => {
      lenis?.raf(t)
      frames.forEach((f) => f())
      raf = requestAnimationFrame(loop)
    }
    raf = requestAnimationFrame(loop)
    return () => {
      cancelAnimationFrame(raf)
      lenis?.destroy()
    }
  }, [smooth])

  return (
    <div className="relative z-10 pb-[40vh]">
      <header className="mx-auto max-w-5xl px-5 pb-24 pt-20">
        <h1 className="font-display text-4xl font-semibold tracking-[-0.03em] sm:text-6xl">Scroll lab</h1>
        <p className="mt-4 max-w-xl leading-relaxed text-ink-dim">
          Six scroll effects to judge before any of them goes on the homepage. Scroll slowly, then fast.
        </p>
        <button onClick={() => setSmooth((s) => !s)} className="key key-sm mt-6">
          8 · Smooth scroll: {smooth ? 'on' : 'off'}
        </button>
      </header>

      <Label n="Best 2" name="Words light up as you read">
        Each word goes from grey to black as the paragraph moves up the screen.
      </Label>
      <WordReveal />

      <Label n="Hard 1" name="Image sequence">
        Ninety pre-rendered frames of a dotted sphere. Scroll picks the frame and draws it to a canvas.
      </Label>
      <ImageSequence />

      <Label n="Hard 2" name="Video scrubbed by scroll">
        An 8 second clip where every frame is a keyframe, so seeking backwards stays smooth.
      </Label>
      <VideoScrub />

      <Label n="Hard 4" name="WebGL and HTML on one scroll">
        Points are drawn in WebGL, labels are plain HTML. Both read the same scroll value in the same frame. Tick the
        box to see what happens when they don’t.
      </Label>
      <WebGLSync />

      <Label n="Hard 5" name="Sideways panels from a vertical scroll">
        The five routing strategies, moving sideways while you scroll down.
      </Label>
      <Horizontal />
    </div>
  )
}
