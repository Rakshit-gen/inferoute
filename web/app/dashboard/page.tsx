'use client'

import { useQuery } from '@tanstack/react-query'
import { fetchBackends, fetchConfig } from '@/lib/api'
import { useMetrics } from '@/lib/use-metrics'
import { useConnections } from '@/lib/use-connections'
import { DispatchStrip } from '@/components/dispatch-strip'
import { BackendBoard } from '@/components/backend-board'
import { Traffic } from '@/components/traffic'
import { RoutingTable } from '@/components/routing-table'
import { CachePanel } from '@/components/cache-panel'
import { GatewayGate } from '@/components/empty-gateway'

export default function Dashboard() {
  const { active } = useConnections()
  const gatewayReady = Boolean(active)
  const { view, rateHistory, latencyHistory } = useMetrics(4000, gatewayReady)
  const { data: backends } = useQuery({ queryKey: ['backends'], queryFn: fetchBackends, refetchInterval: 5000, enabled: gatewayReady })
  const { data: config } = useQuery({ queryKey: ['config'], queryFn: fetchConfig, refetchInterval: 15000, enabled: gatewayReady })

  return (
    <GatewayGate
      title="Dispatch"
      blurb="Every request that hits inferoute takes this path. Live from the gateway."
      empty={{ title: 'Connect a gateway to see live traffic', body: 'Backends, request rate, latency and cache hits show up here as soon as a gateway is connected.' }}
    >
      <DispatchStrip
        rateLimit={config?.rate_limit.enabled ?? false}
        cache={config?.cache.enabled ?? false}
        backends={(backends ?? []).map((b) => b.name)}
      />

      <Traffic view={view} rateHistory={rateHistory} latencyHistory={latencyHistory} />

      <div className="grid gap-6 lg:grid-cols-2">
        <BackendBoard metrics={view} />
        <div className="space-y-6">
          <RoutingTable />
          <CachePanel metrics={view} />
        </div>
      </div>
    </GatewayGate>
  )
}
