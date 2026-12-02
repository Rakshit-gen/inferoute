import 'server-only'
import { randomUUID } from 'crypto'
import { auth, clerkClient } from '@clerk/nextjs/server'
import { assertPublicGateway, gatewayUrl, sameGateway, textField, ValidationError } from './guards'
import { open, seal } from './secret-box'

export interface Connection {
  id: string
  name: string
  url: string // base URL of an inferoute gateway
  apiKey?: string // sent as Authorization: Bearer to that gateway
}

export interface TenantData {
  connections: Connection[]
  activeConnectionId?: string | null
}

// What Clerk holds. apiKeyEnc is the sealed key; apiKey is the plaintext
// form older versions wrote, rewritten sealed on the next save.
type StoredConnection = Omit<Connection, 'apiKey'> & { apiKey?: string; apiKeyEnc?: string }
interface StoredTenant {
  connections?: StoredConnection[]
  activeConnectionId?: string | null
}

export class AuthError extends Error {}

const MAX_CONNECTIONS = 20
const MAX_NAME = 100
const MAX_URL = 2048
const MAX_API_KEY = 1024
const MAX_STORED_BYTES = 7_500 // Clerk allows 8 KB of metadata

/**
 * The tenant is the active Clerk organization when there is one, otherwise
 * the signed-in user. Data lives in that entity's privateMetadata, which
 * `auth()` + `clerkClient` only ever expose for the current caller, so
 * tenant A physically cannot read tenant B's connections or reach B's
 * gateway.
 */
async function tenantRef(): Promise<{ userId: string; orgId?: string }> {
  const { userId, orgId } = await auth()
  if (!userId) throw new AuthError('not signed in')
  return { userId, orgId: orgId ?? undefined }
}

/**
 * CONNECTION_KEY_SECRET encrypts stored gateway keys. Production refuses to
 * store a key without it; development falls back to plaintext.
 */
function keySecret(): string | undefined {
  const secret = process.env.CONNECTION_KEY_SECRET
  if (secret && secret.length < 32) throw new Error('CONNECTION_KEY_SECRET must be at least 32 characters')
  if (!secret && process.env.NODE_ENV === 'production') {
    throw new Error('CONNECTION_KEY_SECRET is not set, so gateway keys cannot be stored or read')
  }
  return secret || undefined
}

const tenantId = (r: { userId: string; orgId?: string }) => (r.orgId ? `org:${r.orgId}` : `user:${r.userId}`)

function decode(stored: StoredTenant, tenant: string): TenantData {
  const connections = (stored.connections ?? []).map(({ apiKeyEnc, apiKey, ...c }): Connection => {
    if (apiKeyEnc) {
      const secret = keySecret()
      if (!secret) throw new Error('a stored gateway key is encrypted but CONNECTION_KEY_SECRET is not set')
      return { ...c, apiKey: open(secret, apiKeyEnc, `${tenant}/${c.id}`) }
    }
    return { ...c, apiKey }
  })
  return { connections, activeConnectionId: stored.activeConnectionId }
}

function encode(data: TenantData, tenant: string): StoredTenant {
  const secret = keySecret()
  const connections = data.connections.map(({ apiKey, ...c }): StoredConnection => {
    if (!apiKey) return c
    return secret ? { ...c, apiKeyEnc: seal(secret, apiKey, `${tenant}/${c.id}`) } : { ...c, apiKey }
  })
  return { connections, activeConnectionId: data.activeConnectionId ?? null }
}

export async function loadTenant(): Promise<TenantData> {
  const ref = await tenantRef()
  const client = await clerkClient()
  const md = ref.orgId
    ? (await client.organizations.getOrganization({ organizationId: ref.orgId })).privateMetadata
    : (await client.users.getUser(ref.userId)).privateMetadata
  const stored = (md?.inferoute as StoredTenant | undefined) ?? {}
  const data = decode(stored, tenantId(ref))
  // Seal keys an older version stored in plaintext. Org members who are not
  // admins cannot write, so for them this waits for an admin's next visit.
  if (process.env.CONNECTION_KEY_SECRET && stored.connections?.some((c) => c.apiKey)) {
    await saveTenant(data).catch((e) => {
      if (!(e instanceof ValidationError)) console.error('could not seal stored gateway keys:', e)
    })
  }
  return data
}

async function saveTenant(data: TenantData): Promise<void> {
  const ref = await tenantRef()
  const { userId, orgId } = ref
  const inferoute = encode(data, tenantId(ref))
  if (Buffer.byteLength(JSON.stringify(inferoute)) > MAX_STORED_BYTES) {
    throw new ValidationError('connections are too large to store; remove one or shorten its fields')
  }
  if (orgId && !(await auth()).has({ role: 'org:admin' })) {
    throw new ValidationError('only organization admins can change connections', 403)
  }
  const client = await clerkClient()
  // Clerk deep-merges objects but replaces arrays, so connections is
  // rewritten whole; encode() sends activeConnectionId as an explicit null.
  if (orgId) {
    await client.organizations.updateOrganizationMetadata(orgId, { privateMetadata: { inferoute } })
  } else {
    await client.users.updateUserMetadata(userId, { privateMetadata: { inferoute } })
  }
}

export async function addConnection(input: {
  name: string
  url: string
  apiKey?: string
}): Promise<Connection> {
  const url = gatewayUrl(textField(input.url, 'url', MAX_URL))
  await assertPublicGateway(url)
  const data = await loadTenant()
  if (data.connections.length >= MAX_CONNECTIONS) {
    throw new ValidationError(`a maximum of ${MAX_CONNECTIONS} connections is allowed`)
  }
  const conn: Connection = {
    id: randomUUID(),
    name: textField(input.name, 'name', MAX_NAME) || 'gateway',
    url,
    apiKey: input.apiKey === undefined ? undefined : textField(input.apiKey, 'apiKey', MAX_API_KEY) || undefined,
  }
  data.connections.push(conn)
  if (!data.activeConnectionId) data.activeConnectionId = conn.id
  await saveTenant(data)
  return conn
}

export async function updateConnection(
  id: string,
  patch: { name?: string; url?: string; apiKey?: string | null },
): Promise<Connection> {
  const data = await loadTenant()
  const conn = data.connections.find((c) => c.id === id)
  if (!conn) throw new ValidationError('unknown connection', 404)
  if (patch.name !== undefined) conn.name = textField(patch.name, 'name', MAX_NAME) || conn.name
  // null clears the key; undefined or blank leaves it; a string sets it
  const newKey = patch.apiKey == null ? undefined : textField(patch.apiKey, 'apiKey', MAX_API_KEY) || undefined
  if (patch.url !== undefined) {
    const url = gatewayUrl(textField(patch.url, 'url', MAX_URL))
    await assertPublicGateway(url)
    // Nobody can read a stored key back, so changing the address must not
    // send it to a server of the editor's choice either.
    if (conn.apiKey && !newKey && patch.apiKey !== null && !sameGateway(conn.url, url)) {
      throw new ValidationError('enter the API key again to change the gateway address')
    }
    conn.url = url
  }
  if (patch.apiKey === null) conn.apiKey = undefined
  else if (newKey) conn.apiKey = newKey
  await saveTenant(data)
  return conn
}

export async function removeConnection(id: string): Promise<void> {
  const data = await loadTenant()
  data.connections = data.connections.filter((c) => c.id !== id)
  if (data.activeConnectionId === id) data.activeConnectionId = data.connections[0]?.id
  await saveTenant(data)
}

export async function setActiveConnection(id: string): Promise<void> {
  const data = await loadTenant()
  if (!data.connections.some((c) => c.id === id)) throw new ValidationError('unknown connection', 404)
  data.activeConnectionId = id
  await saveTenant(data)
}

/** One of the caller's own connections by id, or null. Never another tenant's. */
export async function getConnection(id: string): Promise<Connection | null> {
  const data = await loadTenant()
  return data.connections.find((c) => c.id === id) ?? null
}

/**
 * Resolves which of the caller's connections to read from. An id that is
 * not in this tenant's own list resolves to their active/first connection,
 * never another tenant's. You can only ever address your own.
 */
export async function activeConnection(explicitId?: string | null): Promise<Connection | null> {
  const data = await loadTenant()
  if (explicitId) {
    const owned = data.connections.find((c) => c.id === explicitId)
    if (owned) return owned
  }
  return data.connections.find((c) => c.id === data.activeConnectionId) ?? data.connections[0] ?? null
}

/** Strips the secret before anything reaches the client. */
export function publicConnection(c: Connection) {
  return { id: c.id, name: c.name, url: c.url, hasApiKey: Boolean(c.apiKey) }
}

/** The Authorization header to send to this connection's gateway, if any. */
export function authFor(c: Connection): Record<string, string> {
  return c.apiKey ? { Authorization: `Bearer ${c.apiKey}` } : {}
}
