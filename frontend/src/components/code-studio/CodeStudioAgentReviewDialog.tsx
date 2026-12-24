import { localSessions } from '@/lib/code-studio/remoteSession'
import { useMemo, useState } from 'react'
import { Check, Columns2, FileDiff, FileText, Loader2, Rows2, Undo2 } from 'lucide-react'
import { CodeStudioModal } from './CodeStudioModal'
import { confirm } from '@/lib/confirmDialog'
import { openGoIDEDocument, type AgentReviewFile } from '@/lib/code-studio-api'
import { requestDocumentSymbols } from '@/lib/code-studio-lsp-api'
import { agentReviewHunks, agentReviewSplitRows, agentReviewStats, selectedReviewHunks, reviewFunctions, type ReviewFunctionSymbol, type AgentReviewLine } from '@/lib/code-studio/agentReview'
import type { AgentReviewComment, AgentTask } from '@/lib/agent-task-api'
import { nextSelection, ReviewCommentComposer, TaskReviewPanel, useReviewTask, type ReviewSelection } from './CodeStudioAgentReviewComments'
import { useAgentReviewStore, pendingAgentFiles } from '@/stores/codeStudioAgentReview'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { samePath } from '@/lib/code-studio/projectUnits'


const STATUS_LABEL: Record<string, { letter: string; title: string; className: string }> = {
  added: { letter: 'A', title: 'Created by the agent', className: 'text-success' },
  modified: { letter: 'M', title: 'Modified by the agent', className: 'text-warning' },
  deleted: { letter: 'D', title: 'Deleted by the agent', className: 'text-danger' },
  renamed: { letter: 'R', title: 'Moved by the agent, content unchanged', className: 'text-accent' },
}

/** Righe di un file nuovo o eliminato: un solo blocco, si decide sull'intero file. */
function wholeFileLines(file: AgentReviewFile): AgentReviewLine[] {
  const added = file.status === 'added'
  const text = added ? file.current : file.baseline
  const lines = text.replace(/\r\n/g, '\n').replace(/\n$/, '').split('\n')
  return lines.map((line, index) => added
    ? { kind: 'added', text: line, newNumber: index + 1 }
    : { kind: 'removed', text: line, oldNumber: index + 1 })
}

/** Line picking for review comments: absent when the reviewed folder has no agent task. */
interface LinePicker {
  selection: ReviewSelection | null
  pick: (side: 'new' | 'old', line: number, extend: boolean) => void
}

const lineTone = (line: AgentReviewLine) => line.kind === 'added' ? 'bg-success/10' : line.kind === 'removed' ? 'bg-danger/10' : ''
const lineSign = (line: AgentReviewLine) => line.kind === 'added' ? '+' : line.kind === 'removed' ? '−' : ' '
const lineKey = (line: AgentReviewLine) => `${line.kind}:${line.oldNumber ?? ''}:${line.newNumber ?? ''}`

function LineNumber({ side, number, picker }: { side: 'new' | 'old'; number?: number; picker?: LinePicker }) {
  if (number === undefined) return <span className="w-10 shrink-0 select-none pr-2" />
  if (!picker) return <span className="w-10 shrink-0 select-none pr-2 text-right text-text-4">{number}</span>
  const selected = picker.selection?.side === side && number >= picker.selection.start && number <= picker.selection.end
  return <button type="button" title={`Select line ${number}${side === 'old' ? ' (before the agent)' : ''}`} aria-pressed={selected}
    aria-label={`Select line ${number} ${side === 'old' ? 'before' : 'after'} the agent`}
    className={`w-10 shrink-0 select-none pr-2 text-right hover:text-accent focus-visible:outline-1 focus-visible:outline-accent ${selected ? 'bg-accent/25 text-accent' : 'text-text-4'}`}
    onClick={(event) => picker.pick(side, number, event.shiftKey)}>{number}</button>
}

function DiffLines({ lines, picker }: { lines: AgentReviewLine[]; picker?: LinePicker }) {
  return (
    <div className="font-mono text-[11px] leading-[18px]">
      {lines.map((line) => (
        <div key={lineKey(line)} className={`flex whitespace-pre ${lineTone(line)}`}>
          <LineNumber side="old" number={line.kind === 'added' ? undefined : line.oldNumber} picker={line.kind === 'removed' ? picker : undefined} />
          <LineNumber side="new" number={line.newNumber} picker={picker} />
          <span className={`w-4 shrink-0 select-none ${line.kind === 'added' ? 'text-success' : line.kind === 'removed' ? 'text-danger' : 'text-text-4'}`}>{lineSign(line)}</span>
          <span className="text-text-1">{line.text || ' '}</span>
        </div>
      ))}
    </div>
  )
}

function SplitSide({ line, side, picker }: { line?: AgentReviewLine; side: 'new' | 'old'; picker?: LinePicker }) {
  if (!line) return <div className="flex min-w-0 flex-1 bg-surface-2/40" />
  const number = side === 'old' ? line.oldNumber : line.newNumber
  const changed = side === 'old' ? line.kind === 'removed' : line.kind === 'added'
  return <div className={`flex min-w-0 flex-1 overflow-hidden whitespace-pre ${changed ? lineTone(line) : ''}`}>
    <LineNumber side={side} number={number} picker={side === 'new' || line.kind === 'removed' ? picker : undefined} />
    <span className="truncate text-text-1">{line.text || ' '}</span>
  </div>
}

/** Side-by-side diff: before the agent on the left, the agent version on the right. */
function SplitLines({ lines, picker }: { lines: AgentReviewLine[]; picker?: LinePicker }) {
  const rows = useMemo(() => agentReviewSplitRows(lines), [lines])
  return (
    <div className="font-mono text-[11px] leading-[18px]">
      {rows.map((row, index) => (
        <div key={`${row.left ? lineKey(row.left) : ''}|${row.right ? lineKey(row.right) : ''}|${index}`} className="flex divide-x divide-border-1">
          <SplitSide line={row.left} side="old" picker={picker} />
          <SplitSide line={row.right} side="new" picker={picker} />
        </div>
      ))}
    </div>
  )
}

function FileRow({ file, selected, onSelect }: { file: AgentReviewFile; selected: boolean; onSelect: () => void }) {
  const status = STATUS_LABEL[file.status] ?? STATUS_LABEL.modified
  const { reviewable, status: fileStatus, baseline, current } = file
  const stats = useMemo(() => (reviewable && fileStatus === 'modified' ? agentReviewStats(baseline, current) : null), [reviewable, fileStatus, baseline, current])
  const slash = file.path.lastIndexOf('/')
  return (
    <button type="button" onClick={onSelect} aria-current={selected} title={`${file.path} · ${status.title}`}
      className={`flex w-full items-center gap-2 rounded px-2 py-1.5 text-left text-[12px] ${selected ? 'bg-accent/15 text-text-1' : 'text-text-2 hover:bg-surface-3'}`}>
      <span className={`w-3 shrink-0 font-mono font-semibold ${status.className}`} aria-label={status.title}>{status.letter}</span>
      <span className="min-w-0 flex-1 truncate">
        {file.path.slice(slash + 1)}
        {slash > 0 && <span className="ml-1.5 text-[10px] text-text-4">{file.path.slice(0, slash)}</span>}
        {file.from && <span className="ml-1.5 text-[10px] text-text-4">← {file.from}</span>}
      </span>
      {stats && <span className="shrink-0 font-mono text-[10px]"><span className="text-success">+{stats.added}</span> <span className="text-danger">−{stats.removed}</span></span>}
    </button>
  )
}

function FileReview({ root, file, busy, task, split, selection, setSelection }: {
  root: string
  file: AgentReviewFile
  busy: boolean
  task?: AgentTask
  split: boolean
  selection: ReviewSelection | null
  setSelection: (selection: ReviewSelection | null) => void
}) {
  const store = useAgentReviewStore((state) => state)
  const [functionState, setFunctionState] = useState<{ path: string; current: string; items: ReviewFunctionSymbol[] } | null>(null)
  const [functionError, setFunctionError] = useState('')
  const [loadingFunctions, setLoadingFunctions] = useState(false)
  const picker: LinePicker | undefined = file.reviewable && file.status !== 'renamed'
    ? { selection: selection?.path === file.path ? selection : null, pick: (side, line, extend) => setSelection(nextSelection(selection, file.path, side, line, extend)) }
    : undefined
  const Lines = split && file.status === 'modified' ? SplitLines : DiffLines
  // Scrivere su disco sotto un buffer non salvato farebbe perdere o confondere il lavoro nell'editor.
  const unsaved = useCodeStudioStore((state) => {
    const session = localSessions(state.sessions).find((item) => samePath(item.project.realPath, root) || samePath(item.project.rootPath, root))
    return !!session && state.documents.some((item) => item.dirty && item.document.sessionId === session.id && item.document.relativePath === file.path)
  })
  const writeBlocked = busy || unsaved
  const unsavedReason = unsaved ? 'Save or discard the unsaved changes of this file in the editor first' : undefined
  const { reviewable, status: fileStatus, baseline, current } = file
  const hunks = useMemo(() => (reviewable && fileStatus === 'modified' ? agentReviewHunks(baseline, current) : []), [reviewable, fileStatus, baseline, current])
  const canOpen = file.status !== 'deleted'
  const activeSelection = selection?.path === file.path ? selection : null
  const selectedCount = activeSelection ? selectedReviewHunks(baseline, current, activeSelection).length : 0
  const functions = functionState?.path === file.path && functionState.current === current ? functionState.items : []
  const loadFunctions = async () => {
    setFunctionError('')
    setLoadingFunctions(true)
    try {
      const session = localSessions(useCodeStudioStore.getState().sessions).find(item => samePath(item.project.realPath, root) || samePath(item.project.rootPath, root))
      if (!session) throw new Error('Open this project in Code Studio to load its functions')
      const opened = await openGoIDEDocument(session.id, file.path)
      if (opened.content !== current) throw new Error('The file changed. Refresh the review before selecting functions')
      const result = await requestDocumentSymbols(session.id, opened.document.id)
      const items = reviewFunctions(result.symbols)
      setFunctionState({ path: file.path, current, items })
      if (!items.length) setFunctionError('No functions returned by the language server. Select changed lines instead.')
    } catch (error) {
      setFunctionError(error instanceof Error ? error.message : String(error))
    } finally { setLoadingFunctions(false) }
  }
  const decideSelection = async (accept: boolean) => {
    if (!activeSelection || !selectedCount) return
    await store.decideSelection(root, file, activeSelection, accept)
    setSelection(null)
  }


  const rejectFile = async () => {
    const what = file.status === 'added' ? `Delete ${file.path}, created by the agent?` : file.status === 'renamed' ? `Move ${file.path} back to ${file.from}?` : `Restore ${file.path} as it was before the agent?`
    if (await confirm({ title: 'Reject changes', message: what, confirmLabel: 'Reject', variant: 'danger' })) await store.rejectFile(root, file)
  }

  let body
  if (!file.reviewable) {
    body = <p className="p-4 text-[12px] text-text-3">This file is binary or larger than 1 MB, so its changes cannot be shown. Accept keeps it as it is; to undo it use Git or Local History.</p>
  } else if (file.status === 'renamed') {
    body = <p className="p-4 text-[12px] text-text-3">Moved from <span className="font-mono">{file.from}</span>. The content is unchanged.</p>
  } else if (file.status !== 'modified') {
    body = <DiffLines lines={wholeFileLines(file)} picker={picker} />
  } else if (hunks.length === 0) {
    body = <p className="p-4 text-[12px] text-text-3">Only line endings or the final newline changed.</p>
  } else {
    body = hunks.map(({ hunk, lines }) => (
      <section key={`${hunk.oldStart}-${hunk.newStart}`} className="border-b border-border-1" aria-label={`Change at line ${hunk.newStart}`}>
        <header className="sticky top-0 z-[1] flex items-center gap-2 bg-surface-2 px-3 py-1 text-[11px] text-text-3">
          <span className="font-mono">@@ {hunk.oldStart},{Math.max(0, hunk.oldEnd - hunk.oldStart + 1)} → {hunk.newStart},{Math.max(0, hunk.newEnd - hunk.newStart + 1)}</span>
          <span className="flex-1" />
          <button type="button" disabled={writeBlocked} title={unsavedReason} onClick={() => void store.rejectHunk(root, file, hunk)} className="gs-btn gs-btn-secondary gs-btn-sm"><Undo2 size={12} />Reject</button>
          <button type="button" disabled={busy} onClick={() => void store.acceptHunk(root, file, hunk)} className="gs-btn gs-btn-primary gs-btn-sm"><Check size={12} />Accept</button>
        </header>
        <Lines lines={lines} picker={picker} />
      </section>
    ))
  }

  return (
    <div className="flex min-h-0 min-w-0 flex-1 flex-col">
      <header className="flex items-center gap-2 border-b border-border-1 px-3 py-2">
        <FileText size={14} className="shrink-0 text-text-3" />
        <span className="min-w-0 flex-1 truncate text-[12px] font-medium text-text-1" title={file.path}>{file.path}</span>
        {file.agent && <span className="shrink-0 text-[10px] text-text-4">{file.agent}</span>}
        <button type="button" disabled={!canOpen} onClick={() => { store.close(); void useCodeStudioStore.getState().openDocument(file.path) }} className="gs-btn gs-btn-ghost gs-btn-sm" title={canOpen ? 'Open in the editor' : 'The file was deleted'}>Open</button>
        {unsaved && <span className="shrink-0 text-[10px] text-warning">Unsaved in the editor</span>}
        <button type="button" disabled={writeBlocked} title={unsavedReason} onClick={() => void rejectFile()} className="gs-btn gs-btn-secondary gs-btn-sm"><Undo2 size={12} />Reject file</button>
        <button type="button" disabled={busy} onClick={() => void store.acceptFile(root, file)} className="gs-btn gs-btn-primary gs-btn-sm"><Check size={12} />Accept file</button>
      </header>
      {reviewable && fileStatus !== 'renamed' && <div className="flex flex-wrap items-center gap-2 border-b border-border-1 px-3 py-2 text-[11px]">
        <span className="text-text-3">Select a line number; Shift+click selects a range.</span>
        <button type="button" className="gs-btn gs-btn-secondary gs-btn-sm" disabled={busy || loadingFunctions || unsaved || fileStatus === 'deleted'} onClick={() => void loadFunctions()}>{loadingFunctions ? 'Loading functions…' : 'Load functions'}</button>
        {functions.length > 0 && <select aria-label="Select function to review" className="gs-input max-w-64" value="" onChange={event => {
          const symbol = functions[Number(event.target.value)]
          if (symbol) setSelection({ path: file.path, side: 'new', start: symbol.range.startLine, end: symbol.range.endLine })
        }}>
          <option value="">Select function…</option>
          {functions.map((symbol, index) => <option key={`${symbol.name}:${symbol.range.startLine}`} value={index}>{symbol.name} · {symbol.range.startLine}–{symbol.range.endLine}</option>)}
        </select>}
        {activeSelection && <>
          <span className="text-text-2">{activeSelection.side === 'old' ? 'Before' : 'After'}: {activeSelection.start}–{activeSelection.end}</span>
          <button type="button" className="gs-btn gs-btn-secondary gs-btn-sm" disabled={writeBlocked || !selectedCount} title={unsavedReason} onClick={() => void decideSelection(false)}>Reject selection</button>
          <button type="button" className="gs-btn gs-btn-primary gs-btn-sm" disabled={writeBlocked || !selectedCount} title={unsavedReason} onClick={() => void decideSelection(true)}>Accept selection</button>
          <button type="button" className="gs-btn gs-btn-ghost gs-btn-sm" onClick={() => setSelection(null)}>Clear selection</button>
        </>}
        {functionError && <p role="status" className="w-full text-text-3">{functionError}</p>}
      </div>}
      <div className="min-h-0 flex-1 overflow-auto bg-surface-0">
        {task && selection?.path === file.path && <ReviewCommentComposer key={`${selection.side}:${selection.start}`} task={task} file={file} selection={selection} onDone={() => setSelection(null)} />}
        {body}
      </div>
    </div>
  )
}

/** Revisione delle modifiche fatte da milk o Claude Code: accetta o rifiuta per blocco, per file o tutto. */
export function CodeStudioAgentReviewDialog() {
  const root = useAgentReviewStore((state) => state.dialogRoot)
  const files = useAgentReviewStore((state) => pendingAgentFiles(state, root ?? ''))
  const notice = useAgentReviewStore((state) => (root ? state.reviews[root]?.notice : undefined))
  const busy = useAgentReviewStore((state) => state.busy)
  const error = useAgentReviewStore((state) => state.error)
  const [selectedPath, setSelectedPath] = useState<string | null>(null)
  const [split, setSplit] = useState(false)
  const [lineSelection, setLineSelection] = useState<ReviewSelection | null>(null)
  const store = useAgentReviewStore((state) => state)
  const task = useReviewTask(root ?? '')
  const openComment = (comment: AgentReviewComment) => {
    setSelectedPath(comment.path)
    setLineSelection(null)
  }

  const selected = files.find((file) => file.path === selectedPath) ?? files[0] ?? null

  if (!root) return null

  const rejectAll = async () => {
    const created = files.filter((file) => file.status === 'added').length
    const ok = await confirm({
      title: 'Reject all agent changes',
      message: `Restore ${files.length} file${files.length === 1 ? '' : 's'} as they were before the agent${created ? ` and delete the ${created} it created` : ''}?`,
      confirmLabel: 'Reject all',
      variant: 'danger',
    })
    if (ok) await store.rejectAll(root)
  }

  return (
    <CodeStudioModal
      open
      onClose={store.close}
      title="Review agent changes"
      subtitle={files.length ? `${files.length} file${files.length === 1 ? '' : 's'} changed by the agent and not reviewed yet` : 'Nothing left to review'}
      icon={FileDiff}
      size="full"
      tall
      divided
      flush
      actions={<>
        {busy && <Loader2 size={14} className="animate-spin text-text-3" aria-label="Working" />}
        <button type="button" className="gs-btn gs-btn-ghost gs-btn-sm" aria-pressed={split} title={split ? 'Show the unified diff' : 'Show the diff side by side'} onClick={() => setSplit(!split)}>{split ? <Rows2 size={13} /> : <Columns2 size={13} />}{split ? 'Unified' : 'Side by side'}</button>
      </>}
      footerStart={(error || notice) && <span role="alert" className={`text-[11px] ${error ? 'text-danger' : 'text-warning'}`}>{error || notice}</span>}
      footer={files.length > 0 && (
        <>
          <button type="button" disabled={busy} onClick={() => void rejectAll()} className="gs-btn gs-btn-secondary"><Undo2 size={13} />Reject all</button>
          <button type="button" disabled={busy} onClick={() => void store.acceptAll(root)} className="gs-btn gs-btn-primary"><Check size={13} />Accept all</button>
        </>
      )}
    >
      {files.length === 0 ? (
        <div className="grid h-full place-items-center p-8 text-center text-[12px] text-text-3">
          <div>
            <Check size={28} className="mx-auto mb-2 text-success" />
            <p>Every change made by the agent has been reviewed.</p>
          </div>
        </div>
      ) : (
        <div className="flex h-full min-h-0">
          <nav aria-label="Changed files" className="flex w-72 shrink-0 flex-col overflow-auto border-r border-border-1 p-2">
            <div className="min-h-0 flex-1">
              {files.map((file) => <FileRow key={file.path} file={file} selected={file.path === selected?.path} onSelect={() => setSelectedPath(file.path)} />)}
            </div>
            {task && <TaskReviewPanel task={task} onOpenComment={openComment} />}
          </nav>
          {selected && <FileReview root={root} file={selected} busy={busy} task={task} split={split} selection={lineSelection} setSelection={setLineSelection} />}
        </div>
      )}
    </CodeStudioModal>
  )
}
