# inferoute web

A Next.js dashboard for one or more running [inferoute](../) gateways.
Users sign in with Clerk, register their gateways under **Connections**, and
the app's server routes call those gateways on their behalf. The browser
never talks to a gateway directly, so gateways need no `cors_origins` entry
for it.

Pages:

- **/**: what inferoute does, the dispatch path, quickstart.
- **/dashboard**: backend health, throughput, latency, errors, cache hits,
  status codes and the model routing table for the active connection. Reads
  the gateway's `/v1/backends`, `/v1/config` and `/metrics`.
- **/playground**: send one completion through the gateway and see which
  backend served it (`X-Inferoute-Backend`) and whether it came from the
  cache (`X-Inferoute-Cache`).
- **/connections**: add, edit, test and switch between gateways.
- **/settings**: account settings.
- **/docs**: the gateway's HTTP surface and config reference.

## How connections are kept

A connection is a gateway URL plus an optional API key. They are stored in
the Clerk `privateMetadata` of the signed-in user, or of the active
organization (where only admins can change them). Server routes only ever
resolve a connection from the caller's own list.

API keys are encrypted with AES-256-GCM under `CONNECTION_KEY_SECRET`, bound
to the tenant and connection, and never sent back to the browser. Keys an
older version stored in plaintext are encrypted the next time the account
loads. Production refuses to store or read keys without the secret.

## Calling gateways safely

In production the app will not call a gateway on a private, loopback or
link-local address (cloud metadata included). The check runs when a
connection is saved and again on the socket for every request, so a host
whose DNS changes between the two cannot get through. Redirects are returned,
never followed. Set `ALLOW_PRIVATE_GATEWAYS=true` only if your gateways really
are on a private network: it lets any signed-in user reach that network
through this server. Responses are capped at 8 MiB and chat requests at 1 MiB.

## Run

```sh
npm install
cp .env.example .env.local   # Clerk keys, CONNECTION_KEY_SECRET
npm run dev                  # http://localhost:3002
```

In development private addresses are allowed, so a gateway on
`http://localhost:8081` works.

## Environment

| Variable | Needed | What it does |
|---|---|---|
| `NEXT_PUBLIC_CLERK_PUBLISHABLE_KEY`, `CLERK_SECRET_KEY` | yes | Clerk app keys. |
| `CONNECTION_KEY_SECRET` | production | At least 32 characters, e.g. `openssl rand -base64 32`. Changing it makes stored keys unreadable, so users would have to enter them again. |
| `ALLOW_PRIVATE_GATEWAYS` | no | `true` allows private gateway addresses in production. |
| `NEXT_PUBLIC_DEFAULT_GATEWAY_URL` | no | Pre-fills the add-connection form. |

## Checks and deploy

```sh
npm run type-check
npm run check   # metrics parsing, simulator, request guards, key sealing
npm run build
```

It needs the Node runtime for its server routes, so it is not a static
export. On Vercel set the project root to `web/` and add the variables above.
