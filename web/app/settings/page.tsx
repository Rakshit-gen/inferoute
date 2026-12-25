'use client'

import Link from 'next/link'
import { UserProfile } from '@clerk/nextjs'
import { Arrow } from '@/components/arrow'
import { Owl } from '@/components/owl'
import { Skeleton } from '@/components/empty-gateway'
import { useConnections } from '@/lib/use-connections'

export default function SettingsPage() {
  const { connections, activeConnectionId, isLoading, remove } = useConnections()
  const n = connections.length

  return (
    <div className="space-y-10">
      <div>
        <h1 className="font-display text-[40px] font-medium leading-[1.05] tracking-[-0.035em]">Settings</h1>
        <p className="text-sm text-ink-dim">Your gateways and your account.</p>
      </div>

      <Section title="Gateways" note="The dashboard and playground read from the active one.">
        <div className="panel overflow-hidden">
          {isLoading ? (
            <Skeleton layout="list" />
          ) : n === 0 ? (
            <div className="flex flex-col items-start gap-4 p-6 sm:flex-row sm:items-center">
              <Owl className="h-11 w-11 shrink-0" />
              <div className="flex-1">
                <div className="font-medium text-ink">No gateways yet</div>
                <p className="text-sm text-ink-dim">Add the address of a running inferoute and its traffic shows up on the dashboard.</p>
              </div>
              <Link href="/connections" className="key key-ink key-sm pr-2.5">
                Add a connection
                <Arrow size={13} />
              </Link>
            </div>
          ) : (
            <>
              <ul className="divide-y divide-line">
                {connections.map((c) => {
                  const on = c.id === activeConnectionId
                  return (
                    <li key={c.id} className="flex items-center gap-3 px-4 py-3">
                      <span className={`h-2 w-2 shrink-0 rounded-full ${on ? 'bg-ok' : 'bg-line'}`} />
                      <span className="truncate text-sm font-medium text-ink">{c.name || 'unnamed'}</span>
                      <span className="hidden truncate font-mono text-[12.5px] text-ink-dim sm:block">{c.url}</span>
                      {on && <span className="ml-auto shrink-0 rounded-full border border-line px-2 py-0.5 text-[12px] text-ink">active</span>}
                    </li>
                  )
                })}
              </ul>
              <div className="flex items-center justify-between border-t border-line bg-panel-2/50 px-4 py-2.5 text-[13px] text-ink-dim">
                {n} of up to 20 stored
                <Link href="/connections" className="text-route hover:underline">
                  Manage
                </Link>
              </div>
            </>
          )}
        </div>
      </Section>

      <Section title="Account" note="Name, email, sign-in methods and sessions.">
        <div className="overflow-hidden rounded-[.6rem] border border-line">
          <UserProfile routing="hash" />
        </div>
      </Section>

      {n > 0 && (
        <Section title="Danger zone">
          <div className="panel flex flex-wrap items-center justify-between gap-3 border-alert/30 p-4">
            <div>
              <div className="text-sm font-medium text-ink">Remove all gateway connections</div>
              <p className="text-[13px] text-ink-dim">
                Forgets {n} connection{n === 1 ? '' : 's'} from your account. The gateways themselves keep running.
              </p>
            </div>
            <button
              disabled={remove.isPending}
              onClick={() => {
                if (confirm('Remove all gateway connections from your account?')) connections.forEach((c) => remove.mutate(c.id))
              }}
              className="key key-xs key-danger"
            >
              Remove all
            </button>
          </div>
          <p className="mt-2 text-[13px] text-ink-dim">To delete your account entirely, use the account panel above.</p>
        </Section>
      )}
    </div>
  )
}

function Section({ title, note, children }: { title: string; note?: string; children: React.ReactNode }) {
  return (
    <section>
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-x-4">
        <h2 className="font-display text-[17px] font-medium tracking-[-0.01em] text-ink">{title}</h2>
        {note && <p className="text-[13px] text-ink-dim">{note}</p>}
      </div>
      {children}
    </section>
  )
}
