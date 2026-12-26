import { createPortal } from 'react-dom'
import { ChevronLeft, ChevronRight, RefreshCw, History } from 'lucide-react'
import { CodeStudioCommitTree } from './CodeStudioCommitTree'
import { CodeStudioEditorTabs } from './CodeStudioEditorTabs'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import * as GitSync from '@/wailsjs/go/main/GitSync'
import { parseGitOverview } from '@/lib/git/overview'
import './codeStudioCommitDock.css'
import './codeStudioNothingDialogs.css'
import { isRemoteSessionId } from '@/lib/code-studio/remoteSession'
import { logBackgroundError } from '@/lib/code-studio/backgroundError'
import { Suspense, lazy, useEffect, useRef, useState } from 'react'
import { AlertCircle, AlertTriangle, FlaskConical, GitCommitHorizontal, Sparkles } from 'lucide-react'
import { isAICompanionAvailable } from '@/lib/aiAvailability'
import { draftCodeStudioCommitMessage, type CommitMessageSymbol } from './codeStudioCommitMessageAI'
import { loadCommitFormat, normalizeCommitTemplate, saveCommitFormat, type CommitFormatPreference } from './codeStudioCommitFormat'
import { useSettingsStore } from '@/stores/settings'
import { pushGoIDERepository, getGoIDEChangedSymbols, type GoIDEVCSChangedSymbol } from '@/lib/code-studio-vcs-api'
import { runCodeStudioChangedTests } from './codeStudioQuickActions'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { mergedReports, useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { precommitProblems, type CodeStudioPrecommitSummary } from './codeStudioPrecommit'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'
import { CodeStudioAlert, CodeStudioButton, CodeStudioModal } from './CodeStudioModal'
import { CodeStudioFileIcon } from './CodeStudioFileIcon'
import * as GoIDEBindings from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'
import { activeLocalReplaces, isGoModPath, type GoModReplace } from '@/lib/goModLocalReplaces'

// Loads Monaco: only when shown.
const CodeStudioCommitDiff = lazy(() => import('./CodeStudioCommitDiff').then((m) => ({ default: m.CodeStudioCommitDiff })))

interface CodeStudioCommitDialogProps {
  sessionId: string
  open: boolean
  onClose: () => void
  dock?: {
    target: HTMLElement | null
    documents: GoIDEEditorDocument[]
    activeId: string
    onRequestClose: (documents: GoIDEEditorDocument[]) => void
    showGit: () => void
  }
  onResolveConflicts?: () => void
}

const STATUS_LABEL: Record<string, string> = { M: 'modified', A: 'added', D: 'deleted', R: 'renamed', '?': 'untracked', U: 'conflict' }

function describe(status: string): string {
  const code = status.trim().charAt(0) || status.trim().charAt(1)
  return STATUS_LABEL[code] ?? status.trim()
}

const STATUS_TONE: Record<string, string> = { M: 'text-accent', A: 'text-success', D: 'text-danger', R: 'text-warning' }

const PRECOMMIT_KEY = 'adomnia.codeStudio.precommitChecks'

function loadPrecommitPreference(): boolean {
  try { return localStorage.getItem(PRECOMMIT_KEY) !== 'off' } catch { return true }
}

function savePrecommitPreference(enabled: boolean): void {
  try { localStorage.setItem(PRECOMMIT_KEY, enabled ? 'on' : 'off') } catch { /* preferenza solo locale */ }
}

/** Errori gopls e risultati del linter sui file modificati, limitati ai file spuntati. */
async function runPrecommitChecks(sessionId: string, selected: Set<string>): Promise<CodeStudioPrecommitSummary> {
  const lsp = useCodeStudioLspStore.getState()
  if (lsp.linter[sessionId]?.available) await lsp.runLint(sessionId, true)
  const state = useCodeStudioLspStore.getState()
  return precommitProblems(Object.values(mergedReports(state.diagnostics[sessionId], state.lint[sessionId]?.reports)), selected)
}

const TOUCH_LABEL: Record<string, string> = { http: 'HTTP API', grpc: 'gRPC', db: 'database', broker: 'broker' }

const CHANGE_MARK: Record<string, { mark: string; className: string }> = {
  added: { mark: '+', className: 'text-success' },
  modified: { mark: '~', className: 'text-accent' },
  removed: { mark: '−', className: 'text-danger' },
}

/** Dichiarazioni Go toccate dai file spuntati: cosa cambia davvero, prima di scrivere il messaggio. */
function ChangedSymbols({ symbols, selected, onClose }: { symbols: GoIDEVCSChangedSymbol[]; selected: Set<string>; onClose: () => void }) {
  const openLocation = useCodeStudioStore((state) => state.openLocation)
  const visible = symbols.filter((symbol) => selected.has(symbol.relativePath))
  if (visible.length === 0) return null
  const tests = visible.filter((symbol) => symbol.test).length
  const api = visible.filter((symbol) => symbol.exported && !symbol.test).length
  const breaking = visible.filter((symbol) => symbol.breaking).length
  const touching = (tag: string) => visible.filter((symbol) => symbol.touches?.includes(tag)).length
  const areas = (['http', 'grpc', 'db', 'broker'] as const).map((tag) => ({ tag, count: touching(tag) })).filter((item) => item.count > 0)
  return (
    <details className="border-b border-border-1 px-3 py-2 text-[12px]">
      <summary className="flex cursor-pointer items-center gap-2 text-text-2">
        <span className="font-medium">{visible.length} changed symbol{visible.length === 1 ? '' : 's'}</span>
        <span className="text-text-4">· {api} exported · {tests} test{tests === 1 ? '' : 's'}{areas.map((item) => ` · ${item.count} ${TOUCH_LABEL[item.tag]}`).join('')}</span>
        {breaking > 0 && <span className="text-danger">{breaking} breaking</span>}
        <button type="button" onClick={(event) => { event.preventDefault(); onClose(); void runCodeStudioChangedTests() }} title="Run go test on the packages with changed Go files and on the packages that import them" className="ml-auto flex items-center gap-1 rounded px-1.5 py-0.5 text-[11px] text-success hover:bg-success/10">
          <FlaskConical size={12} aria-hidden="true" /> Test changed packages
        </button>
      </summary>
      <div className="mt-1.5 max-h-[18vh] overflow-auto">
        {visible.map((symbol) => {
          const change = CHANGE_MARK[symbol.change] ?? CHANGE_MARK.modified
          const label = <><span className={`w-3 shrink-0 text-center font-semibold ${change.className}`} aria-label={symbol.change}>{change.mark}</span><span className="w-12 shrink-0 text-[10.5px] text-text-4">{symbol.kind}</span><span className={`truncate font-mono text-[11.5px] ${symbol.exported ? 'text-text-1' : 'text-text-2'}`}>{symbol.name}</span>{symbol.breaking && <span title={symbol.change === 'removed' ? 'Exported symbol removed: callers outside the package break' : 'Exported signature changed: callers outside the package may break'} className="gs-badge h-[16px] text-[10px] text-danger">breaking</span>}{symbol.test && <span className="gs-badge h-[16px] text-[10px]">test</span>}{symbol.touches?.map((tag) => <span key={tag} title={`Touches ${TOUCH_LABEL[tag] ?? tag} (read from the source)`} className="gs-badge h-[16px] text-[10px] text-warning">{TOUCH_LABEL[tag] ?? tag}</span>)}<span className="ml-auto shrink-0 truncate font-mono text-[10.5px] text-text-4">{symbol.relativePath}{symbol.line ? `:${symbol.line}` : ''}</span></>
          return symbol.line
            ? <button key={`${symbol.relativePath}:${symbol.kind}:${symbol.name}`} type="button" onClick={() => { onClose(); void openLocation(symbol.relativePath, symbol.line, 1) }} className="flex h-6 w-full items-center gap-2 rounded px-1.5 text-left hover:bg-surface-2/60">{label}</button>
            : <div key={`${symbol.relativePath}:${symbol.kind}:${symbol.name}`} className="flex h-6 items-center gap-2 px-1.5 opacity-80" title="Removed: no longer in the file">{label}</div>
        })}
      </div>
    </details>
  )
}

/** Commit (Ctrl+Shift+K): si registrano solo i file spuntati; i file non versionati partono esclusi. */
export function CodeStudioCommitDialog({ sessionId, open, onClose, onResolveConflicts, dock }: CodeStudioCommitDialogProps) {
  const status = useCodeStudioVCSStore((state) => state.status[sessionId] ?? null)
  const [revision, setRevision] = useState(0)
  const [pushAfterChecks, setPushAfterChecks] = useState(false)
  const [preview, setPreview] = useState(true)
  const [stashError, setStashError] = useState('')
  const [stash, setStash] = useState(false)
  const [stashes, setStashes] = useState<string[] | null>(null)
  const root = dock && stash ? status?.repoRoot : ''
  useEffect(() => {
    if (!root) return
    let cancelled = false
    GitSync.Overview(root, 1).then(raw => {
      if (!cancelled) setStashes(parseGitOverview(raw).stashes)
    }).catch(reason => { if (!cancelled) setStashError(String(reason)) })
    return () => { cancelled = true }
  }, [root])
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [symbols, setSymbols] = useState<GoIDEVCSChangedSymbol[]>([])
  const [checkFirst, setCheckFirst] = useState(loadPrecommitPreference)
  const [blocked, setBlocked] = useState<CodeStudioPrecommitSummary | null>(null)
  const [focused, setFocused] = useState<string | null>(null)
  const [fetchedReplaces, setLocalReplaces] = useState<(GoModReplace & { file: string })[]>([])
  const [aiBusy, setAiBusy] = useState(false)
  const [commitFormat, setCommitFormat] = useState<CommitFormatPreference>(loadCommitFormat)
  // Server content is not sent to AI providers.
  const aiAvailable = useSettingsStore((state) => isAICompanionAvailable(state.settings.ai)) && !isRemoteSessionId(sessionId)
  const messageRef = useRef<HTMLTextAreaElement>(null)
  const [formHeight, setFormHeight] = useState(dock ? 190 : 300)
  const changes = status?.changes ?? []

  // Opening (or switching session) resets the transient form state during render, not in an effect.
  const openKey = open ? sessionId : null
  const [seenOpenKey, setSeenOpenKey] = useState<string | null>(null)
  if (seenOpenKey !== openKey) {
    setSeenOpenKey(openKey)
    if (openKey !== null) {
      setError(null)
      setBlocked(null)
      setBusy(false)
      setSymbols([])
    }
  }

  useEffect(() => {
    if (!open) return
    void useCodeStudioVCSStore.getState().refreshStatus(sessionId)
    let cancelled = false
    // Facoltativo: se il calcolo fallisce il commit resta disponibile, senza riepilogo.
    getGoIDEChangedSymbols(sessionId).then((items) => { if (!cancelled) setSymbols(items) }).catch(logBackgroundError('changed symbols'))
    const timer = window.setTimeout(() => messageRef.current?.focus(), 30)
    return () => { cancelled = true; window.clearTimeout(timer) }
  }, [open, sessionId])
  // The selection restarts only when the list of changed files changes, not on every tick.
  const changesKey = open ? JSON.stringify(changes.map(change => [change.relativePath, change.untracked, change.conflicted])) : null
  const [seenChangesKey, setSeenChangesKey] = useState<string | null>(null)
  if (seenChangesKey !== changesKey) {
    setSeenChangesKey(changesKey)
    if (changesKey !== null) {
      setSelected(current => new Set(changes.filter(change => !change.conflicted &&
        (dock && seenChangesKey && seenChangesKey !== '[]' ? current.has(change.relativePath) : !change.untracked)
      ).map(change => change.relativePath)))
      setFocused((current) => (current && changes.some((change) => change.relativePath === current) ? current : changes.find((change) => !change.untracked)?.relativePath ?? changes[0]?.relativePath ?? null))
    }
  }

  const selectedGoMods = [...selected].filter(isGoModPath).sort((a, b) => a.localeCompare(b)).join('\n')
  useEffect(() => {
    if (!open || !selectedGoMods) return
    let cancelled = false
    void Promise.all(selectedGoMods.split('\n').map(async (file) => {
      try {
        const diff = await GoIDEBindings.VCSWorkingDiff(sessionId, file)
        return activeLocalReplaces(diff.modified).map((entry) => ({ ...entry, file }))
      } catch {
        return []
      }
    })).then((found) => { if (!cancelled) setLocalReplaces(found.flat()) })
    return () => { cancelled = true }
  }, [open, sessionId, selectedGoMods])

  const localReplaces = open && selectedGoMods ? fetchedReplaces : []

  if (!open) return null

  const toggle = (path: string) => setSelected((current) => {
    const next = new Set(current)
    if (next.has(path)) next.delete(path)
    else next.add(path)
    return next
  })

  const commit = async (force = false, push = false) => {
    if (busy || !message.trim() || selected.size === 0) return
    setBusy(true)
    setError(null)
    setBlocked(null)
    try {
      // Si registra il contenuto salvato: prima si salvano gli editor modificati.
      if (!await useCodeStudioStore.getState().saveAllDocuments(sessionId)) return setBusy(false)
      if (checkFirst && !force) {
        const problems = await runPrecommitChecks(sessionId, selected)
        if (problems.errors + problems.warnings > 0) {
          setPushAfterChecks(push)
          setBlocked(problems)
          return setBusy(false)
        }
      }
      const hash = await useCodeStudioVCSStore.getState().commit(sessionId, message.trim(), [...selected])
      useCodeStudioLspStore.setState({ message: `Committed ${selected.size} file(s) as ${hash ?? 'a new commit'}.` })
      setMessage('')
      if (push) {
        try {
          await pushGoIDERepository(sessionId)
        } catch (reason) {
          setBusy(false)
          setError(`Committed locally. Push failed: ${String(reason)}`)
          return
        }
      }
      onClose()
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason))
      setBusy(false)
    }
  }

  /** Trascina il bordo fra elenco file e commit: l'altezza del pannello cambia senza toccare il diff. */
  const resizeForm = (event: React.MouseEvent) => {
    event.preventDefault()
    const startY = event.clientY
    const startHeight = formHeight
    const move = (next: MouseEvent) => setFormHeight(Math.min(560, Math.max(170, startHeight + startY - next.clientY)))
    const stop = () => { window.removeEventListener('mousemove', move); window.removeEventListener('mouseup', stop) }
    window.addEventListener('mousemove', move)
    window.addEventListener('mouseup', stop)
  }

  const canCommit = !busy && !!message.trim() && selected.size > 0

  /** Bozza del messaggio dal diff dei file spuntati: la bozza si può sempre modificare prima del commit. */
  const draftMessage = async () => {
    if (aiBusy || selected.size === 0) return
    setAiBusy(true)
    setError(null)
    try {
      const changed: CommitMessageSymbol[] = symbols
        .filter((symbol) => selected.has(symbol.relativePath))
        .map((symbol) => ({ name: symbol.name, kind: symbol.kind, change: symbol.change, breaking: symbol.breaking, test: symbol.test }))
      setMessage(await draftCodeStudioCommitMessage(sessionId, [...selected], changed, status?.branch ?? '', commitFormat))
    } catch (reason) {
      setError(`AI commit message: ${reason instanceof Error ? reason.message : String(reason)}`)
    } finally {
      setAiBusy(false)
    }
  }

  // Il cambio di formato vale per la prossima bozza; il testo già scritto resta come l'utente lo vede.
  const changeFormat = (patch: Partial<CommitFormatPreference>) => {
    const next = { ...commitFormat, ...patch }
    setCommitFormat(next)
    saveCommitFormat(next)
  }

  const formId = dock ? 'commit-dock' : 'code-studio-commit'
  const controls = <>
      <div role="separator" aria-orientation="horizontal" aria-label="Resize commit panel" title="Drag to resize the commit panel" onMouseDown={resizeForm} className="-mt-px h-1.5 shrink-0 cursor-row-resize border-t border-border-1 hover:bg-accent/30" />
      <div className="min-h-0 shrink-0 overflow-auto" style={{ height: formHeight, maxHeight: dock ? '48%' : undefined }}>
      <ChangedSymbols symbols={symbols} selected={selected} onClose={onClose} />
      <form id={formId + "-form"} className="flex flex-col gap-3 p-4" onSubmit={(event) => { event.preventDefault(); void commit() }}>
        <label htmlFor={formId + "-message"} className="gs-nothing-section-label">Commit message</label>
        <textarea id={formId + "-message"} ref={messageRef} value={message} onChange={(event) => setMessage(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter' && (event.ctrlKey || event.metaKey)) { event.preventDefault(); void commit() } }}
          rows={3} placeholder="Commit message" aria-label="Commit message" className="gs-input" />
        {aiAvailable && (
          <div className="flex flex-col gap-2">
            <div className="flex items-center gap-2">
              <CodeStudioButton small variant="secondary" icon={Sparkles} loading={aiBusy} disabled={selected.size === 0} onClick={() => void draftMessage()}>Draft message with AI</CodeStudioButton>
              <span className="text-[11px] text-text-4">Summarises the selected changes · secrets are redacted</span>
            </div>
            <div className="flex flex-wrap items-center gap-2 text-[11.5px] text-text-3">
              <label htmlFor={formId + "-format"}>Message format</label>
              <select
                id={formId + "-format"}
                value={commitFormat.format}
                onChange={(event) => changeFormat({ format: event.target.value as CommitFormatPreference['format'] })}
                className="gs-input h-7 w-auto min-w-40 px-1.5 text-[11.5px]"
              >
                <option value="conventional">Conventional Commits</option>
                <option value="free">Free form</option>
                <option value="template">Template…</option>
              </select>
              <span className="text-text-4">Saved in this app; the draft stays editable.</span>
            </div>
            {commitFormat.format === 'template' && (
              <div className="flex flex-col gap-1">
                <textarea
                  aria-label="Commit message template"
                  value={commitFormat.template}
                  rows={2}
                  onChange={(event) => changeFormat({ template: event.target.value })}
                  onBlur={() => changeFormat({ template: normalizeCommitTemplate(commitFormat.template) })}
                  className="gs-input font-mono text-[11.5px]"
                />
                <span className="text-[10.5px] text-text-4"><code>{'{{summary}}'}</code> is the subject, <code>{'{{body}}'}</code> the optional body. A template without <code>{'{{summary}}'}</code> gets one.</span>
              </div>
            )}
          </div>
        )}
        <label className="flex items-center gap-2 text-[12px] text-text-3">
          <input type="checkbox" checked={checkFirst} onChange={(event) => { setCheckFirst(event.target.checked); savePrecommitPreference(event.target.checked) }} className="h-[14px] w-[14px] accent-[var(--color-accent)]" />
          Check for errors and lint warnings in these files before committing
        </label>
        {localReplaces.length > 0 && (
          <CodeStudioAlert tone="warning" icon={AlertTriangle}>
            Local replace in {[...new Set(localReplaces.map((entry) => entry.file))].join(', ')}: {localReplaces.map((entry) => `${entry.module} => ${entry.target}`).join(', ')}. Fine for a local commit, but pushing it breaks the build for everyone else; adOmnia will ask before any push.
          </CodeStudioAlert>
        )}
        {blocked && (
          <CodeStudioAlert tone="warning" icon={AlertTriangle}>
            <div className="flex flex-wrap items-center gap-2">
              <span>{blocked.errors} error{blocked.errors === 1 ? '' : 's'} and {blocked.warnings} warning{blocked.warnings === 1 ? '' : 's'} in {blocked.files.length} file{blocked.files.length === 1 ? '' : 's'} you are committing.</span>
              <span className="ml-auto flex gap-1.5">
                <CodeStudioButton small variant="ghost" onClick={() => { useCodeStudioLspStore.getState().showToolWindow('problems'); onClose() }}>Show Problems</CodeStudioButton>
                <CodeStudioButton small variant="secondary" onClick={() => void commit(true, pushAfterChecks)}>{pushAfterChecks ? 'Commit and push anyway' : 'Commit anyway'}</CodeStudioButton>
              </span>
            </div>
          </CodeStudioAlert>
        )}
        {error && <CodeStudioAlert icon={AlertCircle}>{error}</CodeStudioAlert>}
      </form>
      </div>
  </>
  if (dock) {
    const index = changes.findIndex(change => change.relativePath === focused)
    const show = (path: string) => { setFocused(path); setPreview(true); setStash(false) }
    const hide = () => setPreview(false)
    return <>
      <aside className="gs-review-dock gs-commit-dialog gs-nothing-dialog" aria-label="Commit changes">
        <div className="gs-review-bar">
          <button type="button" disabled={busy} onClick={onClose}>Files</button>
          <button type="button" aria-pressed={!stash} onClick={() => setStash(false)}>Commit {changes.length}</button>
          <button type="button" aria-pressed={stash} onClick={() => { setStashes(null); setStashError(''); setStash(true) }} disabled={stash}>Stash</button>
          <button type="button" className="ml-auto" title="Git history" aria-label="Git history" onClick={dock.showGit}><History size={15} /></button>
          <button type="button" title="Refresh changes" aria-label="Refresh changes" onClick={() => { setRevision(value => value + 1); void useCodeStudioVCSStore.getState().refreshStatus(sessionId) }}><RefreshCw size={14} /></button>
        </div>
        <div className="gs-review-summary"><span className="truncate">{status?.branch}</span><span>{selected.size} / {changes.length} selected</span></div>
        <div className="min-h-0 flex-1 overflow-auto p-1">
          {stash ? <div className="p-2 text-xs">
            {stashes?.map((item, i) => <p key={i} className="border-b border-border-1 py-2 break-words">{item}</p>)}
            {!stashes?.length && (stashes ? 'No stashes' : stashError || 'Loading…')}
          </div> : changes.length ? <CodeStudioCommitTree changes={changes} selected={selected} focused={focused} preview={show} resolve={onResolveConflicts}
            include={(paths, checked) => setSelected(current => {
              const next = new Set(current)
              for (const path of paths) { if (checked) next.add(path); else next.delete(path) }
              return next
            })} /> : <p className="p-3 text-xs text-text-3">No local changes</p>}
        </div>
        {!stash && controls}
        <div className="gs-review-bar border-t border-border-1">
          {stash ? <CodeStudioButton onClick={dock.showGit}>Open Git</CodeStudioButton> :
            <CodeStudioButton variant="primary" type="submit" form={formId + '-form'} loading={busy} disabled={!canCommit}>Commit</CodeStudioButton>}
          {!stash && <CodeStudioButton disabled={!canCommit} onClick={() => void commit(false, true)}>Commit and Push</CodeStudioButton>}
          <button type="button" disabled={busy} onClick={onClose}>Close</button>
        </div>
      </aside>
      {dock.target && preview && focused && index >= 0 && createPortal(
        <section className="gs-review-editor" aria-label="Commit diff">
          <CodeStudioEditorTabs documents={dock.documents} activeId={dock.activeId} onRequestClose={dock.onRequestClose} onSelectDocument={hide}
            previewTab={{kind: 'commit', active: true, label: 'Commit: ' + focused.split('/').pop(), onSelect: () => show(focused), onClose: hide}} />
          <div className="gs-review-bar">
            <button type="button" aria-label="Previous file" disabled={index === 0} onClick={() => show(changes[index - 1].relativePath)}><ChevronLeft size={15} /></button>
            <span>{index + 1} / {changes.length} files</span>
            <button type="button" aria-label="Next file" disabled={index === changes.length - 1} onClick={() => show(changes[index + 1].relativePath)}><ChevronRight size={15} /></button>
            <label className="ml-auto flex items-center gap-2"><input type="checkbox" checked={selected.has(focused)} disabled={changes[index].conflicted} onChange={() => toggle(focused)} />Include in commit</label>
          </div>
          <div className="min-h-0 flex-1"><Suspense fallback={null}><CodeStudioCommitDiff key={revision} sessionId={sessionId} relativePath={focused} /></Suspense></div>
        </section>, dock.target)}
    </>
  }

  return (
    <CodeStudioModal
      open={open}
      onClose={onClose}
      size="full"
      tall
      className="gs-nothing-dialog gs-commit-dialog !h-[min(90vh,920px)] !w-[min(1480px,95vw)]"
      divided
      flush
      icon={GitCommitHorizontal}
      title="Commit changes"
      ariaLabel="Commit changes"
      subtitle={<>Branch / <span className="gs-mono">{status?.branch ?? 'branch'}</span> · Local commit</>}
      footerStart={<>{selected.size} of {changes.length} file{changes.length === 1 ? '' : 's'} · <span className="gs-kbd">Ctrl</span><span className="gs-kbd">Enter</span> commits</>}
      footer={<>
        <CodeStudioButton variant="ghost" onClick={onClose}>Cancel</CodeStudioButton>
        <CodeStudioButton variant="primary" type="submit" form="code-studio-commit-form" loading={busy} disabled={!canCommit}>Commit</CodeStudioButton>
      </>}
    >
      <div className="gs-commit-workspace flex min-h-0 flex-1">
      <div className="gs-commit-sidebar flex shrink-0 flex-col border-r border-border-1">
      <div className="gs-nothing-section"><span>Changed files</span><span>{selected.size} / {changes.length}</span></div>
      <div className="min-h-0 flex-1 overflow-auto p-1.5">
        {changes.length === 0 && <p className="gs-list-empty">No local changes in this project.</p>}
        {changes.map((change) => (
          <div key={change.relativePath} role="button" tabIndex={0} aria-pressed={focused === change.relativePath} onClick={() => setFocused(change.relativePath)} onKeyDown={(event) => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); setFocused(change.relativePath) } }} title="Show the changes of this file"
            className={`gs-commit-file flex h-8 cursor-pointer items-center gap-2.5 px-2.5 ${focused === change.relativePath ? 'gs-commit-file-selected' : 'hover:bg-surface-2/60'} ${change.conflicted ? 'opacity-60' : ''}`}>
            <input type="checkbox" aria-label={`Include ${change.relativePath}`} checked={selected.has(change.relativePath)} disabled={change.conflicted} onClick={(event) => event.stopPropagation()} onChange={() => toggle(change.relativePath)} className="h-[15px] w-[15px] accent-[var(--color-accent)]" />
            <CodeStudioFileIcon name={change.relativePath.split('/').pop() ?? change.relativePath} relativePath={change.relativePath} />
            <span className="flex min-w-0 flex-1 items-baseline gap-2" title={change.relativePath}>
              <span className="shrink-0 truncate text-[12.5px] font-medium text-text-1">{change.relativePath.split('/').pop()}</span>
              <span className="min-w-0 truncate font-mono text-[11px] text-text-4">{change.relativePath.split('/').slice(0, -1).join('/')}</span>
            </span>
            {change.conflicted && onResolveConflicts
              ? <button type="button" onClick={(event) => { event.preventDefault(); onResolveConflicts() }} className="gs-badge h-[18px] text-[10.5px] text-danger underline-offset-2 hover:underline">conflict · resolve…</button>
              : <span title={change.conflicted ? 'conflict · resolve in Project Git' : describe(change.status)} className={`grid h-[18px] w-[18px] shrink-0 place-items-center rounded text-[10.5px] font-semibold ${change.untracked ? 'text-text-3' : change.conflicted ? 'text-danger' : STATUS_TONE[change.status.trim().charAt(0)] ?? 'text-accent'}`}>{change.untracked ? 'U' : change.conflicted ? '!' : change.status.trim().charAt(0) || 'M'}</span>}
          </div>
        ))}
      </div>
      {controls}
      </div>
      <div className="gs-commit-review min-w-0 flex-1">
        <Suspense fallback={null}><CodeStudioCommitDiff sessionId={sessionId} relativePath={focused} /></Suspense>
      </div>
      </div>
    </CodeStudioModal>
  )
}
