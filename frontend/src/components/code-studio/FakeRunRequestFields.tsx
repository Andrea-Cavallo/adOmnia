import { useId, useState } from 'react'
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import type { DevEntity } from '@/lib/devcontext-api'
import { ROUTE_METHODS } from '@/lib/entities/routeRequest'
import { setHttp, type FakeRunState } from '@/stores/codeStudioFakeRun'
import { chooseRoute, chosenRoute, routeLabel } from './fakeRunRoutes'

const FUNCTION = 'function'

/** Un handler si simula come richiesta a una delle sue route, oppure come funzione con i suoi parametri. */
export function FakeRunMode({ run: { sessionId, http }, routes, disabled }: { run: FakeRunState; routes: DevEntity[]; disabled: boolean }) {
  const id = useId()
  if (routes.length === 0 && !http) return null
  const route = http && chosenRoute(routes, http)
  const choose = (value: string) => {
    if (value === FUNCTION) setHttp(sessionId, null)
    else chooseRoute(sessionId, routes.find((item) => item.id === value) ?? null)
  }
  return <div className="fake-run-mode">
    <label htmlFor={id} className="cs-section-label">Simulate as</label>
    <select id={id} className="fake-run-field" value={http ? route?.id ?? '' : FUNCTION} disabled={disabled} onChange={(event) => choose(event.target.value)}>
      {http && !route && <option value="" disabled>{routes.length === 0 ? 'HTTP request' : 'Choose a route…'}</option>}
      {routes.map((item) => <option key={item.id} value={item.id}>HTTP request: {routeLabel(item)}</option>)}
      <option value={FUNCTION}>Function call, with its parameters</option>
    </select>
  </div>
}

const headersText = (headers: Record<string, string>): string => Object.entries(headers).map(([name, value]) => `${name}: ${value.replace(/[\r\n]+/g, ' ')}`).join('\n')

/** Le righe "Nome: valore"; wrong è la prima che non si legge. */
export function readHeaders(text: string): { headers: Record<string, string>; wrong: number | null } {
  const headers: Record<string, string> = {}
  let wrong: number | null = null
  text.split('\n').forEach((line, index) => {
    if (!line.trim()) return
    const [, name, value] = /^\s*([^\s:]+)\s*:\s*(.*?)\s*$/.exec(line) ?? []
    if (name) headers[name] = value
    else wrong ??= index + 1
  })
  return { headers, wrong }
}

/** Le righe di un campo: quelle del testo, entro un limite. */
export const rowsOf = (text: string, min = 1): number => Math.min(8, Math.max(min, text.split('\n').length))

/** Metodo, percorso, header e body della richiesta simulata. */
export function FakeRunRequestFields({ sessionId, http, disabled }: { sessionId: string; http: HttpInput; disabled: boolean }) {
  const id = useId()
  const [typed, setTyped] = useState('')
  // Mentre si scrive resta il testo scritto; se gli header sono cambiati altrove vale quello nuovo.
  const headers = headersText(readHeaders(typed).headers) === headersText(http.headers) ? typed : headersText(http.headers)
  const { wrong } = readHeaders(headers)
  const change = (changes: Partial<HttpInput>) => setHttp(sessionId, { ...http, ...changes })
  const methods: string[] = ROUTE_METHODS
  return <div className="fake-run-request">
    <div className="fake-run-input fake-run-method">
      <label htmlFor={`${id}m`}><strong>Method</strong></label>
      <select id={`${id}m`} className="fake-run-field" value={http.method} disabled={disabled} onChange={(event) => change({ method: event.target.value })}>
        {(methods.includes(http.method) ? methods : [http.method, ...methods]).map((method) => <option key={method}>{method}</option>)}
      </select>
    </div>
    <div className="fake-run-input">
      <label htmlFor={`${id}p`}><strong>Path</strong></label>
      <input id={`${id}p`} className="fake-run-field" spellCheck={false} autoComplete="off" placeholder="/orders/42?details=true" value={http.path} disabled={disabled} onChange={(event) => change({ path: event.target.value })} />
    </div>
    <div className="fake-run-input">
      <label htmlFor={`${id}h`}><strong>Headers</strong> <span>one per line</span></label>
      <textarea id={`${id}h`} className="fake-run-field" spellCheck={false} placeholder="Content-Type: application/json" rows={rowsOf(headers, 2)} value={headers} disabled={disabled}
        aria-describedby={wrong ? `${id}w` : undefined} onChange={(event) => { setTyped(event.target.value); change({ headers: readHeaders(event.target.value).headers }) }} />
      {wrong && <p id={`${id}w`} role="status" className="fake-run-warning">Line {wrong} is not used: write it as Name: value.</p>}
    </div>
    <div className="fake-run-input">
      <label htmlFor={`${id}b`}><strong>Body</strong></label>
      <textarea id={`${id}b`} className="fake-run-field" spellCheck={false} rows={rowsOf(http.body, 2)} value={http.body} disabled={disabled} onChange={(event) => change({ body: event.target.value })} />
    </div>
  </div>
}
