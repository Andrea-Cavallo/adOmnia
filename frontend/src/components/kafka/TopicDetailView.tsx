import { formatBytes } from '@/components/database/mongo/ui'
import { ListTree, RefreshCcw, Settings } from 'lucide-react'
import { cn } from '@/lib/utils'

import { type TopicDetail } from './kafkaPanelTypes'
export function BrokerTable({ brokers }: { brokers: Array<{ id?: number; addr?: string; controller?: boolean }> }) {
  return (
    <div className="overflow-x-auto rounded-xl border border-border-1 bg-surface-1">
      <div className="flex items-center justify-between border-b border-border-1 px-3 py-3 text-xs text-text-1"><h3 className="font-semibold">Brokers</h3><span className="font-mono text-text-3">{brokers.length}</span></div>
      {brokers.length === 0 ? (
        <p className="px-3 py-4 text-xs text-text-4">Check the connection or refresh the cluster to load brokers.</p>
      ) : brokers.map((broker) => (
        <div key={`${broker.id}-${broker.addr}`} className="grid min-w-[360px] grid-cols-[64px_minmax(0,1fr)_90px] gap-3 border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
          <span className="font-mono text-text-3">#{broker.id ?? '-'}</span>
          <span className="break-all font-mono text-text-1">{broker.addr}</span>
          <span className={cn('text-[11px]', broker.controller ? 'text-success' : 'text-text-4')}>{broker.controller ? 'controller' : 'broker'}</span>
        </div>
      ))}
    </div>
  )
}

export // Same read-out as the Mongo collection header: bold value, muted label.
function TopicStat({ label, value }: { label: string; value: string | undefined }) {
  if (value == null) return null
  return <span className="whitespace-nowrap"><b className="font-semibold tabular-nums text-text-2">{value}</b> {label}</span>
}

export function TopicDetailView({ detail, onRefresh }: { detail: TopicDetail | null; onRefresh: () => void }) {
  if (!detail) {
    return (
      <div className="rounded border border-dashed border-border-2 bg-surface-1/60 p-8 text-center">
        <ListTree size={24} className="mx-auto mb-2 text-text-4" />
        <p className="text-xs font-semibold text-text-2">Select a topic to inspect partitions and configs.</p>
      </div>
    )
  }
  const messages = (detail.partitions ?? []).reduce((total, partition) => total + partition.messages, 0)
  return (
    <div className="space-y-4">
      <div className="border-b border-border-1 py-4">
        <div className="mb-3 flex items-center justify-between">
          <div>
            <h3 className="font-mono text-sm font-semibold text-text-1">{detail.topic}</h3>
            <div className="mt-1 flex flex-wrap items-center gap-3 text-[11px] text-text-3">
              <span>{detail.isInternal ? 'Internal topic' : 'User topic'}</span>
              <TopicStat label="messages" value={messages.toLocaleString()} />
              <TopicStat label="storage" value={detail.sizeBytes != null ? formatBytes(detail.sizeBytes) : undefined} />
              <TopicStat label="avg msg" value={detail.sizeBytes != null && messages > 0 ? formatBytes(detail.sizeBytes / messages) : undefined} />
              <TopicStat label={detail.partitions?.length === 1 ? 'partition' : 'partitions'} value={String(detail.partitions?.length ?? 0)} />
            </div>
          </div>
          <button aria-label="Refresh topic" onClick={onRefresh} className="grid h-8 w-8 place-items-center rounded bg-surface-2 text-text-3 hover:text-accent"><RefreshCcw size={14} /></button>
        </div>
        <div className="max-h-64 overflow-auto rounded border border-border-1 bg-surface-0">
          <div className="ks-partitions"><span>Partition</span><span>Leader</span><span>Replicas</span><span>In sync</span><span>Offsets</span><span>Storage</span></div>
          {(detail.partitions ?? []).map((partition) => (
            <div key={partition.id} className="ks-partitions" data-state={partition.leader < 0 ? "offline" : partition.isr.length < partition.replicas.length ? "lag" : "ok"}>
              <span className="font-mono text-accent">p{partition.id}</span>
              <span className="font-mono text-text-3">{partition.leader < 0 ? 'Offline' : partition.leader}</span>
              <span className="truncate text-text-3">{partition.replicas.join(', ')}</span>
              <span className="truncate text-text-3">{partition.isr.join(', ')}</span>
              <span className="font-mono text-text-2">{partition.oldestOffset} - {partition.latestOffset}</span>
              <span className="text-right font-mono tabular-nums text-text-3">{partition.sizeBytes != null ? formatBytes(partition.sizeBytes) : '—'}</span>
            </div>
          ))}
        </div>
      </div>
      <div className="border-b border-border-1 py-4">
        <div className="mb-2 flex items-center gap-2"><Settings size={14} className="text-accent" /><h3 className="text-xs font-semibold text-text-1">Topic configs</h3></div>
        <div className="max-h-72 overflow-auto rounded border border-border-1 bg-surface-0">
          {(detail.configs ?? []).slice(0, 80).map((config) => (
            <div key={config.name} className="grid grid-cols-[220px_1fr_90px] gap-3 border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
              <span className="font-mono text-text-2">{config.name}</span>
              <span className="truncate font-mono text-text-3">{config.sensitive ? '(sensitive)' : config.value}</span>
              <span className={cn('text-[10px]', config.readOnly ? 'text-text-4' : 'text-accent')}>{config.readOnly ? 'read-only' : config.source}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
