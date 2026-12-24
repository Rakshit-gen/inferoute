'use client'

import { useEffect, useRef } from 'react'
import { useTheme } from '@/lib/theme'

/*
 * Hero background: slow topographic contour lines over drifting terrain, one WebGL2 fragment
 * shader in the page's own two colours. Lighter in the middle so the headline stays readable. Paused off screen; one still frame under
 * reduced motion; nothing drawn if WebGL2 is missing.
 */

const VS = `#version 300 es
in vec2 a;
void main() { gl_Position = vec4(a, 0.0, 1.0); }`

const FS = `#version 300 es
precision highp float;
uniform vec2 res;
uniform float time;
uniform vec3 paper;
uniform vec3 ink;
uniform float amount;
out vec4 o;

vec3 perm(vec3 x) { return mod(((x * 34.0) + 1.0) * x, 289.0); }
vec4 perm(vec4 x) { return mod(((x * 34.0) + 1.0) * x, 289.0); }
float noise(vec3 p) {
  vec3 a = floor(p);
  vec3 d = p - a;
  d = d * d * (3.0 - 2.0 * d);
  vec4 b = a.xxyy + vec4(0.0, 1.0, 0.0, 1.0);
  vec4 k1 = perm(b.xyx).xyxy + b.zzww;
  vec4 k2 = perm(k1.xyxy + b.zzww);
  vec4 c = k2 + a.zzzz;
  vec4 k3 = perm(c.xyzw);
  vec4 k4 = perm(c.xyzw + 1.0);
  vec4 o1 = fract(k3 * (1.0 / 41.0));
  vec4 o2 = fract(k4 * (1.0 / 41.0));
  vec4 o3 = o2 * d.z + o1 * (1.0 - d.z);
  vec2 o4 = o3.yw * d.x + o3.xz * (1.0 - d.x);
  return o4.y * d.y + o4.x * (1.0 - d.y);
}
// three octaves only, so the lines stay long and smooth like a survey map
float fbm(vec3 p) {
  float v = 0.0, a = 0.5;
  for (int i = 0; i < 3; i++) { v += a * noise(p); p = p * 2.03 + 11.7; a *= 0.5; }
  return v;
}

void main() {
  vec2 uv = gl_FragCoord.xy / res;
  vec2 p = (gl_FragCoord.xy - 0.5 * res) / res.y * 2.2;
  float t = time;
  // quieter under the headline: an ellipse in the middle third
  float m = smoothstep(0.12, 0.62, length((uv - vec2(0.5, 0.56)) * vec2(1.0, 1.5)));
  float k = amount * (0.22 + 0.78 * m);

  vec2 w = vec2(fbm(vec3(p * 0.35, t * 0.03)), fbm(vec3(p * 0.35 + 4.1, t * 0.03)));
  float h = fbm(vec3(p * 0.45 + 0.9 * w, t * 0.04));
  float x = h * 22.0;
  float d = 0.5 - abs(fract(x) - 0.5);
  float fw = fwidth(x);
  float line = 1.0 - smoothstep(fw * 0.5, fw * 1.5, d);
  // every fifth line heavier, like an index contour
  float major = 1.0 - step(0.5, mod(floor(x), 5.0));
  float heavy = 1.0 - smoothstep(fw, fw * 2.2, d);
  float v = max(line * 0.55, heavy * major);
  o = vec4(mix(paper, ink, clamp(v * k, 0.0, 1.0)), 1.0);
}`

function hexToRgb(s: string): [number, number, number] {
  const h = s.trim().replace('#', '')
  const n = parseInt(h.length === 3 ? h.split('').map((c) => c + c).join('') : h, 16)
  return [((n >> 16) & 255) / 255, ((n >> 8) & 255) / 255, (n & 255) / 255]
}

export function HeroShader({ className = '' }: { className?: string }) {
  const ref = useRef<HTMLCanvasElement>(null)
  const theme = useTheme()

  useEffect(() => {
    const cv = ref.current
    if (!cv) return
    const g = cv.getContext('webgl2', { antialias: false, premultipliedAlpha: false })
    if (!g) return

    const sh = (type: number, src: string) => {
      const s = g.createShader(type)!
      g.shaderSource(s, src)
      g.compileShader(s)
      if (!g.getShaderParameter(s, g.COMPILE_STATUS)) console.warn(g.getShaderInfoLog(s))
      return s
    }
    const prog = g.createProgram()!
    g.attachShader(prog, sh(g.VERTEX_SHADER, VS))
    g.attachShader(prog, sh(g.FRAGMENT_SHADER, FS))
    g.linkProgram(prog)
    if (!g.getProgramParameter(prog, g.LINK_STATUS)) return
    g.useProgram(prog)
    g.bindBuffer(g.ARRAY_BUFFER, g.createBuffer())
    g.bufferData(g.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), g.STATIC_DRAW)
    const loc = g.getAttribLocation(prog, 'a')
    g.enableVertexAttribArray(loc)
    g.vertexAttribPointer(loc, 2, g.FLOAT, false, 0, 0)
    const U = (n: string) => g.getUniformLocation(prog, n)
    const css = getComputedStyle(document.documentElement)
    const dark = theme === 'dark'
    g.uniform3fv(U('paper'), hexToRgb(css.getPropertyValue('--void') || (dark ? '#0b0b0c' : '#fafaf8')))
    g.uniform3fv(U('ink'), hexToRgb(css.getPropertyValue('--ink') || (dark ? '#f4f4f0' : '#0a0a0a')))
    // how much ink the lines may use
    g.uniform1f(U('amount'), dark ? 0.34 : 0.26)
    const uRes = U('res'),
      uTime = U('time')

    const resize = () => {
      const d = Math.min(1.5, devicePixelRatio)
      cv.width = Math.round(cv.clientWidth * d)
      cv.height = Math.round(cv.clientHeight * d)
      g.viewport(0, 0, cv.width, cv.height)
      g.uniform2f(uRes, cv.width, cv.height)
    }
    resize()
    const frame = (s: number) => {
      g.uniform1f(uTime, s)
      g.drawArrays(g.TRIANGLES, 0, 3)
    }
    const start = 40 // seconds into the drift, so the first frame is already shaped
    frame(start)
    const ro = new ResizeObserver(() => {
      resize()
      frame(start)
    })
    ro.observe(cv)
    if (matchMedia('(prefers-reduced-motion: reduce)').matches) return () => ro.disconnect()

    let raf = 0,
      t0 = 0,
      visible = true
    const loop = (now: number) => {
      if (!t0) t0 = now
      frame(start + (now - t0) / 1000)
      raf = requestAnimationFrame(loop)
    }
    const run = () => {
      if (!raf && visible && !document.hidden) raf = requestAnimationFrame(loop)
    }
    const stop = () => {
      cancelAnimationFrame(raf)
      raf = 0
    }
    const io = new IntersectionObserver(([e]) => {
      visible = e.isIntersecting
      visible ? run() : stop()
    })
    io.observe(cv)
    const onVis = () => (document.hidden ? stop() : run())
    document.addEventListener('visibilitychange', onVis)
    run()
    return () => {
      stop()
      io.disconnect()
      ro.disconnect()
      document.removeEventListener('visibilitychange', onVis)
    }
  }, [theme])

  return <canvas ref={ref} aria-hidden className={className} />
}
