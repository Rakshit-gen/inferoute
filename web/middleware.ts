import { clerkMiddleware, createRouteMatcher } from '@clerk/nextjs/server'
import { NextResponse, type NextFetchEvent, type NextRequest } from 'next/server'
import { isSameOrigin } from './lib/same-origin'

// Pages that require a signed-in user. The API routes under /api/* run their
// own auth() check and return JSON errors, so they're not gated here.
const isProtectedPage = createRouteMatcher([
  '/dashboard(.*)',
  '/playground(.*)',
  '/connections(.*)',
  '/settings(.*)',
])

const PROXY_URL = process.env.NEXT_PUBLIC_CLERK_PROXY_URL

// Production runs on a vercel.app address, where Clerk's own subdomain can't be set up, so Clerk is
// served through this site at /__clerk (Clerk's proxy mode). Only on when NEXT_PUBLIC_CLERK_PROXY_URL is set.
function clerkProxy(req: NextRequest) {
  const url = new URL(req.url)
  url.protocol = 'https'
  url.host = 'frontend-api.clerk.dev'
  url.port = '443'
  url.pathname = url.pathname.replace(/^\/__clerk/, '') || '/'
  const headers = new Headers(req.headers)
  headers.set('Clerk-Proxy-Url', PROXY_URL!)
  headers.set('Clerk-Secret-Key', process.env.CLERK_SECRET_KEY ?? '')
  headers.set('X-Forwarded-For', req.headers.get('x-forwarded-for') ?? '')
  return NextResponse.rewrite(url, { request: { headers } })
}

const withClerk = clerkMiddleware(async (auth, req) => {
  const host = req.headers.get('x-forwarded-host') ?? req.headers.get('host')
  if (req.nextUrl.pathname.startsWith('/api/') && !isSameOrigin(req.method, req.headers.get('origin'), host)) {
    return NextResponse.json({ error: 'cross-site request refused' }, { status: 403 })
  }
  if (isProtectedPage(req)) await auth.protect()
})

export default function middleware(req: NextRequest, ev: NextFetchEvent) {
  if (PROXY_URL && req.nextUrl.pathname.startsWith('/__clerk')) return clerkProxy(req)
  return withClerk(req, ev)
}

export const config = {
  matcher: [
    '/((?!_next|[^?]*\\.(?:html?|css|js(?!on)|jpe?g|webp|png|gif|svg|ttf|woff2?|ico|csv|docx?|xlsx?|zip|webmanifest)).*)',
    '/(api|trpc)(.*)',
    '/__clerk/(.*)',
  ],
}
