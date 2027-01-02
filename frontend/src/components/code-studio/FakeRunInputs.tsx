import { useId } from 'react'
import { Loader2 } from 'lucide-react'
import type { FakeRunInput } from '@/lib/code-studio/fakeRunTypes'
import type { DevEntity } from '@/lib/devcontext-api'
import { cancel, run as simulate, setDescription, setInputs, type FakeRunState } from '@/stores/codeStudioFakeRun'
import { FakeRunCases } from './FakeRunCases'
import { clearFakeRunLookup } from './fakeRunEditor'
import { pathProblem } from './fakeRunHttpRequest'
import { prepareFromDescription, useLoadedCase } from './fakeRunLoadedCase'
import { FakeRunMode, FakeRunRequestFields } from './FakeRunRequestFields'

interface FakeRunInputsProps {
  run: FakeRunState
  /** Le route che questa funzione serve; vuoto se non è un handler. */
  routes: DevEntity[]
  /** C'è un provider AI pronto: senza, i campi si compilano ma nulla può partire. */
  canSend: boolean
  /** Dove va il codice, accanto ai pulsanti che lo inviano. */
  destination: string
  /** Il pulsante premuto sparisce: il focus passa al pannello. */
  keepFocus: () => void
  /** L'esito di salva e carica, che resta quando la vista cambia. */
  say: (message: string) => void
  /** Torna al risultato che c'è ancora. */
  onBack?: () => void
}

const rowsOf = (text: string) => Math.min(8, text.split('\n').length)

function InputField({ input, disabled, onChange }: { input: FakeRunInput; disabled: boolean; onChange: (value: string) => void }) {
  const id = useId()
  return <div className="fake-run-input">
    <label htmlFor={id}><strong>{input.name}</strong> {input.type && <span>{input.type}</span>}</label>
    <textarea id={id} className="fake-run-field" spellCheck={false} rows={rowsOf(input.value)} value={input.value} disabled={disabled} onChange={(event) => onChange(event.target.value)} />
  </div>
}

/** Gli input della simulazione: descritti a parole e proposti dall'AI, oppure scritti a mano. */
export function FakeRunInputs({ run, routes, canSend, destination, keepFocus, say, onBack }: FakeRunInputsProps) {
  const { sessionId, phase, description, inputs, http } = run
  const descriptionId = useId()
  const busy = phase === 'preparing' || phase === 'running'
  const retry = phase === 'error' ? run.failed : null
  const canPrepare = inputs.length > 0 || http !== null
  const wrongPath = http && pathProblem(http)
  const loaded = useLoadedCase((state) => state[sessionId])
  // Da quale descrizione vengono questi input: quella del caso caricato, o quella usata dall'AI.
  const source = loaded?.description ?? run.preparedFrom
  const outdated = canPrepare && description.trim() !== '' && description.trim() !== source?.trim()
  // Un solo pulsante pieno: il prossimo passo.
  const primary = outdated ? 'prepare' : retry ?? (phase === 'inputs' ? 'prepare' : 'run')
  const style = (action: 'prepare' | 'run') => (primary === action ? 'cs-card-primary' : 'cs-card-action')
  const start = (action: 'prepare' | 'run') => {
    keepFocus()
    say('')
    clearFakeRunLookup(sessionId)
    void (action === 'prepare' ? prepareFromDescription : simulate)(sessionId)
  }

  return <>
    <div className="fake-run-body" role="region" aria-label="Inputs">
      <FakeRunMode run={run} routes={routes} disabled={busy} />
      {canPrepare && <>
        <label htmlFor={descriptionId} className="cs-section-label">Describe the call</label>
        <textarea id={descriptionId} className="fake-run-field fake-run-description" rows={2} value={description} disabled={busy}
          placeholder="Ada orders 5 cans, she is a member" onChange={(event) => setDescription(sessionId, event.target.value)} />
      </>}
      <h4 className="cs-section-label">{http ? 'Request' : 'Inputs'}</h4>
      {http && <>
        <p className="cs-card-line">Press Prepare to fill in the request, or type it.</p>
        <FakeRunRequestFields sessionId={sessionId} http={http} disabled={busy} />
      </>}
      {!http && (inputs.length === 0
        ? <p className="cs-card-line">This function takes no inputs.</p>
        : <>
          <p className="cs-card-line">Press Prepare to fill them in, or type them. An empty value means unknown.</p>
          <div className="fake-run-inputs">
            {inputs.map((input, index) => <InputField key={`${index}:${input.name}`} input={input} disabled={busy} onChange={(value) => setInputs(sessionId, inputs.map((item, at) => (at === index ? { ...item, value } : item)))} />)}
          </div>
        </>)}
    </div>
    {wrongPath && !busy && <p role="status" className="fake-run-strip fake-run-warning">{wrongPath}</p>}
    {phase === 'error' && <p role="alert" className="fake-run-strip fake-run-error">{run.error}</p>}
    {outdated && run.prepared && !busy && <p role="status" className="fake-run-strip fake-run-hint">
      {source ? 'The description changed: prepare the input again, or run with these values.' : 'These values do not come from the description: prepare the input, or run with these values.'}
    </p>}
    <footer className="fake-run-actions">
      {busy
        ? <>
          <span role="status" className="fake-run-busy"><Loader2 size={13} className="animate-spin" aria-hidden="true" />{phase === 'preparing' ? 'Preparing inputs…' : 'Simulating…'}</span>
          <button type="button" className="cs-card-action" onClick={() => { keepFocus(); cancel(sessionId) }}>Cancel</button>
        </>
        : <>
          {canPrepare && <button type="button" className={style('prepare')} disabled={!canSend || http?.path === ''} title={destination} onClick={() => start('prepare')}>{retry === 'prepare' ? 'Retry' : 'Prepare'}</button>}
          <button type="button" className={style('run')} disabled={!canSend || !!wrongPath} title={destination} onClick={() => start('run')}>{retry === 'run' ? 'Retry' : 'Run'}</button>
          {canSend && <span className="cs-card-line">{destination}</span>}
          <FakeRunCases run={run} keepFocus={keepFocus} say={say} />
          {onBack && <button type="button" className="cs-card-action" onClick={() => { keepFocus(); onBack() }}>Back to result</button>}
        </>}
    </footer>
  </>
}
