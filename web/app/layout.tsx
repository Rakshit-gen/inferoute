import type { Metadata } from 'next'
import { Credit } from '@/components/credit'
import { ClerkProvider } from '@clerk/nextjs'
import { Inter, Inter_Tight, IBM_Plex_Mono } from 'next/font/google'
import './globals.css'
import { Providers } from './providers'
import { Nav } from '@/components/nav'

// The blue system's type: Inter Tight for headings, Inter for text, IBM Plex Mono for code.
const sans = Inter({ subsets: ['latin'], weight: ['400', '500', '600'], variable: '--font-sans' })
const display = Inter_Tight({ subsets: ['latin'], weight: ['500', '600'], variable: '--font-display' })
const mono = IBM_Plex_Mono({ subsets: ['latin'], weight: ['400', '500'], variable: '--font-mono' })

export const metadata: Metadata = {
  title: 'inferoute',
  description: 'Open source gateway for self-hosted models. One OpenAI endpoint in front of all your GPU servers.',
  openGraph: { type: 'website', siteName: 'inferoute' },
  twitter: { card: 'summary_large_image' },
}

// Clerk reads the same theme tokens, so its dialogs match the site.
const clerkAppearance = {
  variables: {
    colorBackground: '#ffffff',
    colorPrimary: '#2a5592',
    colorText: '#03153d',
    colorTextSecondary: '#2a5592',
    colorInputBackground: '#ffffff',
    colorInputText: '#03153d',
    colorNeutral: '#03153d',
    colorDanger: '#c42b2b',
    fontFamily: 'var(--font-sans), system-ui, sans-serif',
    borderRadius: '14px',
  },
  elements: {
    card: 'rounded-[28px] border border-line shadow-[0_24px_60px_-28px_rgba(3,21,61,0.35)]',
    cardBox: 'rounded-[28px] shadow-none',
    headerTitle: 'font-display font-medium tracking-[-0.02em] text-ink',
    formButtonPrimary: 'key key-ink h-11 w-full justify-center text-[15px] normal-case shadow-none',
    formFieldInput: 'h-11 rounded-[14px] border border-[#86aae6] shadow-none focus:border-route focus:ring-2 focus:ring-route/20',
    socialButtonsBlockButton: 'h-11 rounded-full border border-line bg-panel-2 text-ink shadow-none hover:bg-[#e6efff]',
    socialButtonsBlockButtonText: 'text-ink font-medium',
    footer: 'bg-none bg-panel-2',
    footerActionLink: 'text-route font-medium hover:text-ink',
  },
}

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" suppressHydrationWarning className={`${sans.variable} ${display.variable} ${mono.variable}`}>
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
