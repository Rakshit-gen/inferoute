'use client'

export function Sparkline({
  points,
  color = 'var(--route)',
  height = 40,
  width = 240,
}: {
  points: number[]
  color?: string
  height?: number
  width?: number
}) {
  if (points.length < 2) {
    return <div style={{ height }} className="flex items-center text-xs text-ink-dim">collecting…</div>
  }
  // Scale to the data, with room above and below, so a steady rate is a line in the middle, not a wall.
  const hi = Math.max(...points)
  const lo = Math.min(...points)
  const pad = (hi - lo) * 0.25 || Math.max(hi * 0.5, 1)
  const max = hi + pad
  const min = Math.max(0, lo - pad)
  const span = max - min || 1
  const step = width / (points.length - 1)
  const d = points
    .map((p, i) => {
      const x = i * step
      const y = height - ((p - min) / span) * (height - 4) - 2
      return `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`
    })
    .join(' ')

  return (
    <svg width={width} height={height} className="w-full" viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none">
      <path d={`M0,${height - 0.5} H${width}`} stroke="var(--line)" vectorEffect="non-scaling-stroke" />
      <path d={`${d} L${width},${height} L0,${height} Z`} fill={color} opacity={0.08} />
      <path d={d} fill="none" stroke={color} strokeWidth={1.5} strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
    </svg>
  )
}
