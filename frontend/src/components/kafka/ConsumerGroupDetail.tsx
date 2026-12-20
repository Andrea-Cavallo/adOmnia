import { Activity, AlertTriangle, Database, Users } from 'lucide-react'
import { cn } from '@/lib/utils'

import { Field, Metric } from './kafkaPanelUi'
import { inputClass, type ConsumerGroupInfo } from './kafkaPanelTypes'
export function ConsumerGroupDetail({
  group,
  topic,
  resetMode,
  setResetMode,
  resetOffset,
  setResetOffset,
  onReset,
}: {
  group?: ConsumerGroupInfo
  topic: string
  resetMode: string
  setResetMode: (mode: string) => void
  resetOffset: number
  setResetOffset: (offset: number) => void
  onReset: (partition: number) => void
}) {
  if (!group) {
    return (
      <div className="rounded border border-dashed border-border-2 bg-surface-1/60 p-8 text-center">
        <Users size={24} className="mx-auto mb-2 text-text-4" />
        <p className="text-xs font-semibold text-text-2">Load consumer groups to inspect lag and members.</p>
      </div>
    )
  }
  return (
    <div className="space-y-4">
      <div className="kld-cluster-metrics">
        <Metric icon={Users} label="Group" value={group.groupId} />
        <Metric icon={Activity} label="State" value={group.state || '-'} />
        <Metric icon={Database} label="Members" value={String(group.memberCount)} />
        <Metric icon={AlertTriangle} label="Lag" value={String(group.totalLag)} tone={group.totalLag > 0 ? 'warn' : 'good'} />
      </div>
      <div className="border-b border-border-1 py-4">
        <div className="mb-3 grid grid-cols-[140px_160px_1fr] gap-3">
          <Field label="Reset mode">
            <select value={resetMode} onChange={(event) => setResetMode(event.target.value)} className={inputClass}>
              <option value="latest">Latest</option>
              <option value="earliest">Earliest</option>
              <option value="custom">Custom offset</option>
            </select>
          </Field>
          <Field label="Custom offset"><input type="number" value={resetOffset} onChange={(event) => setResetOffset(Number(event.target.value))} className={inputClass} disabled={resetMode !== 'custom'} /></Field>
          <p className="self-end pb-2 text-[11px] text-text-4">Offset reset applies per partition for topic <span className="font-mono text-text-2">{topic}</span>.</p>
        </div>
        <div className="max-h-64 overflow-auto rounded border border-border-1 bg-surface-0">
          {group.partitions.length === 0 ? (
            <p className="px-3 py-4 text-xs text-text-4">No committed offsets found for this topic/group.</p>
          ) : group.partitions.map((partition) => (
            <div key={`${partition.topic}-${partition.partition}`} className="grid grid-cols-[1fr_70px_90px_90px_70px_80px] gap-3 border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
              <span className="truncate font-mono text-text-2">{partition.topic}</span>
              <span className="font-mono text-accent">p{partition.partition}</span>
              <span className="font-mono text-text-3">{partition.offset}</span>
              <span className="font-mono text-text-3">{partition.latestOffset}</span>
              <span className={cn(partition.lag > 0 ? 'text-warning' : 'text-success')}>{partition.lag}</span>
              <button onClick={() => onReset(partition.partition)} className="text-accent hover:text-accent/80">Reset</button>
            </div>
          ))}
        </div>
      </div>
      <div className="border-b border-border-1 py-4">
        <h3 className="mb-2 text-xs font-semibold text-text-1">Members</h3>
        <div className="max-h-48 overflow-auto rounded border border-border-1 bg-surface-0">
          {group.members.length === 0 ? <p className="px-3 py-4 text-xs text-text-4">No active members.</p> : group.members.map((member) => (
            <div key={member.memberId} className="border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
              <p className="truncate font-mono text-text-2">{member.memberId}</p>
              <p className="mt-1 text-[10px] text-text-4">{member.clientId} / {member.clientHost}</p>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}
