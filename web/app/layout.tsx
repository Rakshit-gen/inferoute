import type { Metadata } from 'next'
import { ClerkProvider } from '@clerk/nextjs'
import { IBM_Plex_Sans, IBM_Plex_Mono } from 'next/font/google'
import './globals.css'
import { Providers } from './providers'
import { Nav } from '@/components/nav'
import { DottedRibbon } from '@/components/dotted-ribbon'

const sans = IBM_Plex_Sans({ subsets: ['latin'], weight: ['400', '500', '600', '700'], variable: '--font-sans' })
const mono = IBM_Plex_Mono({ subsets: ['latin'], weight: ['400', '500'], variable: '--font-mono' })

export const metadata: Metadata = {
  title: 'inferoute · dispatch',
  description: 'Live view of the inferoute inference gateway: backends, traffic, cache, routing.',
}

// Dispatch palette, so Clerk's modals/pages match the app.
const clerkAppearance = {
  variables: {
    colorBackground: '#ffffff',
    colorPrimary: '#0a0a0a',
    colorText: '#0a0a0a',
    colorTextSecondary: '#5a5a55',
    colorInputBackground: '#f3f3f0',
    colorInputText: '#0a0a0a',
    borderRadius: '0.375rem',
  },
  elements: {
    formButtonPrimary: 'text-void font-semibold',
    socialButtonsBlockButton: 'text-ink',
    socialButtonsBlockButtonText: 'text-ink',
    card: 'border border-line',
  },
}

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className={`${sans.variable} ${mono.variable}`}>
      <body className="min-h-screen">
        <ClerkProvider appearance={clerkAppearance}>
          <DottedRibbon />
          <Providers>
            <Nav />
            <main className="relative z-10 mx-auto max-w-6xl px-4 pb-20 pt-6 sm:px-6">{children}</main>
          </Providers>
        </ClerkProvider>
      </body>
    </html>
  )
}
