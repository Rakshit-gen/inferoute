import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { ImageResponse } from 'next/og'

export const alt = 'inferoute: one OpenAI endpoint for all your GPU servers'
export const size = { width: 1200, height: 630 }
export const contentType = 'image/png'

// Contour lines like the hero, drawn as a few offset curves.
const lines = Array.from({ length: 9 }, (_, i) => {
  const y = 120 + i * 52
  return `M -20 ${y} C 260 ${y - 70 + i * 6}, 520 ${y + 80}, 820 ${y - 20} S 1120 ${y - 60 + i * 4}, 1240 ${y + 10}`
})

export default async function OG() {
  const owl = `data:image/svg+xml;base64,${(await readFile(join(process.cwd(), 'app/icon.svg'))).toString('base64')}`
  const font = (w: number) => readFile(join(process.cwd(), `assets/og/plex-${w}.ttf`))
  return new ImageResponse(
    (
      <div style={{ width: '100%', height: '100%', display: 'flex', flexDirection: 'column', justifyContent: 'space-between', background: '#fafaf8', color: '#0a0a0a', padding: 72, fontFamily: 'Plex', position: 'relative' }}>
        <svg width="1200" height="630" viewBox="0 0 1200 630" style={{ position: 'absolute', left: 0, top: 0 }}>
          {lines.map((d, i) => (
            <path key={i} d={d} fill="none" stroke="#0a0a0a" strokeOpacity={i % 4 === 0 ? 0.16 : 0.08} strokeWidth={i % 4 === 0 ? 2 : 1.2} />
          ))}
        </svg>
        <div style={{ display: 'flex', alignItems: 'center', gap: 18, fontSize: 34, fontWeight: 600 }}>
          <img src={owl} width={56} height={56} alt="" />
          inferoute
        </div>
        <div style={{ display: 'flex', flexDirection: 'column' }}>
          <div style={{ fontSize: 76, fontWeight: 600, lineHeight: 1.04, letterSpacing: -2, maxWidth: 900 }}>One OpenAI endpoint for all your GPU servers</div>
          <div style={{ marginTop: 28, fontSize: 30, color: '#5a5a55', maxWidth: 900 }}>
            Open source gateway for self-hosted models. Routes to a healthy server, retries the ones that fail.
          </div>
        </div>
        <div style={{ display: 'flex', fontSize: 24, color: '#5a5a55' }}>github.com/Rakshit-gen/inferoute</div>
      </div>
    ),
    {
      ...size,
      fonts: [
        { name: 'Plex', data: await font(400), weight: 400 },
        { name: 'Plex', data: await font(600), weight: 600 },
      ],
    },
  )
}
