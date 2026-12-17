import { useEffect, useMemo, useState } from 'react'
import { Copy, Eye, EyeOff, Loader2, RefreshCw } from 'lucide-react'
import { evaluateGoIDEDebug } from '@/lib/code-studio-debug-api'
import type { GoIDEDebugView } from '@/stores/codeStudioDebug'
import {
  exchangeFieldExpressions,
  exchangeMapExpression,
  exchangeVariables,
  formatBody,
  isSensitiveKey,
  javaStringValue,
  mapKeysExpression,
  mapValueExpression,
  splitKeys,
  type ExchangeField,
  type ExchangeMap,
} from '@/lib/code-studio/camelExchange'

interface MapSnapshot {
  entries: { key: string; value: string }[]
  truncated: boolean
  /** Il runtime non ha questa mappa (es. variable prima di Camel 4.4). */
  unavailable?: boolean
}

interface ExchangeSnapshot {
  fields: Partial<Record<ExchangeField, string>>
  maps: Partial<Record<ExchangeMap, MapSnapshot>>
}

const MAPS: { id: ExchangeMap; label: string }[] = [
  { id: 'headers', label: 'Headers' },
  { id: 'properties', label: 'Exchange properties' },
  { id: 'variables', label: 'Variables' },
]

async function evaluateText(debugId: string, frameId: number, expression: string): Promise<string> {
  const result = await evaluateGoIDEDebug(debugId, expression, frameId, 'watch')
  return javaStringValue(result.result)
}

/** Legge l'Exchange una valutazione alla volta: il debug adapter in pausa serve una richiesta per volta. */
async function readExchange(debugId: string, frameId: number, exchange: string): Promise<ExchangeSnapshot> {
  const snapshot: ExchangeSnapshot = { fields: {}, maps: {} }
  for (const [field, expression] of exchangeFieldExpressions(exchange)) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- one request at a time against the paused debug adapter
    snapshot.fields[field] = await evaluateText(debugId, frameId, expression).catch((error: unknown) => `⚠ ${error instanceof Error ? error.message : String(error)}`)
  }
  for (const { id } of MAPS) {
    const map = exchangeMapExpression(exchange, id)
    try {
      // oxlint-disable-next-line eslint/no-await-in-loop -- see above
      const { keys, truncated } = splitKeys(await evaluateText(debugId, frameId, mapKeysExpression(map)))
      const entries: MapSnapshot['entries'] = []
      for (const key of keys) {
        // oxlint-disable-next-line eslint/no-await-in-loop -- see above
        entries.push({ key, value: await evaluateText(debugId, frameId, mapValueExpression(map, key)).catch(() => '⚠ not readable') })
      }
      snapshot.maps[id] = { entries, truncated }
    } catch {
      snapshot.maps[id] = { entries: [], truncated: false, unavailable: true }
    }
  }
  return snapshot
}

/**
 * L'Exchange Camel del frame in pausa, leggibile: body formattato, header, property e variable, eccezione, route.
 * Si attiva quando il frame ha una variabile Exchange (un Processor, un bean, una lambda della route). I valori segreti
 * (Authorization, token, password…) restano oscurati finché non si chiede di vederli.
 */
export function CodeStudioCamelExchange({ view }: { view: GoIDEDebugView }) {
  const paused = view.info.state === 'stopped'
  const locals = useMemo(() => view.scopes.flatMap((scope) => view.children[scope.variablesReference] ?? []), [view.scopes, view.children])
  const candidates = useMemo(() => exchangeVariables(locals), [locals])
  const [chosen, setChosen] = useState('')
  const exchange = candidates.includes(chosen) ? chosen : (candidates[0] ?? '')
  const [snapshot, setSnapshot] = useState<ExchangeSnapshot | null>(null)
  const [loading, setLoading] = useState(false)
  const [reload, setReload] = useState(0)
  const [revealed, setRevealed] = useState<Set<string>>(new Set())
  const debugId = view.info.id
  const frameId = view.frameId

  useEffect(() => {
    if (!paused || !exchange || frameId === null) return
    let current = true
    setLoading(true)
    readExchange(debugId, frameId, exchange)
      .then((result) => { if (current) setSnapshot(result) })
      .finally(() => { if (current) setLoading(false) })
    return () => { current = false }
  }, [paused, debugId, frameId, exchange, reload, view.pauseRevision])

  if (!paused) return <p className="p-3 text-xs text-text-4">Pause the program inside a Processor, a bean or a route lambda to read the Camel Exchange.</p>
  if (!exchange) {
    return (
      <p className="p-3 text-xs text-text-4">
        No Camel Exchange in this frame. Stop in Java code that receives it (<code>process(Exchange exchange)</code>, a bean method, a route lambda) or
        select that frame in the call stack. A breakpoint on a DSL line such as <code>.to(…)</code> only fires once, when the route is built.
      </p>
    )
  }
  const body = snapshot?.fields.body !== undefined ? formatBody(snapshot.fields.body) : null
  const toggle = (key: string) => setRevealed((previous) => {
    const next = new Set(previous)
    if (next.has(key)) next.delete(key)
    else next.add(key)
    return next
  })

  return (
    <section aria-label="Camel Exchange" className="flex min-h-0 flex-1 flex-col text-xs">
      <header className="flex shrink-0 items-center gap-2 border-b border-border-1 px-3 py-1.5">
        {candidates.length > 1 ? (
          <select aria-label="Exchange variable" value={exchange} onChange={(event) => setChosen(event.target.value)} className="gs-input h-6 py-0 text-xs">
            {candidates.map((name) => <option key={name} value={name}>{name}</option>)}
          </select>
        ) : <span className="font-mono text-text-2">{exchange}</span>}
        <Fact label="route" value={snapshot?.fields.routeId} />
        <Fact label="pattern" value={snapshot?.fields.pattern} />
        <Fact label="id" value={snapshot?.fields.exchangeId} mono />
        {loading && <Loader2 size={12} className="animate-spin text-text-3" />}
        <button type="button" onClick={() => setReload((value) => value + 1)} className="code-studio-icon-button ml-auto h-6 w-6" aria-label="Read the Exchange again" title="Read the Exchange again (after Evaluate changed it)"><RefreshCw size={12} /></button>
      </header>
      <div className="min-h-0 flex-1 overflow-auto">
        {snapshot?.fields.exception && (
          <p className="border-b border-border-1 bg-danger/10 px-3 py-1.5 font-mono text-danger">{snapshot.fields.exception}</p>
        )}
        <div className="border-b border-border-1 px-3 py-2">
          <div className="mb-1 flex items-center gap-2 text-[11px] text-text-3">
            <span className="font-medium uppercase tracking-wide">Body</span>
            <span className="font-mono text-text-4">{snapshot?.fields.bodyType}</span>
            {body && <span className="gs-badge">{body.format}</span>}
            {body && <button type="button" onClick={() => void navigator.clipboard.writeText(body.text)} className="code-studio-icon-button ml-auto h-5 w-5" aria-label="Copy body" title="Copy body"><Copy size={11} /></button>}
          </div>
          <pre className="max-h-64 overflow-auto whitespace-pre-wrap break-all rounded bg-surface-2 p-2 font-mono text-[11.5px] text-text-1">{body?.text ?? '…'}</pre>
          {snapshot?.fields.bodyType?.includes('Stream') && <p className="mt-1 text-[11px] text-text-4">Stream body: shown with toString() so it is not consumed. Enable stream caching to read the content.</p>}
        </div>
        {MAPS.map(({ id, label }) => {
          const map = snapshot?.maps[id]
          if (map?.unavailable && id === 'variables') return null
          return (
            <div key={id} className="border-b border-border-1 px-3 py-2">
              <p className="mb-1 text-[11px] font-medium uppercase tracking-wide text-text-3">{label} {map && !map.unavailable && <span className="text-text-4">({map.entries.length}{map.truncated ? '+' : ''})</span>}</p>
              {map?.unavailable && <p className="text-text-4">Not readable in this frame.</p>}
              {map && !map.unavailable && map.entries.length === 0 && <p className="text-text-4">None.</p>}
              <dl className="grid grid-cols-[minmax(8rem,auto)_1fr] gap-x-3 gap-y-0.5">
                {map?.entries.map(({ key, value }) => {
                  const secret = isSensitiveKey(key) && !revealed.has(`${id}:${key}`)
                  return (
                    <div key={key} className="contents">
                      <dt className="truncate font-mono text-text-3" title={key}>{key}</dt>
                      <dd className="flex min-w-0 items-start gap-1 font-mono text-text-1">
                        <span className="min-w-0 flex-1 break-all">{secret ? '••••••••' : value}</span>
                        {isSensitiveKey(key) && (
                          <button type="button" onClick={() => toggle(`${id}:${key}`)} className="code-studio-icon-button h-5 w-5 shrink-0" aria-label={secret ? `Show ${key}` : `Hide ${key}`}>
                            {secret ? <Eye size={11} /> : <EyeOff size={11} />}
                          </button>
                        )}
                      </dd>
                    </div>
                  )
                })}
              </dl>
              {map?.truncated && <p className="mt-1 text-text-4">Only the first entries are shown.</p>}
            </div>
          )
        })}
      </div>
    </section>
  )
}

function Fact({ label, value, mono }: { label: string; value?: string; mono?: boolean }) {
  if (!value || value === 'null') return null
  return (
    <span className="flex min-w-0 items-center gap-1 text-text-4">
      {label}<span className={`truncate text-text-2 ${mono ? 'max-w-40 font-mono' : ''}`} title={value}>{value}</span>
    </span>
  )
}
