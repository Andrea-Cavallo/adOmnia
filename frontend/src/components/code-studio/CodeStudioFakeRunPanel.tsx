import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { ChevronLeft, ChevronRight, Crosshair, Loader2, RotateCcw, X } from 'lucide-react'
import { isAICompanionAvailable } from '@/lib/aiAvailability'
import type { FakeRunTrace } from '@/lib/code-studio/fakeRunTypes'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { openSettingsSection } from '@/lib/moduleRouting'
import { goToStep, useFakeRunStore, type FakeRunState } from '@/stores/codeStudioFakeRun'
import { useSettingsStore } from '@/stores/settings'
import { aiDestination } from './aiPolicyGate'
import { requestProjectTools } from './codeStudioAuthorize'
import { REMOTE_NO_AI } from './codeStudioCommands'
import { clearFakeRunLookup, highlightFakeRunStep, openFakeRunAtCaret, openFakeRunStepFile, useFakeRunLookup } from './fakeRunEditor'
import { forgetOtherCase } from './fakeRunLoadedCase'
import { FakeRunInputs } from './FakeRunInputs'
import { FakeRunResult, type DoneFakeRun } from './FakeRunResult'
import { useHandlerRoutes } from './fakeRunRoutes'
import { isTrusted, NEEDS_TRUST, useTrusted } from './fakeRunTrust'
import './understanding.css'
import './fakeRun.css'

const Notice = ({ children }: { children: ReactNode }) => <div className="fake-run-notice">{children}</div>

/** aria-disabled e non disabled: un pulsante che si disattiva sotto il dito perderebbe il focus, e con lui le frecce. */
function StepButton({ label, disabled, onClick, children }: { label: string; disabled: boolean; onClick: () => void; children: ReactNode }) {
  return <button type="button" className="cs-card-icon-button" aria-label={label} title={label} aria-disabled={disabled} onClick={() => { if (!disabled) onClick() }}>{children}</button>
}

function Steps({ run: { sessionId, step, trace: { steps } } }: { run: DoneFakeRun }) {
  return <div className="fake-run-steps" role="group" aria-label="Steps">
    <StepButton label="Previous step" disabled={step === 0} onClick={() => goToStep(sessionId, step - 1)}><ChevronLeft size={15} /></StepButton>
    <span aria-live="polite"><span aria-hidden="true">{step + 1}/{steps.length}</span><span className="sr-only">Step {step + 1} of {steps.length}. {steps[step].note}</span></span>
    <StepButton label="Next step" disabled={step === steps.length - 1} onClick={() => goToStep(sessionId, step + 1)}><ChevronRight size={15} /></StepButton>
    <StepButton label="Restart" disabled={step === 0} onClick={() => goToStep(sessionId, 0)}><RotateCcw size={13} /></StepButton>
  </div>
}

function PickFunction({ sessionId, searching }: { sessionId: string; searching: boolean }) {
  return <button type="button" className="cs-card-action" disabled={searching} onClick={() => void openFakeRunAtCaret(sessionId)}>
    {searching && <Loader2 size={12} className="animate-spin" aria-hidden="true" />}{searching ? 'Looking for the function…' : 'Use the function at the caret'}
  </button>
}

/** Il modo di sempre per fidarsi di un progetto: la stessa domanda, e poi parte il language server. */
function TrustProject({ sessionId, keepFocus }: { sessionId: string; keepFocus: () => void }) {
  const trust = async () => {
    keepFocus()
    await requestProjectTools(sessionId)
    if (isTrusted(sessionId)) clearFakeRunLookup(sessionId)
  }
  return <button type="button" className="cs-card-action" onClick={() => void trust()}>Trust this project…</button>
}

interface FakeRunViewProps { run: FakeRunState; visible: boolean; searching: boolean; panel: () => HTMLElement | null; onSteps: (shown: boolean) => void }

function FakeRunView({ run, visible, searching, panel, onSteps }: FakeRunViewProps) {
  const { sessionId, target } = run
  const routes = useHandlerRoutes(run)
  const ai = useSettingsStore((state) => state.settings.ai)
  const canSend = isAICompanionAvailable(ai)
  // Edit input tiene il risultato finché gli input restano quelli: vale per questa simulazione, non per la prossima.
  const [edited, setEdited] = useState<FakeRunTrace | null>(null)
  const [message, setMessage] = useState('')
  const result = run.phase === 'done' && run.trace !== edited ? run : null
  const trace = result?.trace ?? null
  const step = result?.step ?? 0
  const keepFocus = () => panel()?.focus()
  useEffect(() => forgetOtherCase(sessionId, run.functionKey), [sessionId, run.functionKey])
  useEffect(() => onSteps(trace !== null), [onSteps, trace])
  useEffect(() => {
    if (!trace || !visible) return
    // Si segue il passo nel codice solo se lo sta scorrendo l'utente: chi intanto scrive altrove non si vede cambiare file.
    const follow = panel()?.contains(window.document.activeElement) ?? false
    if (follow) void openFakeRunStepFile(sessionId, trace)
    return highlightFakeRunStep(sessionId, trace, step, follow)
  }, [sessionId, trace, step, visible, panel])

  return <>
    <header className="fake-run-header">
      <strong title={`${run.relativePath}:${target.line}`}>{target.name}</strong>
      <span className="cs-pill fake-run-label">Simulated, not executed</span>
      {result && <Steps run={result} />}
      <button type="button" className="cs-card-icon-button fake-run-pick" aria-label="Use the function at the caret" title="Use the function at the caret" disabled={searching} onClick={() => void openFakeRunAtCaret(sessionId)}>
        {searching ? <Loader2 size={13} className="animate-spin" /> : <Crosshair size={13} />}
      </button>
    </header>
    {run.stale && <p role="status" className="fake-run-strip fake-run-warning">Code changed since this run</p>}
    {!canSend && <p className="fake-run-strip">Fake Run needs a working AI provider: it reads the code and simulates it. <button type="button" className="cs-card-action" onClick={() => openSettingsSection('ai')}>Open AI settings</button></p>}
    {result
      ? <FakeRunResult run={result} keepFocus={keepFocus} say={setMessage} onEdit={() => setEdited(result.trace)} />
      : <FakeRunInputs run={run} routes={routes} canSend={canSend} destination={aiDestination(ai, 'the code and the inputs')} keepFocus={keepFocus} say={setMessage} onBack={run.phase === 'done' ? () => setEdited(null) : undefined} />}
    {/* Sempre presente, e qui: caricare un caso dal risultato cambia la vista, ma il messaggio resta. */}
    <p role="status" className="fake-run-message">{message}</p>
  </>
}

const isTextField = (element: EventTarget) => element instanceof HTMLElement && (element.isContentEditable || /^(?:INPUT|TEXTAREA|SELECT)$/.test(element.tagName))

/** Fake Run: simula la funzione scelta con gli input dell'utente, senza eseguirla. */
export function CodeStudioFakeRunPanel({ sessionId, visible }: { sessionId: string; visible: boolean }) {
  const run = useFakeRunStore((state) => state.runs[sessionId])
  const lookup = useFakeRunLookup((state) => state.lookups[sessionId])
  const wantsFocus = useFakeRunLookup((state) => state.focus === sessionId) && visible
  const root = useRef<HTMLDivElement>(null)
  const [panel] = useState(() => () => root.current)
  const [stepping, setStepping] = useState(false)
  const searching = lookup?.searching ?? false
  const trusted = useTrusted(sessionId)
  useEffect(() => {
    if (!wantsFocus) return
    useFakeRunLookup.setState({ focus: null })
    root.current?.focus()
  }, [wantsFocus])

  const onKeyDown = (event: KeyboardEvent) => {
    const direction = { ArrowLeft: -1, ArrowRight: 1 }[event.key]
    if (!direction || !stepping || event.ctrlKey || event.metaKey || event.altKey || event.shiftKey) return
    // I menu sono disegnati altrove, ma i loro eventi React passano di qui.
    if (isTextField(event.target) || !event.currentTarget.contains(event.target as Node)) return
    event.preventDefault()
    const now = useFakeRunStore.getState().runs[sessionId]
    if (now) goToStep(sessionId, now.step + direction)
  }

  if (isRemoteSessionId(sessionId)) return <Notice><p>{REMOTE_NO_AI}</p></Notice>
  const keepFocus = () => root.current?.focus()
  const problem = lookup && !lookup.searching ? lookup.problem : null
  return <div ref={root} className="fake-run" role="group" aria-label="Fake Run" tabIndex={-1} onKeyDown={onKeyDown}>
    {problem && run && <div className="fake-run-strip fake-run-warning">
      <span role="alert">{problem}</span>
      {!trusted && <TrustProject sessionId={sessionId} keepFocus={keepFocus} />}
      <button type="button" className="cs-card-icon-button" aria-label="Dismiss" title="Dismiss" onClick={() => { root.current?.focus(); clearFakeRunLookup(sessionId) }}><X size={13} /></button>
    </div>}
    {run
      ? <FakeRunView key={run.functionKey} run={run} visible={visible} searching={searching} panel={panel} onSteps={setStepping} />
      : <Notice>
        <p>{problem ?? 'Simulate a function with your inputs, without running it.'}</p>
        {!problem && <p className="cs-card-line">{trusted ? 'Put the caret inside a function to start.' : NEEDS_TRUST}</p>}
        {trusted ? <PickFunction sessionId={sessionId} searching={searching} /> : <TrustProject sessionId={sessionId} keepFocus={keepFocus} />}
      </Notice>}
  </div>
}
