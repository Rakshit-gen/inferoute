'use client'

import { useState } from 'react'

const INSTALL_ONE = 'curl -fsSL https://raw.githubusercontent.com/Rakshit-gen/inferoute/main/install.sh | sh'

/** The install one-liner as a single copyable row. */
export function InstallLine() {
  const [copied, setCopied] = useState(false)
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(INSTALL_ONE)
      setCopied(true)
      setTimeout(() => setCopied(false), 1400)
    } catch {
      /* clipboard blocked: the text is still selectable */
    }
  }
  return (
    <button
      onClick={copy}
      className="group flex w-full max-w-xl items-center gap-3 rounded-md border border-line bg-panel px-4 py-3 text-left font-mono text-[12.5px] transition-colors hover:border-ink-dim"
    >
      <span className="text-ink-dim">$</span>
      <span className="min-w-0 flex-1 truncate text-ink">{INSTALL_ONE}</span>
      <span className="shrink-0 text-[12px] text-ink-dim transition-colors group-hover:text-ink">{copied ? 'copied' : 'copy'}</span>
    </button>
  )
}
