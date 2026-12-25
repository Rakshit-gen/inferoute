import type { Metadata } from 'next'
import { Credit } from '@/components/credit'
import { ClerkProvider } from '@clerk/nextjs'
import { IBM_Plex_Sans, Fragment_Mono } from 'next/font/google'
import localFont from 'next/font/local'
import './globals.css'
import { Providers } from './providers'
import { Nav } from '@/components/nav'
import { THEME_INIT } from '@/lib/theme'

const sans = IBM_Plex_Sans({ subsets: ['latin'], weight: ['400', '500', '600', '700'], variable: '--font-sans' })
const mono = Fragment_Mono({ subsets: ['latin'], weight: '400', variable: '--font-mono' })
// One hand-drawn face for every highlight and margin note. Excalifont, SIL OFL 1.1, licence in app/fonts/OFL.txt.
const hand = localFont({ src: './fonts/Excalifont-Regular.woff2', variable: '--font-hand', display: 'swap' })

export const metadata: Metadata = {
  title: 'inferoute',
  description: 'Open source gateway for self-hosted models. One OpenAI endpoint in front of all your GPU servers.',
  openGraph: { type: 'website', siteName: 'inferoute' },
  twitter: { card: 'summary_large_image' },
}

// Clerk reads the same theme tokens, so its dialogs follow light and dark.
const clerkAppearance = {
  variables: {
    colorBackground: 'var(--panel)',
    colorPrimary: 'var(--ink)',
    colorText: 'var(--ink)',
    colorTextSecondary: 'var(--ink-dim)',
    colorInputBackground: 'var(--panel-2)',
    colorInputText: 'var(--ink)',
    colorNeutral: 'var(--ink)',
    borderRadius: '0.375rem',
  },
  elements: {
    formButtonPrimary: 'key key-ink key-sm justify-center',
    socialButtonsBlockButton: 'text-ink',
    socialButtonsBlockButtonText: 'text-ink',
    card: 'border border-line',
  },
}

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning className={`${sans.variable} ${mono.variable} ${hand.variable}`}>
      <head>
        <script dangerouslySetInnerHTML={{ __html: THEME_INIT }} />
      </head>
      <body className="min-h-screen">
        <ClerkProvider appearance={clerkAppearance}>
          <Providers>
            <Nav />
            <main className="relative z-10 mx-auto max-w-6xl px-4 pb-16 pt-6 sm:px-6">{children}</main>
            <Credit />
          </Providers>
        </ClerkProvider>
      </body>
    </html>
  )
}
