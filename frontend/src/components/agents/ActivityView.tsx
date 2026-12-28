import { useState } from 'react'
import { ExternalLink, Pause, Pin, PinOff, Play } from 'lucide-react'
import { Button } from '@/components/ui/button'
import type { Activity, SpaceAgent } from '@/lib/agent-space-api'
import { describeActivity, isDisconnected, moduleOf, operationsOf, type ActivityModule } from '@/lib/agentActivity'
import { cn } from '@/lib/utils'
import { useAgentSpaceStore } from '@/stores/agentSpace'
import type { Say } from './agentUi'

const MODULES: [ActivityModule | 'all', string, string][] = [
  ['all', 'Tutto', 'All'], ['code', 'Code Studio', 'Code Studio'], ['api', 'API Core', 'API Core'], ['broker', 'Broker Studio', 'Broker Studio'], ['database', 'Database Studio', 'Database Studio'],
]
const PHASES: Record<string, [string, string]> = { started: ['in corso', 'running'], finished: ['fatto', 'done'], failed: ['errore', 'failed'] }
const time = (value: unknown) => new Date(String(value)).toLocaleTimeString()

/** What an agent does through adOmnia, kept up to date in place. Watching never runs an operation or stops the agent. */
export function ActivityView({ say, agent }: { say: Say; agent: SpaceAgent }) {
  const live = useAgentSpaceStore((state) => state.activities)
  const [frozen, setFrozen] = useState<Activity[] | null>(null)
  const [module, setModule] = useState<ActivityModule | 'all'>('all')
  const [pinned, setPinned] = useState('')
  const all = (frozen ?? live).filter((item) => item.agentId === agent.id)
  const operations = operationsOf(all).filter((item) => module === 'all' || moduleOf(item.tool) === module)
  const shown = operations.find((item) => item.id === pinned) ?? operations[operations.length - 1]
  const detail = shown && describeActivity(shown)
  const last = all[all.length - 1]
  return (
    <section aria-label={say(`Attività di ${agent.name}`, `Activity of ${agent.name}`)} className="flex h-full min-h-0 flex-col text-xs">
      <div className="flex flex-wrap items-center gap-1 border-b border-border-1 px-2 py-1">
        {MODULES.map(([id, it, en]) => <button key={id} type="button" aria-pressed={module === id} className={cn('rounded px-2 py-0.5 text-[11px]', module === id ? 'bg-surface-3 text-text-1' : 'text-text-3 hover:text-text-1')} onClick={() => { setModule(id); setPinned('') }}>{say(it, en)}</button>)}
        <span className="flex-1" />
        <Button variant="ghost" size="sm" onClick={() => setFrozen(frozen ? null : live)}>{frozen ? <Play size={11} /> : <Pause size={11} />}{frozen ? say('Riprendi monitoraggio', 'Resume watching') : say('Interrompi monitoraggio', 'Stop watching')}</Button>
      </div>
      {!frozen && isDisconnected(all) && <p role="status" className="border-b border-border-1 px-2 py-1 text-warning">{say('MCP disconnesso.', 'MCP disconnected.')} {last && `${say('Ultimo aggiornamento', 'Last update')}: ${time(last.receivedAt)}`}</p>}
      {!shown || !detail ? <p className="p-3 text-text-3">{say('Nessuna operazione con gli strumenti adOmnia, per ora. I comandi e i file usati direttamente dalla CLI si vedono nel terminale.', 'No operation with the adOmnia tools yet. Commands and files the CLI uses directly show in the terminal.')}</p> : (
        <div className="flex min-h-0 flex-1 flex-col gap-2 overflow-auto p-2">
          <div className="flex items-center gap-2">
            <span className={cn('h-2 w-2 shrink-0 rounded-full', shown.phase === 'failed' ? 'bg-error' : shown.phase === 'started' ? 'bg-accent' : 'bg-success')} aria-hidden="true" />
            <strong className="min-w-0 flex-1 truncate text-text-1" title={detail.title}>{detail.title}</strong>
            <Button variant="ghost" size="sm" aria-pressed={pinned !== ''} onClick={() => setPinned(pinned ? '' : shown.id)}>{pinned ? <PinOff size={11} /> : <Pin size={11} />}{pinned ? say('Segui l’ultima', 'Follow the latest') : say('Fissa', 'Pin')}</Button>
            {detail.open && <Button variant="outline" size="sm" title={say('Mostra la risorsa senza rieseguire l’operazione', 'Shows the resource without running the operation again')} onClick={detail.open}><ExternalLink size={11} />{say('Apri nel modulo', 'Open in module')}</Button>}
          </div>
          <p className="text-[11px] text-text-4">{shown.agentName} · {shown.tool} · {say(...(PHASES[shown.phase] ?? [shown.phase, shown.phase]))}{shown.durationMs > 0 && ` · ${shown.durationMs} ms`} · {time(shown.startedAt)}</p>
          {detail.facts.length > 0 && <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-0.5 text-[11px]">{detail.facts.map((fact) => <div key={fact.label[1]} className="contents"><dt className="text-text-4">{say(...fact.label)}</dt><dd className="min-w-0 break-all font-mono text-text-2">{fact.value}</dd></div>)}</dl>}
          {detail.text && <pre className="max-h-80 shrink-0 select-text overflow-auto whitespace-pre-wrap rounded bg-surface-1 p-2 font-mono text-[11px] text-text-2">{detail.text}</pre>}
          {detail.table && (
            <div className="max-h-80 shrink-0 overflow-auto rounded border border-border-1">
              <table className="w-full text-left font-mono text-[11px]"><thead className="sticky top-0 bg-surface-2 text-text-3"><tr>{detail.table.columns.map((column) => <th key={column} className="px-2 py-1 font-medium">{column}</th>)}</tr></thead>
                <tbody>{detail.table.rows.map((row, index) => <tr key={index} className="border-t border-border-1">{row.map((cell, at) => <td key={at} className="max-w-64 truncate px-2 py-0.5 text-text-2" title={cell}>{cell}</td>)}</tr>)}</tbody></table>
              {detail.table.total > detail.table.rows.length && <p className="px-2 py-1 text-text-4">{say(`Prime ${detail.table.rows.length} righe di ${detail.table.total}`, `First ${detail.table.rows.length} rows of ${detail.table.total}`)}</p>}
            </div>
          )}
          <ol className="flex flex-col border-t border-border-1 pt-1">
            {operations.slice(-30).reverse().map((item) => (
              <li key={item.id}><button type="button" aria-current={item.id === shown.id} className={cn('flex w-full items-center gap-2 rounded px-1 py-0.5 text-left text-[11px] hover:bg-surface-2', item.id === shown.id ? 'text-text-1' : 'text-text-3')} onClick={() => setPinned(item.id)}>
                <span className="text-text-4">{time(item.startedAt)}</span><span className="min-w-0 flex-1 truncate">{describeActivity(item).title}</span><span className={item.phase === 'failed' ? 'text-error' : 'text-text-4'}>{say(...(PHASES[item.phase] ?? [item.phase, item.phase]))}</span>
              </button></li>
            ))}
          </ol>
        </div>
      )}
    </section>
  )
}
