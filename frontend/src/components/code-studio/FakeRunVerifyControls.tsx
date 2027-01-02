import { useEffect, useId, useState } from 'react'
import { Loader2 } from 'lucide-react'
import { usePanelVisible } from '@/components/layout/PanelActivity'
import { useDevSessionStore } from '@/stores/devSession'
import { requestProjectTools } from './codeStudioAuthorize'
import type { DoneFakeRun } from './FakeRunResult'
import { FakeRunHttpDialog } from './FakeRunHttpDialog'
import { confirmHttpVerification, openDebugger, previewHttpVerification } from './fakeRunHttpVerify'
import { FakeRunVerifyDialog } from './FakeRunVerifyDialog'
import { useTrusted } from './fakeRunTrust'
import { confirmVerification, declineVerification, isOutsideProject, previewVerification, stopVerification, type FakeRunVerification } from './fakeRunVerify'
import './fakeRunVerify.css'

// Riguardano la funzione o il risultato simulato: cambiare gli input non basta.
const NOT_AN_INPUT = /^(?:only Go|files that use cgo|generic functions|init cannot)| is a (?:channel|function): it cannot be written/

const WORKING: Partial<Record<FakeRunVerification['phase'], string>> = { previewing: 'Preparing the test…', running: 'Running your code…', stopping: 'Stopping…' }

const WRONG_COUNT = / (?:takes|returns) \d+ values?, /

function blockedText(reason: string): string {
  const text = `Cannot verify: ${reason}.`
  if (WRONG_COUNT.test(reason)) return `${text} Run the simulation again.`
  return NOT_AN_INPUT.test(reason) ? text : `${text} Change the value with Edit input.`
}

/** Perché il pulsante non si può premere, e che cosa fare. */
function obstacle(run: DoneFakeRun, authorized: boolean, verification: FakeRunVerification | undefined): string | null {
  if (isOutsideProject(run)) return 'This function is outside the project: only project code can be verified.'
  if (!authorized) return 'Permit tools for this project first'
  if (run.stale) return 'The code changed since this run. Simulate it again before you verify it.'
  return verification?.phase === 'blocked' ? blockedText(verification.reason) : null
}

/** La richiesta in corso, o il suo servizio, è ferma a un breakpoint. */
function usePaused(verification: FakeRunVerification | undefined): boolean {
  const { runId, liveSessionId } = verification?.phase === 'requesting' ? verification : { runId: null, liveSessionId: null }
  return useDevSessionStore(({ runs, sessions }) => runs[runId ?? '']?.state === 'paused' || sessions[liveSessionId ?? '']?.state === 'paused')
}

/** Il pulsante che esegue davvero la funzione Go o invia la richiesta all'handler, con la conferma, lo stop e il motivo quando non si può. */
export function FakeRunVerifyControls({ run, verification, keepFocus }: { run: DoneFakeRun; verification: FakeRunVerification | undefined; keepFocus: () => void }) {
  const { sessionId } = run
  const reasonId = useId()
  const authorized = useTrusted(sessionId)
  const [permitting, setPermitting] = useState(false)
  // Un altro strumento al posto del pannello: la conferma non deve ricomparire da sola.
  useEffect(() => () => declineVerification(sessionId), [sessionId])
  // Un'altra sezione dell'app al posto di Code Studio: nessuna conferma le si apre sopra, nemmeno una in arrivo.
  const visible = usePanelVisible()
  const phase = verification?.phase
  useEffect(() => { if (!visible) declineVerification(sessionId) }, [visible, phase, sessionId])
  const permit = async () => {
    keepFocus()
    setPermitting(true)
    await requestProjectTools(sessionId).finally(() => setPermitting(false))
  }
  const paused = usePaused(verification)
  const progress = verification?.phase === 'requesting' ? verification.message : verification?.phase === 'previewing' && run.http ? 'Checking the request…' : verification && WORKING[verification.phase]
  const working = paused ? 'Paused at a breakpoint. The comparison continues when the response arrives.' : progress
  const blocked = obstacle(run, authorized, verification)
  const problem = verification?.phase === 'stopping' ? verification.problem : null
  const reason = problem ?? (working ? null : blocked ?? (verification?.phase === 'refused' ? verification.reason : null))
  const canStop = verification?.phase === 'running' || verification?.phase === 'requesting' || problem !== null
  const disabled = !!working || blocked !== null

  const verify = () => {
    if (disabled) return
    if (run.http) void previewHttpVerification(sessionId)
    else void previewVerification(sessionId)
  }

  return <div className="fake-run-verify">
    {reason && <span id={reasonId} role="status" className="fake-run-warning">{reason}</span>}
    {!authorized && !working && !isOutsideProject(run) && <button type="button" className="cs-card-action" disabled={permitting} onClick={() => void permit()}>Permit tools</button>}
    {working && <span role="status" className="fake-run-busy"><Loader2 size={13} className="animate-spin" aria-hidden="true" />{working}</span>}
    {paused && <button type="button" className="cs-card-action" onClick={() => openDebugger(sessionId)}>Open the debugger</button>}
    {canStop && <button type="button" className="cs-card-action" onClick={() => { keepFocus(); void stopVerification(sessionId) }}>Stop</button>}
    {/* aria-disabled: chiusa la conferma il focus torna qui, e si può leggere perché è spento. */}
    <button type="button" className="cs-card-action" aria-disabled={disabled} aria-describedby={reason ? reasonId : undefined} title={run.http ? 'Shows the request to your service. It is sent only after you confirm.' : 'Shows a test that runs this function with these values. It runs only after you confirm.'} onClick={verify}>Verify for real</button>
    {visible && verification?.phase === 'confirm' && <FakeRunVerifyDialog name={run.target.name} preview={verification.preview} onCancel={() => declineVerification(sessionId)} onConfirm={() => void confirmVerification(sessionId)} />}
    {visible && verification?.phase === 'confirm-http' && <FakeRunHttpDialog plan={verification.plan} onCancel={() => declineVerification(sessionId)} onConfirm={() => void confirmHttpVerification(sessionId)} />}
  </div>
}
