// Chevron for .key buttons; globals.css draws the shaft in on hover.
export function Arrow({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" fill="none" aria-hidden className="shrink-0 overflow-visible">
      <path className="arrow-shaft" d="M2.5 8H12.25" stroke="currentColor" strokeWidth="1.9" strokeLinecap="round" />
      <path
        className="arrow-head"
        d="M6.25 3.75L10.5 8L6.25 12.25"
        stroke="currentColor"
        strokeWidth="1.9"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  )
}
