import { useEffect, useRef, useState } from 'react'
import { AlertCircle, FileCode2, Info, Loader2, PenLine } from 'lucide-react'
import { requestPrepareRename, requestRename, type GoIDEWorkspaceChange } from '@/lib/code-studio-lsp-api'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { changedLines, lineEndingChange, selectHunks, selectableHunks } from './codeStudioChangePreview'
import { applyCodeStudioWorkspaceChange } from './codeStudioWorkspaceEdits'
import { CodeStudioAlert, CodeStudioButton, CodeStudioModal } from './CodeStudioModal'
import { CodeStudioFileIcon } from './CodeStudioFileIcon'
import { withContentKeys } from '@/lib/contentKeys'

const IDENTIFIER = /^[\p{L}_][\p{L}\p{Nd}_]*$/u

function errorText(error: unknown): string {
  return error instanceof Error ? error.message : String(error)
}

/** Rename semantico: valida il simbolo con il language server, poi applica subito (un file) o mostra l'anteprima (più file). */
export function CodeStudioRenameDialog() {
  const request = useCodeStudioLspStore((state) => state.renameRequest)
  // The form is mounted per request, so its fields start clean without a reset effect.
  return request ? <RenameForm request={request} /> : null
}

type RenameRequest = NonNullable<ReturnType<typeof useCodeStudioLspStore.getState>['renameRequest']>

function RenameForm({ request }: { request: RenameRequest }) {
  const [name, setName] = useState('')
  const [original, setOriginal] = useState('')
  const [busy, setBusy] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const close = () => useCodeStudioLspStore.setState({ renameRequest: null })

  useEffect(() => {
    const prepare = requestPrepareRename(request.sessionId, request.documentId, request.line, request.column)
    prepare.then((target) => {
      setOriginal(target.placeholder)
      setName(target.placeholder)
      window.setTimeout(() => { inputRef.current?.focus(); inputRef.current?.select() }, 30)
    }).catch((reason: unknown) => setError(errorText(reason))).finally(() => setBusy(false))
    return () => { void prepare.cancel() }
  }, [request])

  const valid = IDENTIFIER.test(name) && name !== original

  const submit = async () => {
    if (!valid) return
    setBusy(true)
    setError(null)
    try {
      const change = await requestRename(request.sessionId, request.documentId, request.line, request.column, name)
      close()
      await applyCodeStudioWorkspaceChange(change)
    } catch (reason) {
      setError(errorText(reason))
    } finally {
      setBusy(false)
    }
  }

  return (
    <CodeStudioModal
      open
      onClose={close}
      top
      size="sm"
      icon={PenLine}
      title={<>Rename {original ? <code className="gs-mono text-[14px] text-accent">{original}</code> : 'symbol'}</>}
      ariaLabel="Rename symbol"
      subtitle="Semantic rename across packages. Changes stay unsaved until you save."
      footer={<>
        <CodeStudioButton variant="ghost" onClick={close}>Cancel</CodeStudioButton>
        <CodeStudioButton variant="primary" type="submit" form="code-studio-rename-form" loading={busy} disabled={!valid}>Rename</CodeStudioButton>
      </>}
    >
      <form id="code-studio-rename-form" className="flex flex-col gap-2" onSubmit={(event) => { event.preventDefault(); void submit() }}>
        <input ref={inputRef} value={name} readOnly={busy && !original} onChange={(event) => setName(event.target.value)} aria-label="New name" className="gs-input gs-mono" />
        {error ? <CodeStudioAlert icon={AlertCircle}>{error}</CodeStudioAlert> : name && !IDENTIFIER.test(name) ? <p className="gs-hint text-warning">Not a valid identifier.</p> : null}
      </form>
    </CodeStudioModal>
  )
}

/** Anteprima di una modifica su più file: nulla viene applicato finché l'utente non conferma. */
export function CodeStudioChangePreviewDialog() {
  const change = useCodeStudioLspStore((state) => state.pendingChange)
  // Keyed by the change content so a different preview starts with a clean selection.
  return change ? <ChangePreviewForm key={`${change.label}|${change.files.map((item) => item.uri).join('|')}`} change={change} /> : null
}

const NO_NOTES: readonly string[] = []

type PendingChange = NonNullable<ReturnType<typeof useCodeStudioLspStore.getState>['pendingChange']>

function ChangePreviewForm({ change }: { change: PendingChange }) {
  const [selected, setSelected] = useState(0)
  const [applying, setApplying] = useState(false)
  // Si tiene traccia di ciò che l'utente scarta: di default si applica tutto.
  const [skippedFiles, setSkippedFiles] = useState<ReadonlySet<string>>(new Set())
  const [skippedHunks, setSkippedHunks] = useState<Readonly<Record<string, ReadonlySet<number>>>>({})
  const writesFiles = useCodeStudioLspStore((state) => state.pendingChangeApply?.change === change)
  const notes = useCodeStudioLspStore((state) => (state.pendingChangeApply?.change === change ? state.pendingChangeApply.notes : undefined)) ?? NO_NOTES
  const applyRef = useRef<HTMLButtonElement>(null)
  const close = () => {
    const onCancel = useCodeStudioLspStore.getState().pendingChangeOnCancel
    useCodeStudioLspStore.setState({ pendingChange: null, pendingChangeOnCancel: null, pendingChangeApply: null })
    onCancel?.()
  }
  useEffect(() => {
    // Dopo il focus trap: Invio conferma subito l'anteprima.
    const timer = window.setTimeout(() => applyRef.current?.focus(), 30)
    return () => window.clearTimeout(timer)
  }, [])
  const file = change.files[selected]
  const endings = writesFiles && file ? lineEndingChange(file) : null
  const totalEdits = change.files.reduce((total, item) => total + item.edits.length, 0)
  const chosenFiles = change.files.flatMap((item) => {
    if (skippedFiles.has(item.uri)) return []
    const skipped = skippedHunks[item.uri]
    if (!skipped || skipped.size === 0) return [item]
    const keep = new Set(Array.from({ length: selectableHunks(item) }, (_unused, index) => index).filter((index) => !skipped.has(index)))
    const partial = selectHunks(item, keep)
    return partial ? [partial] : []
  })
  const partialSelection = chosenFiles.length !== change.files.length || chosenFiles.some((item, index) => item !== change.files[index])
  const toggleFile = (uri: string) => setSkippedFiles((current) => {
    const next = new Set(current)
    if (!next.delete(uri)) next.add(uri)
    return next
  })
  const toggleHunk = (uri: string, hunk: number) => setSkippedHunks((current) => {
    const next = new Set(current[uri] ?? [])
    if (!next.delete(hunk)) next.add(hunk)
    return { ...current, [uri]: next }
  })

  const apply = async (value: GoIDEWorkspaceChange) => {
    setApplying(true)
    const custom = useCodeStudioLspStore.getState().pendingChangeApply
    useCodeStudioLspStore.setState({ pendingChange: null, pendingChangeOnCancel: null, pendingChangeApply: null })
    if (custom?.change === change) await custom.apply()
    else await applyCodeStudioWorkspaceChange(value, true)
    setApplying(false)
  }

  return (
    <CodeStudioModal
      open
      onClose={close}
      size="xl"
      tall
      divided
      flush
      icon={FileCode2}
      title={change.label || 'Refactoring preview'}
      subtitle={`${totalEdits} change${totalEdits === 1 ? '' : 's'} in ${change.files.length} file${change.files.length === 1 ? '' : 's'}`}
      footerStart={writesFiles ? 'Every change is written to the saved files. Local History keeps the previous versions when it can.' : change.files.some((item) => item.renamedTo) ? 'Renamed files are moved on disk now; the text changes stay unsaved: use Save All to finish.' : change.files.some((item) => item.created) ? 'New files are created on disk; the others are updated in the editor, unsaved.' : 'Files are updated in the editor as unsaved changes: review, then Save All.'}
      footer={<>
        <CodeStudioButton variant="ghost" onClick={close}>Cancel</CodeStudioButton>
        <button ref={applyRef} type="button" disabled={applying || chosenFiles.length === 0} onClick={() => void apply({ ...change, files: chosenFiles })} className="gs-btn gs-btn-primary">{applying && <Loader2 size={14} className="animate-spin" />} {partialSelection ? `Apply selected (${chosenFiles.length} file${chosenFiles.length === 1 ? '' : 's'})` : writesFiles ? 'Fix files' : 'Apply changes'}</button>
      </>}
    >
      {notes.length > 0 && (
        <div className="max-h-28 shrink-0 overflow-auto border-b border-border-1 p-2">
          <CodeStudioAlert tone="info" icon={Info}>
            {notes.map((note) => <p key={note} className="break-words">{note}</p>)}
          </CodeStudioAlert>
        </div>
      )}
      <div className="flex min-h-0 flex-1">
        <div role="listbox" aria-label="Changed files" className="w-72 shrink-0 overflow-auto border-r border-border-1 p-1.5">
          {change.files.map((item, index) => (
            <div key={item.uri} role="option" aria-selected={index === selected} tabIndex={0} onClick={() => setSelected(index)} onKeyDown={(event) => { if (!writesFiles && event.key === ' ' && event.target === event.currentTarget) { event.preventDefault(); toggleFile(item.uri) } }} className={`flex h-9 w-full cursor-pointer items-center gap-2 rounded-lg px-2.5 text-left text-[12.5px] ${index === selected ? 'bg-accent/15 text-text-1' : 'text-text-2 hover:bg-surface-2/60'} ${skippedFiles.has(item.uri) ? 'opacity-50' : ''}`}>
              {!writesFiles && <input type="checkbox" checked={!skippedFiles.has(item.uri)} onClick={(event) => event.stopPropagation()} onChange={() => toggleFile(item.uri)} aria-label={`Apply ${item.relativePath}`} title="Apply this file" className="shrink-0 accent-[var(--color-accent)]" />}
              <CodeStudioFileIcon name={item.relativePath.split('/').pop() ?? item.relativePath} relativePath={item.relativePath} />
              <span className="min-w-0 flex-1 truncate" title={item.renamedTo ? `${item.relativePath} → ${item.renamedTo}` : item.relativePath}>{item.renamedTo ? `${item.relativePath.split('/').pop()} → ${item.renamedTo.split('/').pop()}` : <>{item.relativePath.split('/').pop()} <span className="text-[11px] text-text-4">{item.relativePath.split('/').slice(0, -1).join('/')}</span></>}</span>
              {item.renamedTo && <span className="gs-badge h-[18px] text-[10.5px] text-accent">renamed</span>}
              {item.created && <span className="gs-badge h-[18px] text-[10.5px] text-success">new</span>}
              <span className="gs-badge h-[18px] text-[10.5px]">{item.edits.length}</span>
            </div>
          ))}
        </div>
        <div className="gs-mono min-w-0 flex-1 overflow-auto bg-surface-0 p-3 text-[11.5px] leading-5">
          {endings && <p className="gs-hint mb-2">{endings}</p>}
          {file && withContentKeys(changedLines(file), (row) => `${row.kind}-${row.line}`).map(({ key, item: { line, text, hunkStart, kind, hunk } }, index, rows) => {
            const hunkSkipped = skippedFiles.has(file.uri) || (skippedHunks[file.uri]?.has(hunk) ?? false)
            const selectable = !writesFiles && selectableHunks(file) > 1
            const firstOfHunk = index === 0 || rows[index - 1].item.hunk !== hunk
            return (
            <div key={key} className={hunkSkipped ? 'opacity-40' : ''}>
            {firstOfHunk && selectable && (
              <label className={`flex items-center gap-2 px-1.5 pb-0.5 text-[10.5px] text-text-3 ${hunkStart || index > 0 ? 'mt-2' : ''}`}>
                <input type="checkbox" checked={!hunkSkipped} disabled={skippedFiles.has(file.uri)} onChange={() => toggleHunk(file.uri, hunk)} className="accent-[var(--color-accent)]" />
                Apply this change
              </label>
            )}
            <div className={`flex gap-3 rounded-sm border-l-2 px-1.5 ${kind === 'removed' ? 'border-danger/60 bg-danger/5' : 'border-success/60 bg-success/5'} ${hunkStart && !(firstOfHunk && selectable) ? 'mt-2' : ''}`}>
              <span className="w-10 shrink-0 select-none text-right text-text-4">{line}</span>
              <span className={`w-2 shrink-0 select-none ${kind === 'removed' ? 'text-danger' : 'text-success'}`}>{kind === 'removed' ? '−' : '+'}</span>
              <span className={`min-w-0 flex-1 whitespace-pre-wrap break-all ${kind === 'removed' ? 'text-text-3 line-through decoration-danger/40' : 'text-text-1'}`}>{text || ' '}</span>
            </div>
            </div>
            )
          })}
        </div>
      </div>
    </CodeStudioModal>
  )
}
