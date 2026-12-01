import { createCipheriv, createDecipheriv, hkdfSync, randomBytes } from 'node:crypto'

// Stored connection keys: AES-256-GCM, with the key derived from
// CONNECTION_KEY_SECRET and the tenant + connection id as associated data,
// so a sealed key copied to another tenant or connection does not open.
const PREFIX = 'v1:'

const keyFrom = (secret: string) =>
  Buffer.from(hkdfSync('sha256', secret, Buffer.alloc(0), 'inferoute connection key', 32))

export function seal(secret: string, plaintext: string, aad: string): string {
  const iv = randomBytes(12)
  const c = createCipheriv('aes-256-gcm', keyFrom(secret), iv)
  c.setAAD(Buffer.from(aad))
  const ct = Buffer.concat([c.update(plaintext, 'utf8'), c.final()])
  return PREFIX + Buffer.concat([iv, c.getAuthTag(), ct]).toString('base64')
}

export function open(secret: string, sealed: string, aad: string): string {
  if (!sealed.startsWith(PREFIX)) throw new Error('unknown sealed key format')
  const raw = Buffer.from(sealed.slice(PREFIX.length), 'base64')
  const d = createDecipheriv('aes-256-gcm', keyFrom(secret), raw.subarray(0, 12))
  d.setAAD(Buffer.from(aad))
  d.setAuthTag(raw.subarray(12, 28))
  return Buffer.concat([d.update(raw.subarray(28)), d.final()]).toString('utf8')
}
