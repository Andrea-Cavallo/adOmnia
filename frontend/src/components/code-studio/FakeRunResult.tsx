import { useState } from 'react'
import type { FakeRunState } from '@/stores/codeStudioFakeRun'
import { askWhy } from './fakeRunAsk'
import { FakeRunCases } from './FakeRunCases'

export type DoneFakeRun = Extract<FakeRunState, { phase: 'done' }>

const fileName = (path: string) => path.slice(path.lastIndexOf('/') + 1)

function Outcome({ run: { trace: { returns, panic }, http } }: { run: DoneFakeRun }) {
  if (panic !== null) return <p className="fake-run-value fake-run-error">panic: {panic}</p>
  if (returns.length === 0) return <p className="cs-card-line">Returns nothing</p>
  if (!http) return <p className="fake-run-value">{returns.join(', ')}</p>
  return <><p className="fake-run-value">{returns[0]}</p><pre className="fake-run-value">{returns[1]}</pre></>
}

/** La simulazione al passo scelto: stack, variabili, ritorno e ipotesi. Tutto ciò che viene dall'AI è solo testo. */
export function FakeRunResult({ run, keepFocus, onEdit }: { run: DoneFakeRun; keepFocus: () => void; onEdit: () => void }) {
  const { trace } = run
  const step = trace.steps[run.step]
  const [asking, setAsking] = useState(false)
  const [problem, setProblem] = useState<string | null>(null)
  const ask = async () => {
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
    <footer className="fake-run-actions">
      <button type="button" className="cs-card-action" onClick={() => { keepFocus(); onEdit() }}>Edit input</button>
      <button type="button" className="cs-card-action" disabled={asking} title="Prepares a question about this step in the AI chat. Nothing is sent until you press Enter." onClick={() => void ask()}>Ask why</button>
      <FakeRunCases run={run} keepFocus={keepFocus} />
    </footer>
  </>
}
