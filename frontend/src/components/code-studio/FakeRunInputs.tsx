import { useId } from 'react'
import { Loader2 } from 'lucide-react'
import type { FakeRunInput } from '@/lib/code-studio/fakeRunTypes'
import { cancel, prepareInputs, run as simulate, setDescription, setInputs, type FakeRunState } from '@/stores/codeStudioFakeRun'
import { FakeRunCases } from './FakeRunCases'

interface FakeRunInputsProps {
  run: FakeRunState
  /** C'è un provider AI pronto: senza, i campi si compilano ma nulla può partire. */
  canSend: boolean
  /** Dove va il codice, accanto ai pulsanti che lo inviano. */
  destination: string
  /** Il pulsante premuto sparisce: il focus passa al pannello. */
  keepFocus: () => void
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
export function FakeRunInputs({ run, canSend, destination, keepFocus, onBack }: FakeRunInputsProps) {
  const { sessionId, phase, description, inputs } = run
  const descriptionId = useId()
  const busy = phase === 'preparing' || phase === 'running'
  const retry = phase === 'error' ? run.failed : null
  // Un solo pulsante pieno: il prossimo passo.
  const primary = retry ?? (phase === 'inputs' ? 'prepare' : 'run')
  const style = (action: 'prepare' | 'run') => (primary === action ? 'cs-card-primary' : 'cs-card-action')
  const start = (action: 'prepare' | 'run') => { keepFocus(); void (action === 'prepare' ? prepareInputs : simulate)(sessionId) }

  return <>
    <div className="fake-run-body" role="region" aria-label="Inputs">
      <label htmlFor={descriptionId} className="cs-section-label">Describe the call</label>
      <textarea id={descriptionId} className="fake-run-field fake-run-description" rows={2} value={description} disabled={busy}
        placeholder="Ada orders 5 cans, she is a member" onChange={(event) => setDescription(sessionId, event.target.value)} />
      <h4 className="cs-section-label">Inputs</h4>
      {inputs.length === 0
        ? <p className="cs-card-line">This function takes no inputs.</p>
        : <>
          <p className="cs-card-line">Press Prepare to fill them in, or type them. An empty value means unknown.</p>
          <div className="fake-run-inputs">
            {inputs.map((input, index) => <InputField key={`${index}:${input.name}`} input={input} disabled={busy} onChange={(value) => setInputs(sessionId, inputs.map((item, at) => (at === index ? { ...item, value } : item)))} />)}
          </div>
        </>}
    </div>
    {phase === 'error' && <p role="alert" className="fake-run-strip fake-run-error">{run.error}</p>}
    <footer className="fake-run-actions">
      {busy
        ? <>
          <span role="status" className="fake-run-busy"><Loader2 size={13} className="animate-spin" aria-hidden="true" />{phase === 'preparing' ? 'Preparing inputs…' : 'Simulating…'}</span>
          <button type="button" className="cs-card-action" onClick={() => { keepFocus(); cancel(sessionId) }}>Cancel</button>
        </>
        : <>
          {(inputs.length > 0 || run.http) && <button type="button" className={style('prepare')} disabled={!canSend} title={destination} onClick={() => start('prepare')}>{retry === 'prepare' ? 'Retry' : 'Prepare'}</button>}
          <button type="button" className={style('run')} disabled={!canSend} title={destination} onClick={() => start('run')}>{retry === 'run' ? 'Retry' : 'Run'}</button>
          {canSend && <span className="cs-card-line">{destination}</span>}
          <FakeRunCases run={run} keepFocus={keepFocus} />
          {onBack && <button type="button" className="cs-card-action" onClick={() => { keepFocus(); onBack() }}>Back to result</button>}
        </>}
    </footer>
  </>
}
