import type { Dispatch, SetStateAction } from 'react'
import { Radio } from 'lucide-react'
import { cn } from '@/lib/utils'
import { ConnectionProfiles } from './ConnectionProfiles'

import { Field } from './kafkaPanelUi'
import { inputClass, mechanisms, type BrokerConfig } from './kafkaPanelTypes'
export function ConnectionCard({ cfg, setCfg, compact = false }: { cfg: BrokerConfig; setCfg: Dispatch<SetStateAction<BrokerConfig>>; compact?: boolean }) {
  return (
    <div className="border-b border-border-1 py-4">
      <div className="mb-3 flex items-center gap-2">
        <Radio size={14} className="text-accent" />
        <h3 className="text-xs font-semibold text-text-1">Kafka connection</h3>
      </div>
      <ConnectionProfiles protocol="kafka" config={cfg} onLoad={(saved) => setCfg((current) => ({ ...current, ...saved }))} />
      <div className={cn('grid gap-3', compact ? 'grid-cols-3' : 'grid-cols-4')}>
        <Field label="Brokers"><input value={cfg.brokers} onChange={(event) => setCfg({ ...cfg, brokers: event.target.value })} className={inputClass} /></Field>
        {!compact && <Field label="Topic"><input value={cfg.topic} onChange={(event) => setCfg({ ...cfg, topic: event.target.value })} className={inputClass} /></Field>}
        <Field label="Consumer group (only consume mode)"><input value={cfg.groupId} onChange={(event) => setCfg({ ...cfg, groupId: event.target.value })} className={inputClass} placeholder="optional" /></Field>
        <Field label="Client ID"><input value={cfg.clientId} onChange={(event) => setCfg({ ...cfg, clientId: event.target.value })} className={inputClass} /></Field>
      </div>
      <div className="mt-3 flex gap-3">
        <label className="flex h-8 items-center gap-2 rounded border border-border-2 bg-surface-2 px-2 text-xs text-text-2">
          <input type="checkbox" checked={cfg.tls} onChange={(event) => setCfg({ ...cfg, tls: event.target.checked })} className="accent-accent" />
          TLS
        </label>
        <label className="flex h-8 items-center gap-2 rounded border border-border-2 bg-surface-2 px-2 text-xs text-text-2">
          <input type="checkbox" checked={cfg.saslEnabled} onChange={(event) => setCfg({ ...cfg, saslEnabled: event.target.checked })} className="accent-accent" />
          SASL
        </label>
      </div>
      {cfg.tls && (
        <div className="mt-3 grid grid-cols-3 gap-3">
          <Field label="CA file (PEM)"><input value={cfg.caFile ?? ''} onChange={(event) => setCfg({ ...cfg, caFile: event.target.value })} placeholder="system roots" className={inputClass} spellCheck={false} /></Field>
          <Field label="Client certificate (PEM, mTLS)"><input value={cfg.certFile ?? ''} onChange={(event) => setCfg({ ...cfg, certFile: event.target.value })} placeholder="optional" className={inputClass} spellCheck={false} /></Field>
          <Field label="Client key (PEM, mTLS)"><input value={cfg.keyFile ?? ''} onChange={(event) => setCfg({ ...cfg, keyFile: event.target.value })} placeholder="optional" className={inputClass} spellCheck={false} /></Field>
          <label className="col-span-3 flex items-center gap-2 text-[11px] text-text-3">
            <input type="checkbox" checked={cfg.insecureSkipVerify ?? false} onChange={(event) => setCfg({ ...cfg, insecureSkipVerify: event.target.checked })} className="accent-accent" />
            Skip certificate verification (local test clusters only)
          </label>
        </div>
      )}
      {cfg.saslEnabled && (
        <>
          <div className="mt-3 grid grid-cols-3 gap-3">
            <select value={cfg.saslMechanism} onChange={(event) => setCfg({ ...cfg, saslMechanism: event.target.value })} className={inputClass}>{mechanisms.map((item) => <option key={item}>{item}</option>)}</select>
            <input value={cfg.saslUsername} onChange={(event) => setCfg({ ...cfg, saslUsername: event.target.value })} placeholder="username" className={inputClass} />
            <input type="password" value={cfg.saslPassword} onChange={(event) => setCfg({ ...cfg, saslPassword: event.target.value })} placeholder="password" className={inputClass} />
          </div>
        </>
      )}
    </div>
  )
}
