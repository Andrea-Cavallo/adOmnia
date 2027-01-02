import { create } from 'zustand'
import { Suspense, lazy, useLayoutEffect, useRef, useState, useSyncExternalStore, type KeyboardEvent, type MouseEvent, type WheelEvent } from 'react'
import { Lightbulb, RefreshCw, X } from 'lucide-react'
import { isAICompanionAvailable } from '@/lib/aiAvailability'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import type { monaco } from '@/lib/monacoSetup'
import type { Explanation } from '@/lib/code-studio/explainPrompt'
import type { ExplainTarget } from '@/lib/code-studio/explainTarget'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { useSettingsStore } from '@/stores/settings'
import { aiDestination } from './aiPolicyGate'
import { EXPLAIN_CODE_ACTION } from './codeStudioAIActions'
import { runCodeStudioAIAction } from './codeStudioAIActionsRunner'
import { openFunctionExplorer } from './codeStudioCodeVision'
import { activeCodeStudioEditor, subscribeCodeStudioEditor } from './codeStudioEditorRegistry'
import { useCodeStudioSymbolServer } from './codeStudioSymbols'
import { showFakeRun } from './fakeRunEditor'
import { countLabel, useCallCounts, type CallCounts } from './useCallCounts'
import { EXPLAIN_CARD_WIDTH, useExplainPlacement } from './useExplainPlacement'
import { useExplainTarget } from './useExplainTarget'
import { useExplanation } from './useExplanation'
import { useFunctionHistory, type HeadRange } from './useFunctionHistory'
import './understanding.css'

const CodeStudioGitHistoryDialog = lazy(() => import('./CodeStudioGitHistoryDialog').then((m) => ({ default: m.CodeStudioGitHistoryDialog })))

/** "Don't show again": hides the cards until the app is opened again. Memory only, on purpose. */
export const useExplainCardsHidden = create<{ hidden: boolean }>(() => ({ hidden: false }))

export interface ExplainCardViewProps {
  target: ExplainTarget
  counts: CallCounts
  explanation: Explanation | null
  status: 'idle' | 'loading' | 'error'
  error: string | null
  canExplain: boolean
  /** Dove va il codice se si preme Explain o Regenerate. */
  explainTitle: string
  historyDisabledReason: string | null
  /** Si sta cercando la funzione in HEAD. */
  historyBusy?: boolean
  onExplain: () => void
  onRegenerate: () => void
  /** Senza handler il pulsante non c'è. */
  onHistory?: () => void
  onCalls: () => void
  /** Senza handler il pulsante non c'è. */
  onAsk?: () => void
  /** Senza handler il pulsante non c'è. */
  onFakeRun?: () => void
  onClose: () => void
  onHideAll: () => void
}

export function ExplainCardView(props: ExplainCardViewProps) {
  const { target, counts, explanation, status, error, canExplain, explainTitle, historyDisabledReason, historyBusy = false, onExplain, onRegenerate, onHistory, onCalls, onAsk, onFakeRun, onClose, onHideAll } = props
  const loading = status === 'loading'
  const explainLabel = { idle: 'Explain', loading: 'Explaining…', error: 'Try again' }[status]
  return <>
    <header className="cs-card-header">
      <strong title={target.name}>{target.name}</strong>
      {canExplain && explanation && <button type="button" className="cs-card-icon-button" aria-label="Regenerate explanation" title={`Regenerate explanation · ${explainTitle}`} disabled={loading} onClick={onRegenerate}><RefreshCw size={14} className={loading ? 'animate-spin' : undefined} /></button>}
      <button type="button" className="cs-card-icon-button" aria-label="Close explanation card" title="Close" onClick={onClose}><X size={14} /></button>
    </header>
    <div className="cs-card-row">
      <span className="cs-card-line">{target.kind} · line {target.line}</span>
      {counts.callers !== null && <button type="button" className="cs-pill" title="Open Function Explorer" onClick={onCalls}>{countLabel(counts.callers, 'caller')}</button>}
      {counts.calls !== null && <button type="button" className="cs-pill" title="Open Function Explorer" onClick={onCalls}>{countLabel(counts.calls, 'call')}</button>}
    </div>
    {(explanation || (status === 'error' && error)) && <div className="cs-card-text">
      {explanation && <>
        <h4 className="cs-section-label">WHAT IT DOES</h4>
        <p>{explanation.what}</p>
        <h4 className="cs-section-label">WHY IT EXISTS</h4>
        <p>{explanation.why ?? 'No comment, caller or commit explains why it exists.'}</p>
      </>}
      {status === 'error' && error && <p role="alert" className="cs-card-error">{error}</p>}
    </div>}
    {((canExplain && !explanation) || onHistory || onAsk || onFakeRun) && <footer className="cs-card-row">
      {canExplain && !explanation && <button type="button" className="cs-card-primary" disabled={loading} title={explainTitle} onClick={onExplain}>{explainLabel}</button>}
      {onHistory && <button type="button" className="cs-card-action" disabled={historyBusy || historyDisabledReason !== null} aria-busy={historyBusy} title={historyDisabledReason ?? undefined} onClick={onHistory}>{historyBusy ? 'Opening…' : 'History'}</button>}
      {onAsk && <button type="button" className="cs-card-action" title="Prepares the question in the AI chat. Nothing is sent until you press Enter." onClick={onAsk}>Ask</button>}
      {onFakeRun && <button type="button" className="cs-card-action" title="Simulates this function with your inputs, without running it. Nothing is sent until you press Prepare or Run." onClick={onFakeRun}>Fake Run</button>}
    </footer>}
    <button type="button" className="self-start text-[11.5px] text-text-3 hover:text-text-1 hover:underline" title="Hide these cards until you open adOmnia again" onClick={onHideAll}>Don't show again</button>
  </>
}

interface ExplainCardProps { editor: monaco.editor.IStandaloneCodeEditor | null; document: GoIDEEditorDocument }

/** Scheda accanto alla funzione al cursore: con più editor affiancati, solo in quello attivo. */
export function CodeStudioExplainCard({ editor, document }: ExplainCardProps) {
  const active = useSyncExternalStore(subscribeCodeStudioEditor, activeCodeStudioEditor)
  const hidden = useExplainCardsHidden((state) => state.hidden)
  // Qui e non nella scheda: il modale resta aperto anche se il cursore lascia la funzione.
  const [history, setHistory] = useState<{ document: GoIDEEditorDocument; range: HeadRange; line: number } | null>(null)
  return <>
    {!hidden && editor && active === editor && <ActiveExplainCard editor={editor} document={document} onShowHistory={(range, line) => setHistory({ document, range, line })} />}
    {history && <Suspense fallback={null}><CodeStudioGitHistoryDialog open document={history.document} range={history.range} line={history.line} onClose={() => setHistory(null)} /></Suspense>}
  </>
}

interface ActiveExplainCardProps extends ExplainCardProps {
  editor: monaco.editor.IStandaloneCodeEditor
  /** line: dove sta la funzione nel testo attuale. */
  onShowHistory: (range: HeadRange, line: number) => void
}

function ActiveExplainCard({ editor, document, onShowHistory }: ActiveExplainCardProps) {
  const { id, sessionId, language } = document.document
  const found = useExplainTarget(editor, document)
  const target = found ?? null
  // La scelta dell'utente (aperta a forza o chiusa) vale finché il cursore resta in quella funzione.
  const scope = target && `${id}\u0000${target.scope}`
  const [choice, setChoice] = useState<{ scope: string; open: boolean } | null>(null)
  // found undefined: non si sa se il cursore è uscito, la scelta resta.
  if (choice && found !== undefined && choice.scope !== scope) setChoice(null)
  const open = choice?.scope === scope ? choice.open : null
  const shown = open === false ? null : target

  const server = useCodeStudioSymbolServer(sessionId, language)
  const serverState = server.state === 'ready' || server.state === 'starting' ? server.state : 'off'
  const counts = useCallCounts(sessionId, id, shown, server.supported ? serverState : 'off')
  const { explanation, status, error, explain } = useExplanation(document, shown)
  const { find: findHistory, disabledReason: historyDisabledReason, busy: historyBusy } = useFunctionHistory(document, shown)
  const ai = useSettingsStore((state) => state.settings.ai)
  const slotRef = useRef<HTMLDivElement>(null)
  const placement = useExplainPlacement(editor, slotRef, shown, open === true)
  const focusWhenShown = useRef(false)
  const mode = placement?.mode ?? 'measuring'
  useLayoutEffect(() => {
    // Una scheda che non si vede più non può tenere il focus.
    if (mode !== 'card') {
      if (slotRef.current?.contains(window.document.activeElement)) editor.focus()
      return
    }
    if (focusWhenShown.current) slotRef.current?.focus()
    focusWhenShown.current = false
  }, [mode, editor])
  if (!shown || !scope) return null
  const canExplain = explain !== null && isAICompanionAvailable(ai)

  const close = () => { setChoice({ scope, open: false }); editor.focus() }
  const expand = (event: MouseEvent) => {
    setChoice({ scope, open: true })
    // detail 0: attivata da tastiera, il focus passa alla scheda invece di perdersi con l'icona.
    focusWhenShown.current = event.detail === 0
  }
  // Il pulsante premuto si disattiva o sparisce: il focus da tastiera resta nella scheda.
  const keepFocusInCard = () => { if (slotRef.current?.contains(window.document.activeElement)) slotRef.current.focus() }
  const startExplain = () => {
    keepFocusInCard()
    // Con la risposta la scheda cresce: chi l'ha chiesta la deve vedere, non ritrovarsi l'icona.
    setChoice({ scope, open: true })
    explain?.()
  }
  const showHistory = async (find: () => Promise<HeadRange | null>) => {
    keepFocusInCard()
    const focused = window.document.activeElement
    const range = await find()
    const now = window.document.activeElement
    // Chi nel frattempo è passato ad altro non si ritrova il modale davanti.
    const stillHere = now === focused || slotRef.current?.contains(now) || editor.getDomNode()?.contains(now)
    if (!range || !stillHere) return
    // Chiudendosi, il modale ridà il focus a chi lo aveva all'apertura.
    editor.focus()
    onShowHistory(range, shown.line)
  }
  // Un click sui pulsanti non toglie il focus al codice; il testo resta selezionabile.
  const keepEditorFocus = (event: MouseEvent) => { if ((event.target as Element).closest('button')) event.preventDefault() }
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== 'Escape') return
    event.stopPropagation()
    close()
  }
  // La scheda sta sopra il codice: se non ha altro da scorrere, la rotella scorre l'editor.
  const onWheel = (event: WheelEvent<HTMLDivElement>) => {
    const scrolls = (element: Element | null) => !!element && element.scrollHeight > element.clientHeight
    if (event.ctrlKey || scrolls(event.currentTarget) || scrolls(event.currentTarget.querySelector('.cs-card-text'))) return
    editor.setScrollPosition({ scrollTop: editor.getScrollTop() + event.deltaY, scrollLeft: editor.getScrollLeft() + event.deltaX })
  }
  return <>
    {mode === 'icon' && <button type="button" className="cs-card-slot cs-card-opener" style={{ top: placement?.top }} aria-label="Show explanation card" title={`About ${shown.name}`}
      onMouseDown={keepEditorFocus} onKeyDown={onKeyDown} onClick={expand}><Lightbulb size={15} /></button>}
    {/* Resta disegnata anche quando non si vede: la sua altezza decide dove può stare. */}
    <div
      ref={slotRef}
      role="complementary"
      aria-label={`About ${shown.name}`}
      tabIndex={-1}
      className="cs-card-slot cs-card"
      data-measuring={mode !== 'card'}
      style={{ top: mode === 'card' ? placement?.top : 0, maxHeight: placement?.maxHeight, width: EXPLAIN_CARD_WIDTH }}
      onMouseDown={keepEditorFocus}
      onKeyDown={onKeyDown}
      onWheel={onWheel}
    >
      <ExplainCardView
        target={shown}
        counts={counts}
        explanation={explanation}
        status={status}
        error={error}
        canExplain={canExplain}
        explainTitle={aiDestination(ai, 'this function')}
        historyDisabledReason={historyDisabledReason}
        historyBusy={historyBusy}
        onExplain={startExplain}
        onRegenerate={startExplain}
        onHistory={findHistory ? () => void showHistory(findHistory) : undefined}
        onCalls={() => void openFunctionExplorer(sessionId, id, shown.line, shown.column)}
        onAsk={isRemoteSessionId(sessionId) ? undefined : () => void runCodeStudioAIAction(editor, EXPLAIN_CODE_ACTION, shown)}
        onFakeRun={canExplain ? () => showFakeRun(document, shown) : undefined}
        onClose={close}
        onHideAll={() => { useExplainCardsHidden.setState({ hidden: true }); editor.focus() }}
      />
    </div>
  </>
}
