import { useState } from 'react'
import { useCodeStudioStore } from '@/stores/codeStudio'
import type { FakeRunState } from '@/stores/codeStudioFakeRun'
import { askWhy } from './fakeRunAsk'
import { FakeRunCases } from './FakeRunCases'
import { FakeRunVerdict } from './FakeRunVerdict'
import { FakeRunVerifyControls } from './FakeRunVerifyControls'
import { useFakeRunVerifyStore } from './fakeRunVerify'

export type DoneFakeRun = Extract<FakeRunState, { phase: 'done' }>

const fileName = (path: string) => path.slice(path.lastIndexOf('/') + 1)

function Outcome({ run: { trace: { returns, panic }, http } }: { run: DoneFakeRun }) {
  if (panic !== null) return <p className="fake-run-value fake-run-error">panic: {panic}</p>
  if (returns.length === 0) return <p className="cs-card-line">Returns nothing</p>
  if (!http) return <p className="fake-run-value">{returns.join(', ')}</p>
  return <><p className="fake-run-value">{returns[0]}</p><pre className="fake-run-value">{returns[1]}</pre></>
}

/** La simulazione al passo scelto: stack, variabili, ritorno e ipotesi. Tutto ciò che viene dall'AI è solo testo. */
export function FakeRunResult({ run, keepFocus, say, onEdit }: { run: DoneFakeRun; keepFocus: () => void; say: (message: string) => void; onEdit: () => void }) {
  const { trace } = run
  const step = trace.steps[run.step]
  const verification = useFakeRunVerifyStore((state) => state.verifications[run.sessionId])
  // Mentre il codice gira il pulsante Stop deve restare in vista.
  const verifying = verification?.phase === 'previewing' || verification?.phase === 'running' || verification?.phase === 'requesting'
  const [asking, setAsking] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const ask = async () => {
    if (asking) return
    setAsking(true)
    setProblem(null)
    try {
      await askWhy(run)
    } catch (error) {
      setProblem(error instanceof Error ? error.message : String(error))
    } finally {
      setAsking(false)
    }
  }

  return <>
    {/* tabIndex: le colonne lunghe si scorrono anche da tastiera. */}
    <div className="fake-run-body" role="region" aria-label="Simulation" tabIndex={0}>
      {step.note && <p className="fake-run-note">{step.note}</p>}
      <div className="fake-run-columns">
        <section aria-label="Call stack">
          <h4 className="cs-section-label">Call stack</h4>
          {step.stack.length === 0
            ? <p className="cs-card-line">Not reported</p>
            : <ol className="fake-run-rows">{step.stack.map((frame, index) => <li key={index}><span>{frame.function}</span><span title={`${frame.path}:${frame.line}`}>{fileName(frame.path)}:{frame.line}</span></li>)}</ol>}
        </section>
        <section aria-label="Variables">
          <h4 className="cs-section-label">Variables</h4>
          {step.variables.length === 0
            ? <p className="cs-card-line">None at this step</p>
            : <dl className="fake-run-rows">{step.variables.map(({ name, value }, index) => <div key={index}><dt>{name}</dt><dd>{value}</dd></div>)}</dl>}
        </section>
        <div>
          <section aria-label="Return">
            <h4 className="cs-section-label">Return</h4>
            <Outcome run={run} />
          </section>
          <section aria-label="Assumed">
            <h4 className="cs-section-label">Assumed</h4>
            {trace.assumptions.length === 0
              ? <p className="cs-card-line">No assumptions reported</p>
              : <ul className="fake-run-assumed">{trace.assumptions.map((text, index) => <li key={index}>{text}</li>)}</ul>}
          </section>
        </div>
      </div>
    </div>
    {problem && <p role="alert" className="fake-run-strip fake-run-error">{problem}</p>}
    {verification?.phase === 'done' && <FakeRunVerdict verdict={verification.verdict} onOpen={(path, line) => void useCodeStudioStore.getState().openLocation(path, line)} />}
    <footer className="fake-run-actions">
      <button type="button" className="cs-card-action" disabled={verifying} title={verifying ? 'Stop the verification first' : undefined} onClick={() => { keepFocus(); onEdit() }}>Edit input</button>
      <button type="button" className="cs-card-action" aria-disabled={asking} title="Prepares a question about this step in the AI chat. Nothing is sent until you press Enter." onClick={() => void ask()}>Ask why</button>
      <FakeRunCases run={run} keepFocus={keepFocus} say={say} />
      {(run.http || run.language === 'go') && <FakeRunVerifyControls run={run} verification={verification} keepFocus={keepFocus} />}
    </footer>
  </>
}
