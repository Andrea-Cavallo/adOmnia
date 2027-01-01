import { useEffect, useState } from 'react'
import { DiffEditor, type MonacoDiffEditor } from '@monaco-editor/react'
import { AlertCircle, GitCommitHorizontal } from 'lucide-react'
import { getGoIDEFileAtRevision, getGoIDEFileHistory, getGoIDELineHistory, type GoIDEVCSCommit } from '@/lib/code-studio-vcs-api'
import { activeCodeStudioEditor } from './codeStudioEditorRegistry'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { beforeCodeStudioMount, useCodeStudioEditorTheme } from './CodeStudioCodeEditor'
import { CodeStudioAlert, CodeStudioButton, CodeStudioModal } from './CodeStudioModal'

interface CodeStudioGitHistoryDialogProps {
  document: GoIDEEditorDocument | null
  open: boolean
  /** Solo i commit che hanno toccato le righe selezionate nell'editor (git log -L). */
  lines?: boolean
  /** Righe (1-based) in HEAD di cui mostrare i commit: vincono sulla selezione. */
  range?: { start: number; end: number }
  /** Riga nell'editor attuale a cui si apre il confronto; senza, l'inizio della selezione. */
  line?: number
  onClose: () => void
}

/** Righe selezionate nell'editor attivo (1-based); senza selezione, la riga del cursore. */
function selectedLines(): { start: number; end: number } | null {
  const selection = activeCodeStudioEditor()?.getSelection()
  if (!selection) return null
  // Una selezione che finisce a colonna 1 non include davvero l'ultima riga.
  const end = selection.endColumn === 1 && selection.endLineNumber > selection.startLineNumber ? selection.endLineNumber - 1 : selection.endLineNumber
  return { start: selection.startLineNumber, end }
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

/** Cronologia Git del file: ogni commit si confronta con l'editor attuale (anche con modifiche non salvate). */
export function CodeStudioGitHistoryDialog({ document, open, lines = false, range: givenRange, line, onClose }: CodeStudioGitHistoryDialogProps) {
  const theme = useCodeStudioEditorTheme()
  const [commits, setCommits] = useState<GoIDEVCSCommit[]>([])
  const [selected, setSelected] = useState<string | null>(null)
  const [content, setContent] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const sessionId = document?.document.sessionId ?? ''
  const relativePath = document?.document.relativePath ?? ''

  // Il range di righe e' catturato all'apertura (lo stato dell'editor cambia dopo).
  const [lineRange, setLineRange] = useState<{ start: number; end: number } | null>(null)
  const requestKey = open && document ? `${sessionId}|${relativePath}|${givenRange ? `${givenRange.start}-${givenRange.end}` : lines}` : ''
  const [prevRequestKey, setPrevRequestKey] = useState('')
  if (prevRequestKey !== requestKey) {
    setPrevRequestKey(requestKey)
    setError(null)
    setContent(null)
    setCommits([])
    setLineRange(requestKey ? givenRange ?? (lines ? selectedLines() : null) : null)
  }
  const range = lineRange

  useEffect(() => {
    if (!requestKey) return
    const history = range ? getGoIDELineHistory(sessionId, relativePath, range.start, range.end) : getGoIDEFileHistory(sessionId, relativePath)
    history
      .then((items) => { setCommits(items); setSelected(items[0]?.fullHash ?? null) })
      .catch((reason: unknown) => setError(errorMessage(reason)))
  }, [requestKey, range, relativePath, sessionId])

  useEffect(() => {
    if (!open || !selected) return
    getGoIDEFileAtRevision(sessionId, relativePath, selected).then(setContent).catch((reason: unknown) => setError(errorMessage(reason)))
  }, [open, relativePath, selected, sessionId])

  // Le righe allineate tra i due lati arrivano con il confronto, e spostano quelle sotto.
  const revealLine = line ?? (givenRange ? undefined : range?.start)
  const reveal = (diff: MonacoDiffEditor) => {
    if (!revealLine) return
    const show = () => diff.getModifiedEditor().revealLineNearTop(revealLine, 1)
    show()
    diff.onDidUpdateDiff(show)
  }

  if (!open || !document) return null
  const lineNote = givenRange ? ' · line numbers refer to HEAD' : range && document.dirty ? ' · line numbers refer to the saved file' : ''

  return (
    <CodeStudioModal
      open={open}
      onClose={onClose}
      size="full"
      tall
      divided
      flush
      icon={GitCommitHorizontal}
      title={givenRange ? 'Git history for function' : range ? 'Git history for selection' : 'Git history'}
      subtitle={<span className="gs-mono">{relativePath}{range ? `:${range.start}${range.end > range.start ? `-${range.end}` : ''}` : ''}{lineNote}</span>}
      footerStart="Left: selected commit · Right: current editor"
      footer={<CodeStudioButton variant="ghost" onClick={onClose}>Close</CodeStudioButton>}
    >
      <div className="flex min-h-0 flex-1">
        <div role="listbox" aria-label="Commits" className="w-80 shrink-0 overflow-auto border-r border-border-1 p-1.5">
          {commits.length === 0 && !error && <p className="gs-list-empty">{range ? 'No commits changed these lines yet.' : 'This file has no commits yet.'}</p>}
          {commits.map((commit) => (
            <button key={commit.fullHash} type="button" role="option" aria-selected={commit.fullHash === selected} onClick={() => setSelected(commit.fullHash)}
              className={`flex w-full flex-col items-start gap-0.5 rounded-lg px-3 py-2 text-left ${commit.fullHash === selected ? 'bg-accent/15 text-text-1' : 'text-text-2 hover:bg-surface-2/60'}`}>
              <span className="w-full truncate text-[12.5px] font-medium">{commit.message}</span>
              <span className="text-[11.5px] text-text-4"><span className="gs-mono text-[11px]">{commit.hash}</span> · {commit.author} · {commit.date}</span>
            </button>
          ))}
        </div>
        <div className="flex min-w-0 flex-1 flex-col">
          {error && <div className="p-4"><CodeStudioAlert icon={AlertCircle}>{error}</CodeStudioAlert></div>}
          {content !== null && (
            <DiffEditor original={content} modified={document.buffer} language={document.document.language} theme={theme} beforeMount={beforeCodeStudioMount} onMount={reveal}
              originalModelPath={`inmemory://git-history/revision/${relativePath}`} modifiedModelPath={`inmemory://git-history/current/${relativePath}`}
              keepCurrentOriginalModel keepCurrentModifiedModel
              options={{ automaticLayout: true, renderSideBySide: true, readOnly: true, minimap: { enabled: false }, fontSize: 12.5 }} />
          )}
        </div>
      </div>
    </CodeStudioModal>
  )
}
