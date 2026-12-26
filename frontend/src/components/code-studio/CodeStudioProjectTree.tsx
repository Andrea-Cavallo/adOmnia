import { isRemoteSessionId, sessionStorageKey } from '@/lib/code-studio/remoteSession'
import { useOriginTreeReveal } from './codeStudioOriginTree'
import { goModules } from '@/lib/code-studio/goProject'
import { projectProfile } from '@/lib/code-studio/projectProfile'
import { unitBadges } from '@/lib/code-studio/projectUnits'
import { activeDirectoryOf, isActiveDirectoryTrail } from '@/lib/code-studio/activeDirectory'
import { IDE_LANGUAGE_NAMES } from '@/components/ide/languages'
import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState, memo } from 'react'
import { Eye, EyeOff, Loader2, Minus, Pin, Play, RefreshCw, Square } from 'lucide-react'
import { CodeStudioExplorerToolbar } from './CodeStudioExplorerToolbar'
import { CodeStudioProjectNavigation } from './CodeStudioProjectNavigation'
import { CodeStudioFolderIcon } from './CodeStudioFolderIcon'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { CodeStudioFileIcon } from './CodeStudioFileIcon'
import type { GoIDEFileEntry, GoIDESession } from '@/lib/code-studio-api'
import { isJavaOsgiProject } from '@/lib/code-studio-api'
import { openJavaOsgi, openJavaOsgiImport, runOsgiBuild, runOsgiFramework } from './CodeStudioJavaOsgi'
import { installPythonDependenciesForManifest } from './codeStudioPythonInstall'
import { isComposeFile, runCompose, runningComposeUps, runningUnitExecutions, runUnitFromTree, startUnit, stopUnitRuns } from './codeStudioUnitRun'
import { ContextMenu } from '@/components/ui/ContextMenu'
import { buildTreeMarks, sameTreeMark, type CodeStudioTreeMark } from './codeStudioTreeMarks'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'
import { useCodeStudioTestsStore } from '@/stores/codeStudioTests'
import { openPemInPowerTools, openEnterpriseFile, sendFileToApiWorkspace } from './codeStudioFileHandoffs'
import { createGitignore, deletePathWithConfirm, parentOf, revealPath, type GitignoreTemplate } from './codeStudioFileActions'
import { decompileJarInTree } from './codeStudioJavaDecompile'
import { CodeStudioModal } from './CodeStudioModal'
import { buildTreeMenu, treeKeyAction } from './codeStudioTreeMenu'
import { openHtmlWithLivePreview } from './codeStudioPreviewCommands'
import { copyReference, findInFiles, findInFolder, moveTreePath, openInSplit, openTerminalIn, pasteInto, previewHtml, repairIde, replaceInFiles, runPackageCommand, runTreeGitAction, useCodeStudioTreeClipboard } from './codeStudioTreeActions'
import type { CodeStudioCommandId } from './codeStudioCommands'
import { CodeStudioPathDialog, type CodeStudioPathRequest } from './CodeStudioPathDialog'
import { CodeStudioGistDialog } from './CodeStudioGistDialog'
import { CodeStudioExternalLibraries } from './CodeStudioExternalLibraries'
import { CodeStudioJavaLibraries } from './CodeStudioJavaLibraries'
import { CodeStudioLanguageLibraries } from './CodeStudioLanguageLibraries'
import { ROW_BASE_PX, TREE_ICON_PX, TreeChevron } from './codeStudioTreeRow'
import { directoryMarkLabel, loadDirectoryMarks, saveDirectoryMark, type CodeStudioDirectoryMark } from './codeStudioDirectoryMarks'
import type { GoIDETestRun } from '@/lib/code-studio-tests-api'

// Loads Monaco: only when shown.
const FileDiff = lazy(() => import('./CodeStudioCommitDiff').then(m => ({ default: m.CodeStudioCommitDiff })))
const CodeStudioCompareDialog = lazy(() => import('./CodeStudioCompareDialog').then((m) => ({ default: m.CodeStudioCompareDialog })))

/** entry null = radice del progetto. */
type TreeContextHandler = (entry: GoIDEFileEntry | null, x: number, y: number) => void
/** Scorciatoie sulla riga a fuoco: stesse azioni del menu contestuale, identificate dal loro id. */
type TreeKeyHandler = (entry: GoIDEFileEntry, action: string) => void
type TreeMoveHandler = (source: string, targetFolder: string) => void

type TreeMarks = Map<string, CodeStudioTreeMark>

const EMPTY_MARKS: TreeMarks = new Map()
const COMPILED_BINARY_RE = /\.(exe|dll|so|dylib|bin|class|o|a|obj|pdb|wasm|jar|war)$/i

/** Colori: modificato blu, aggiunto verde, non tracciato ambra, conflitto rosso. */
const ROW_INDENT_PX = 10

const VCS_CLASS: Record<NonNullable<CodeStudioTreeMark['vcs']>, string> = {
  modified: 'text-info', added: 'text-success', untracked: 'text-warning', deleted: 'text-text-4 line-through', conflicted: 'text-danger',
}

function markTitle(mark: CodeStudioTreeMark | undefined): string {
  if (!mark) return ''
  const parts: string[] = []
  if (mark.vcs) parts.push(`Git: ${mark.vcs}`)
  if (mark.problem) parts.push(`${mark.problems} ${mark.problem}${mark.problems === 1 ? '' : 's'}`)
  if (mark.testFailed) parts.push('failed tests')
  return parts.length ? ` · ${parts.join(' · ')}` : ''
}

/** Stato Git, problemi di gopls e test falliti del progetto, per file e cartelle. */
function useTreeMarks(sessionId: string): TreeMarks {
  const status = useCodeStudioVCSStore((state) => state.status[sessionId] ?? null)
  const diagnostics = useCodeStudioLspStore((state) => state.diagnostics[sessionId])
  // Le run sono dalla più recente: conta runs[0]. Una stringa come selettore ridisegna l'albero solo quando
  // cambia l'insieme dei file con test falliti, non a ogni aggiornamento di una run in corso.
  const failedTestKey = useCodeStudioTestsStore((state) => failedTestFilesKey(state.runs[sessionId]?.[0]))
  return useMemo(() => {
    const failedTestFiles = failedTestKey ? failedTestKey.split('\n') : []
    const changes = status?.available ? status.changes : []
    const reports = diagnostics ? Object.values(diagnostics) : []
    if (changes.length === 0 && reports.length === 0 && failedTestFiles.length === 0) return EMPTY_MARKS
    return buildTreeMarks({ changes, diagnostics: reports, failedTestFiles })
  }, [diagnostics, failedTestKey, status])
}

function failedTestFilesKey(run: GoIDETestRun | undefined): string {
  if (!run) return ''
  return [...new Set(run.results.filter((result) => result.status === 'fail' && result.failure?.relativePath).map((result) => result.failure!.relativePath!))].join('\n')
}

interface CodeStudioProjectTreeProps {
  onReview?: () => void
  onBookmarks?: () => void
  session: GoIDESession
  /** Percorso relativo del file attivo nell'editor, evidenziato nell'albero. */
  activePath: string | null
  /** Percorso del documento esterno attivo (SDK, module cache, replace): l'albero External Libraries lo rivela. */
  activeExternalPath: string | null
  /** Comandi del pannello (Local History, Git History, Blame) sul file appena aperto. Deve essere stabile. */
  onCommand: (id: CodeStudioCommandId) => void
}

const emptyEntries: GoIDEFileEntry[] = []

/** Frecce su/giù, Home e End spostano il focus tra le righe visibili (roving tabindex: solo la riga attiva è nel Tab). */
function moveTreeFocus(event: React.KeyboardEvent<HTMLDivElement>) {
  if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
  if (!['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) return
  const rows = Array.from(event.currentTarget.querySelectorAll<HTMLElement>('[role="treeitem"]'))
  const index = rows.indexOf(document.activeElement as HTMLElement)
  if (index < 0 || rows.length === 0) return
  event.preventDefault()
  const next = event.key === 'Home' ? 0 : event.key === 'End' ? rows.length - 1 : Math.min(rows.length - 1, Math.max(0, index + (event.key === 'ArrowDown' ? 1 : -1)))
  rows[next].focus()
}

/** Memoizzato: aprire o aggiornare una cartella non ridisegna le sorelle (progetti con centinaia di cartelle). */
// ponytail: righe native + cartelle enormi a pagine; lista piatta virtualizzata solo se un progetto reale lo richiede.
const TREE_PAGE = 500

/** "Show more" per cartelle con migliaia di voci: l'albero resta reattivo anche in un monorepo o su file generati. */
function ShowMoreRow({ hidden, depth, onShow }: { hidden: number; depth: number; onShow: () => void }) {
  return (
    <button type="button" onClick={onShow} className="flex h-6 w-full items-center rounded pr-2 text-left text-[11px] text-text-3 hover:bg-surface-2 hover:text-accent" style={{ paddingLeft: ROW_BASE_PX + (depth - 1) * ROW_INDENT_PX + 18 }}>
      Show {Math.min(hidden, TREE_PAGE)} more of {hidden} hidden items…
    </button>
  )
}

const DirectoryNode = memo(function DirectoryNode({ sessionId, entry, depth, activePath, activeDirectory, selectedPath, onContext, onKey, onMove, dropTarget, setDropTarget, marks, directoryMarks, unitLabels }: { sessionId: string; entry: GoIDEFileEntry; depth: number; activePath: string | null; activeDirectory: string | null; selectedPath: string | null; onContext: TreeContextHandler; onKey: TreeKeyHandler; onMove: TreeMoveHandler; dropTarget: string | null; setDropTarget: (path: string | null) => void; marks: TreeMarks; directoryMarks: Record<string, CodeStudioDirectoryMark>; unitLabels: Record<string, string> }) {
  const mark = marks.get(entry.relativePath)
  const directoryMark = entry.directory ? directoryMarks[entry.relativePath] : undefined
  const unitLanguage = entry.directory ? unitLabels[entry.relativePath] : undefined
  const selected = entry.relativePath === (selectedPath ?? activePath)
  const activeDirectoryRow = entry.directory && entry.relativePath === activeDirectory
  const activeTrailRow = entry.directory && !activeDirectoryRow && isActiveDirectoryTrail(entry.relativePath, activeDirectory)
  const [open, setOpen] = useState(false)
  const [limit, setLimit] = useState(TREE_PAGE)
  const reveal = useOriginTreeReveal()
  // The directory that owns the active editor file stays expanded, so the file is
  // visible without a manual drill-down. It reopens only when the active file
  // changes, never after the user deliberately collapses it.
  useEffect(() => {
    if (!entry.directory || !activePath) return
    if (activePath === entry.relativePath || activePath.startsWith(`${entry.relativePath}/`)) setOpen(true)
  }, [activePath, entry.directory, entry.relativePath])
  useEffect(() => {
    if (reveal.sessionId !== sessionId) return
    if (entry.directory && reveal.path.startsWith(`${entry.relativePath}/`)) { setOpen(true); setLimit(Number.MAX_SAFE_INTEGER) }
    if (reveal.path === entry.relativePath) requestAnimationFrame(() => {
      const target = document.querySelector<HTMLElement>(`[data-tree-path="${CSS.escape(entry.relativePath)}"]`)
      target?.scrollIntoView({ block: 'nearest' }); target?.focus()
    })
  }, [reveal, sessionId, entry.directory, entry.relativePath])

  const allDirectories = useCodeStudioStore((state) => state.directoryEntries[sessionId])
  // Compact single-child intermediate folders (e.g. src/main/java/demo/logistics/tracking) by default.
  const compactChain = useMemo(() => {
    const chain: GoIDEFileEntry[] = [entry]
    if (!entry.directory || !allDirectories) return chain
    let current = entry
    for (let guard = 0; guard < 12; guard++) {
      const kids = allDirectories[current.relativePath]
      if (!kids || kids.length !== 1 || !kids[0].directory) break
      current = kids[0]
      chain.push(current)
    }
    return chain
  }, [entry, allDirectories])
  const targetEntry = compactChain[compactChain.length - 1]
  const displayName = compactChain.length > 1 ? compactChain.map((item) => item.name).join('/') : entry.name
  const isCompiledBinary = !targetEntry.directory && COMPILED_BINARY_RE.test(targetEntry.name)
  const entries = allDirectories?.[targetEntry.relativePath]
  const loading = useCodeStudioStore((state) => state.directoryLoading[`${sessionId}:${targetEntry.relativePath}`] ?? false)
  const loadDirectory = useCodeStudioStore((state) => state.loadDirectory)
  const openDocument = useCodeStudioStore((state) => state.openDocument)
  const isCut = useCodeStudioTreeClipboard((state) => state.clipboard?.mode === 'cut' && state.clipboard.sessionId === sessionId && state.clipboard.relativePath === entry.relativePath)
  const composeFile = !entry.directory && isComposeFile(entry.name)
  // Id separati da virgola: una stringa stabile, la riga si ridisegna solo quando cambiano.
  const liveRuns = useCodeStudioStore((state) => {
    if (composeFile) return runningComposeUps(state.executions, sessionId, entry.relativePath).join(',')
    if (!unitLanguage) return ''
    const project = state.sessions.find((item) => item.id === sessionId)?.project
    return runningUnitExecutions(state.executions, sessionId, [project?.rootPath ?? '', project?.realPath ?? ''], entry.relativePath).join(',')
  })

  // Ricarica i figli anche quando la cache viene svuotata (es. toggle delle cartelle ignorate).
  useEffect(() => {
    if (open && targetEntry.directory && !entries && !loading) void loadDirectory(targetEntry.relativePath)
  }, [entries, entry.directory, entry.relativePath, loadDirectory, loading, open])

  return (
    <>
      <button
        type="button"
        draggable
        data-tree-path={targetEntry.relativePath}
        data-tree-directory={entry.directory}
        onDragStart={(event) => {
          event.stopPropagation()
          event.dataTransfer.effectAllowed = 'move'
          event.dataTransfer.setData('application/x-adomnia-code-studio-path', entry.relativePath)
          event.dataTransfer.setData('text/plain', entry.relativePath)
        }}
        onDragEnd={() => setDropTarget(null)}
        onDragOver={entry.directory ? (event) => { event.preventDefault(); event.stopPropagation(); event.dataTransfer.dropEffect = 'move'; setDropTarget(entry.relativePath) } : undefined}
        onDragLeave={entry.directory ? (event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDropTarget(null) } : undefined}
        onDrop={entry.directory ? (event) => {
          event.preventDefault(); event.stopPropagation()
          const source = event.dataTransfer.getData('application/x-adomnia-code-studio-path')
          setDropTarget(null)
          if (source) onMove(source, targetEntry.relativePath)
        } : undefined}
        onClick={entry.directory ? () => setOpen((value) => !value) : () => void openDocument(entry.relativePath, { preview: useCodeStudioLspStore.getState().preferences.previewTab })}
        onDoubleClick={entry.directory ? undefined : () => void openDocument(entry.relativePath)}
        onContextMenu={(event) => { event.preventDefault(); event.stopPropagation(); onContext(targetEntry, event.clientX, event.clientY) }}
        role="treeitem"
        aria-level={depth}
        aria-expanded={entry.directory ? open : undefined}
        aria-selected={selected}
        tabIndex={selected ? 0 : -1}
        onKeyDown={(event) => {
          if (entry.directory && !event.altKey && !event.ctrlKey && !event.metaKey && !event.shiftKey) {
            if (event.key === 'ArrowRight' && !open) { event.preventDefault(); setOpen(true); return }
            if (event.key === 'ArrowLeft' && open) { event.preventDefault(); setOpen(false); return }
          }
          const action = treeKeyAction(event)
          if (action) { event.preventDefault(); event.stopPropagation(); onKey(entry, action) }
        }}
        aria-current={activeDirectoryRow ? 'location' : selected ? 'true' : undefined}
        className={`code-studio-tree-row group flex h-7 w-full items-center gap-1.5 overflow-hidden rounded pr-2 text-left text-xs transition-colors ${isCut ? 'opacity-50' : ''} ${activeDirectoryRow ? 'code-studio-tree-active-directory' : ''} ${activeTrailRow ? 'code-studio-tree-active-trail' : ''} ${dropTarget === entry.relativePath ? 'bg-accent/10 ring-1 ring-inset ring-accent/70' : ''} ${selected ? 'code-studio-tree-row-selected' : `hover:bg-surface-2/60 hover:text-text-1 ${entry.ignored || (entry.directory && /^(node_modules|target|vendor|dist|build|\.git|__pycache__)$/.test(entry.name)) ? 'text-text-3' : 'text-text-2'}`}`}
        style={{ paddingLeft: ROW_BASE_PX + (depth - 1) * ROW_INDENT_PX }}
        title={`${entry.relativePath}${entry.ignored ? ' (ignored by default)' : ''}${directoryMark ? ` · ${directoryMarkLabel(directoryMark)}` : ''}${markTitle(mark)}`}
      >
        {entry.directory
          ? loading ? <Loader2 size={12} className="shrink-0 animate-spin text-text-4" /> : <TreeChevron open={open} />
          : <span className="w-3 shrink-0" />}
        {entry.directory
          ? <CodeStudioFolderIcon open={open} size={TREE_ICON_PX} />
          : <CodeStudioFileIcon name={entry.name} relativePath={entry.relativePath} size={TREE_ICON_PX} />}
        <span className={`min-w-0 flex-1 truncate ${isCompiledBinary && !selected ? 'opacity-55 text-text-4' : ''} ${mark?.vcs && !selected ? VCS_CLASS[mark.vcs] : ''} ${mark?.problem ? `underline decoration-wavy underline-offset-[3px] ${mark.problem === 'error' ? 'decoration-danger' : 'decoration-warning'}` : ''}`}>{displayName}</span>
        {/* La cartella che è una unità di build dichiara il suo linguaggio: in un monorepo misto le
            righe non si somigliano tutte (6.5). */}
        {unitLanguage && <span className="shrink-0 rounded bg-surface-3 px-1 text-[10px] leading-4 text-text-3" title={`Build unit: ${unitLanguage}`}>{unitLanguage}</span>}
        {/* ▶ avvia l'unità con un click (la riga è già un <button>: niente button annidato). */}
        {(unitLanguage || composeFile) && <span role="button" tabIndex={-1} aria-label={composeFile ? `Start ${entry.name} services` : `Run ${entry.name}`} title={composeFile ? 'docker compose up' : `Run ${entry.name}`} onClick={(event) => { event.stopPropagation(); if (composeFile) runCompose(sessionId, entry.relativePath, 'up'); else runUnitFromTree(sessionId, entry.relativePath) }} className="code-studio-tree-unit-run grid h-5 w-5 shrink-0 place-items-center rounded text-success opacity-0 hover:bg-surface-3 group-hover:opacity-100 focus-visible:opacity-100"><Play size={11} fill="currentColor" /></span>}
        {/* ■ resta visibile mentre l'unità gira; sui file Compose compare anche al passaggio (lo stack può girare da terminale). */}
        {(liveRuns || composeFile) && <span role="button" tabIndex={-1} aria-label={`Stop ${entry.name}`} title={composeFile ? (liveRuns ? 'Stop the Compose services' : 'docker compose down') : `Stop ${entry.name}`} onClick={(event) => { event.stopPropagation(); if (composeFile) runCompose(sessionId, entry.relativePath, 'down'); else stopUnitRuns(liveRuns.split(',')) }} className={`code-studio-tree-unit-stop grid h-5 w-5 shrink-0 place-items-center rounded text-danger hover:bg-surface-3 focus-visible:opacity-100 ${liveRuns ? '' : 'opacity-0 group-hover:opacity-100'}`}><Square size={10} fill="currentColor" /></span>}
        {directoryMark && <span className={`shrink-0 text-[10px] ${directoryMark === 'excluded' ? 'text-warning' : 'text-text-4'}`}>{directoryMarkLabel(directoryMark)}</span>}
        {(mark?.vcs || entry.ignored) && <span className={`grid h-5 w-5 shrink-0 place-items-center font-mono text-[11px] leading-none ${mark?.vcs ? VCS_CLASS[mark.vcs] : 'text-text-3'}`} title={mark?.vcs ? `Git: ${mark.vcs}` : entry.ignored ? 'Git: ignored' : undefined} aria-label={mark?.vcs ? `Git: ${mark.vcs}` : entry.ignored ? 'Git: ignored' : undefined}>
          {mark?.vcs ? ({ modified: 'M', added: 'A', untracked: '?', deleted: 'D', conflicted: '!' } as const)[mark.vcs] : entry.ignored ? 'I' : ''}
        </span>}
        {mark?.testFailed && <span className="ml-auto h-1.5 w-1.5 shrink-0 rounded-full bg-danger" aria-label="failed tests" />}
      </button>
      {entry.directory && open && <div role="group" className="code-studio-tree-branch" style={{ '--tree-guide-x': `${ROW_BASE_PX + (depth - 1) * ROW_INDENT_PX + 6}px` } as React.CSSProperties}>{entries?.slice(0, limit).map((child) => (
        <DirectoryNode key={child.relativePath} sessionId={sessionId} entry={child} depth={depth + 1} activePath={activePath} activeDirectory={activeDirectory} selectedPath={selectedPath} onContext={onContext} onKey={onKey} onMove={onMove} dropTarget={dropTarget} setDropTarget={setDropTarget} marks={marks} directoryMarks={directoryMarks} unitLabels={unitLabels} />
      ))}</div>}
      {entry.directory && open && entries && entries.length > limit && <ShowMoreRow hidden={entries.length - limit} depth={depth + 1} onShow={() => setLimit((value) => value + TREE_PAGE)} />}
    </>
  )
}, (prev, next) => {
  // The marks map is rebuilt whenever any diagnostic or Git status changes: a row must re-render
  // only when its own decoration changed, not because the whole map has a new identity.
  const path = prev.entry.relativePath
  return (
    prev.sessionId === next.sessionId
    && prev.entry === next.entry
    && prev.depth === next.depth
    && prev.activePath === next.activePath
    && prev.activeDirectory === next.activeDirectory
    && prev.selectedPath === next.selectedPath
    && prev.dropTarget === next.dropTarget
    && prev.onContext === next.onContext
    && prev.onKey === next.onKey
    && prev.onMove === next.onMove
    && prev.setDropTarget === next.setDropTarget
    && sameTreeMark(prev.marks.get(path), next.marks.get(path))
    && prev.directoryMarks[path] === next.directoryMarks[path]
    && prev.unitLabels[path] === next.unitLabels[path]
  )
})

/** Memoizzato: il pannello genitore si ridisegna a ogni tasto, questo solo quando cambia la sessione. */
export const CodeStudioProjectTree = memo(function CodeStudioProjectTree({ session, activePath, activeExternalPath, onCommand, onBookmarks, onReview }: CodeStudioProjectTreeProps) {
  const entries = useCodeStudioStore((state) => state.directoryEntries[session.id]?.[''] ?? emptyEntries)
  const loadDirectory = useCodeStudioStore((state) => state.loadDirectory)
  const showIgnored = useCodeStudioStore((state) => state.showIgnoredBySession[session.id] ?? false)
  const toggleShowIgnored = useCodeStudioStore((state) => state.toggleShowIgnored)
  const rootKey = useMemo(() => `${session.id}:${session.project.realPath}`, [session.id, session.project.realPath])
  const [rootLimit, setRootLimit] = useState(TREE_PAGE)
  const [selectedPath, setSelectedPath] = useState<string | null>(null)
  const [creationFolder, setCreationFolder] = useState('')
  const [rootOpen, setRootOpen] = useState(true)
  const originReveal = useOriginTreeReveal()
  useEffect(() => {
    if (originReveal.sessionId === session.id && originReveal.path) { setRootOpen(true); setRootLimit(Number.MAX_SAFE_INTEGER); setSelectedPath(originReveal.path) }
  }, [originReveal, session.id])

  const [collapseEpoch, setCollapseEpoch] = useState(0)
  useEffect(() => { setSelectedPath(null); setCreationFolder(''); setRootOpen(true) }, [rootKey])
  useEffect(() => { if (activePath) { setSelectedPath(null); setCreationFolder(parentOf(activePath)); setRootOpen(true) } }, [activePath])
  // The directory that owns the active editor file: the pinned breadcrumb and the
  // tinted row both derive from it, so every navigation follows the same source.
  const activeDirectory = useMemo(() => activeDirectoryOf(activePath), [activePath])
  const treeRef = useRef<HTMLDivElement>(null)
  const revealActiveDirectory = useCallback(() => {
    if (activeDirectory === null) return
    const target = activePath
      ? treeRef.current?.querySelector<HTMLElement>(`[data-tree-path="${CSS.escape(activePath)}"]`)
      : null
    const row = target ?? treeRef.current?.querySelector<HTMLElement>(`[data-tree-path="${CSS.escape(activeDirectory)}"]`)
    row?.scrollIntoView({ block: 'nearest' })
  }, [activeDirectory, activePath])

  // Un file di dipendenza attivo è selezionato in External Libraries: qui non resta selezionato il precedente.
  useEffect(() => { if (activeExternalPath) setSelectedPath(null) }, [activeExternalPath])

  useEffect(() => { void loadDirectory('') }, [loadDirectory, rootKey])

  const openDocument = useCodeStudioStore((state) => state.openDocument)
  const reloadDocumentFromDisk = useCodeStudioStore((state) => state.reloadDocumentFromDisk)
  const refreshProject = useCodeStudioStore((state) => state.refreshProject)
  const updateLayout = useCodeStudioStore((state) => state.updateLayout)
  const refreshing = useCodeStudioStore((state) => Object.entries(state.directoryLoading).some(([key, loading]) => loading && key.startsWith(`${session.id}:`)))
  const marks = useTreeMarks(session.id)
  const [menu, setMenu] = useState<{ entry: GoIDEFileEntry | null; x: number; y: number } | null>(null)
  const [pathRequest, setPathRequest] = useState<CodeStudioPathRequest | null>(null)
  const [diffPath, setDiffPath] = useState<string | null>(null)
  const [compareRequest, setCompareRequest] = useState<{ path: string; directory: boolean } | null>(null)
  const [gistRequest, setGistRequest] = useState<string | null>(null)
  const marksKey = sessionStorageKey(session)
  const [directoryMarks, setDirectoryMarks] = useState<Record<string, CodeStudioDirectoryMark>>(() => loadDirectoryMarks(marksKey))
  // Solo un workspace OSGi mostra il menu OSGi: la risposta è in cache per sessione.
  const [osgi, setOsgi] = useState(false)
  useEffect(() => {
    let current = true
    setOsgi(false)
    isJavaOsgiProject(session.id).then((next) => { if (current) setOsgi(next) }).catch(() => { if (current) setOsgi(false) })
    return () => { current = false }
  }, [session.id])
  // Etichette delle unità di build sulle cartelle che ne sono la radice: un monorepo misto resta leggibile.
  const unitLabels = useMemo(() => unitBadges(session.project), [session.project])
  const [dropTarget, setDropTarget] = useState<string | null>(null)
  const onContext = useCallback<TreeContextHandler>((entry, x, y) => {
    setSelectedPath(entry?.relativePath ?? '')
    setCreationFolder(entry ? (entry.directory ? entry.relativePath : parentOf(entry.relativePath)) : '')
    setMenu({ entry, x, y })
    if (!entry || entry.directory) void useCodeStudioStore.getState().loadDirectory(entry?.relativePath ?? '')
  }, [])
  const canPaste = useCodeStudioTreeClipboard((state) => state.clipboard?.sessionId === session.id)
  const vcsStatus = useCodeStudioVCSStore((state) => state.status[session.id])
  const vcsAvailable = !!vcsStatus?.available
  const onMove = useCallback<TreeMoveHandler>((source, targetFolder) => { void moveTreePath(session.id, source, targetFolder) }, [session.id])
  useEffect(() => setDirectoryMarks(loadDirectoryMarks(marksKey)), [marksKey])

  /** Esegue un'azione del menu o di una scorciatoia; entry null = radice del progetto. */
  const runTreeAction = (id: string, entry: GoIDEFileEntry | null) => {
    const path = entry?.relativePath ?? ''
    const directory = !entry || entry.directory
    // Le voci New, Paste e Find lavorano nella cartella selezionata, o in quella del file.
    const folder = entry ? (entry.directory ? path : parentOf(path)) : ''
    const openThen = (command: CodeStudioCommandId) => void openDocument(path).then(() => onCommand(command))
    if (id.startsWith('maven:') && directory) {
      void useCodeStudioStore.getState().startRun('maven', { language: 'java', workingDirectory: folder, programArguments: id.slice(6).split(' ') })
      return
    }
    switch (id) {
      case 'open': void openDocument(path); break
      case 'splitRight': void openInSplit(session.id, path, 'right'); break
      case 'splitDown': void openInSplit(session.id, path, 'down'); break
      case 'newMarkdownFile': case 'newTextFile': case 'newGoFile': case 'newFile': case 'newFolder': case 'newJavaClass': case 'newJavaInterface': case 'newJavaEnum': case 'newJavaRecord': case 'newJavaPackage': setPathRequest({ action: id, target: folder }); break
      case 'newGitignoreGo': case 'newGitignoreNode': case 'newGitignorePython': case 'newGitignoreJava': case 'newGitignoreCommon':
        void createGitignore(session.id, folder, id.slice('newGitignore'.length).toLowerCase() as GitignoreTemplate); break
      case 'cut': case 'copy': if (entry) useCodeStudioTreeClipboard.getState().setClipboard({ sessionId: session.id, relativePath: path, mode: id }); break
      case 'paste': void pasteInto(session.id, folder); break
      case 'copyAbsolutePath': void copyReference(session, path, directory, 'absolute'); break
      case 'copyRelativePath': void copyReference(session, path, directory, 'relative'); break
      case 'copyFileName': void copyReference(session, path, directory, 'name'); break
      case 'copyImportPath': void copyReference(session, path, directory, 'import'); break
      case 'findUsages': openThen('nav.usages'); break
      case 'inspectCode': openThen('code.lint'); break
      case 'rename': case 'duplicate': if (entry) setPathRequest({ action: id, target: path }); break
      case 'copyClasses': if (entry) setPathRequest({ action: 'duplicate', target: path }); break
      case 'semanticRename': openThen('code.rename'); break
      case 'refactorThis': openThen('code.refactorThis'); break
      case 'moveToNewFile': openThen('code.moveToNewFile'); break
      case 'moveSymbol': openThen('code.moveSymbol'); break
      case 'toggleBookmark': openThen('nav.toggleBookmark'); break
      case 'showBookmarks': onCommand('nav.bookmarks'); break
      case 'reformat': openThen('code.reformat'); break
      case 'optimizeImports': openThen('code.organizeImports'); break
      case 'delete': if (entry) void deletePathWithConfirm(session.id, path, entry.directory); break
      case 'reloadFromDisk': if (entry) void reloadDocumentFromDisk(path); break
      case 'refreshProject': void refreshProject(directory ? path : ''); break
      case 'repairIde': void repairIde(session.id, path, directory); break
      case 'findInFolder': findInFolder(folder); break
      case 'findInFiles': findInFiles(); break
      case 'replaceInFiles': replaceInFiles(); break
      case 'testPackage': void runPackageCommand(session, path, directory, 'test'); break
      case 'testPackageCoverage': void runPackageCommand(session, path, directory, 'test', true); break
      case 'buildPackage': void runPackageCommand(session, path, directory, 'build'); break
      case 'vetPackage': void runPackageCommand(session, path, directory, 'vet'); break
      case 'generatePackage': void runPackageCommand(session, path, directory, 'generate'); break
      case 'runCurrent': onCommand('run.run'); break
      case 'debugCurrent': onCommand('debug.debug'); break
      case 'runUnit': void startUnit(session.id, path, 'run.run', onCommand); break
      case 'debugUnit': void startUnit(session.id, path, 'debug.debug', onCommand); break
      case 'editRunConfigurations': onCommand('run.configure'); break
      case 'installPythonDependencies': void installPythonDependenciesForManifest(session.id, path); break
      case 'reveal': revealPath(session.id, path); break
      case 'terminal': openTerminalIn(folder); break
      case 'openInBrowser': if (entry) void previewHtml(path); break
      case 'openWithLivePreview': if (entry) void openHtmlWithLivePreview(session.id, path); break
      case 'localHistory': openThen('file.localHistory'); break
      case 'gitHistory': openThen('vcs.history'); break
      case 'gitAnnotate': openThen('vcs.annotate'); break
      case 'gitDiff': if (entry && !directory) setDiffPath(path); break
      case 'gitCommit': onCommand('vcs.commit'); break
      case 'gitPull': void runTreeGitAction(session.id, 'pull', path, directory); break
      case 'gitPush': void runTreeGitAction(session.id, 'push', path, directory); break
      case 'gitStage': void runTreeGitAction(session.id, 'stage', path, directory); break
      case 'gitUnstage': void runTreeGitAction(session.id, 'unstage', path, directory); break
      case 'gitRevert': void runTreeGitAction(session.id, 'revert', path, directory); break
      case 'gitResetHead': void runTreeGitAction(session.id, 'reset', path, directory); break
      case 'gitStudio': onCommand('vcs.gitStudio'); break
      case 'compareWith': if (entry) setCompareRequest({ path, directory }); break
      case 'markSources': case 'markTests': case 'markResources': case 'markExcluded': if (entry?.directory) {
        setDirectoryMarks(saveDirectoryMark(marksKey, path, id.slice('mark'.length).toLowerCase() as CodeStudioDirectoryMark))
      } break
      case 'unmarkDirectory': if (entry?.directory) setDirectoryMarks(saveDirectoryMark(marksKey, path, null)); break
      case 'createGist': if (entry && !entry.directory) setGistRequest(path); break
      case 'diagramDependencies': case 'diagramCalls': onCommand('view.architecture'); break
      case 'diagramInterfaces': onCommand('view.interfaces'); break
      case 'osgiImportPlugins': openJavaOsgiImport(session.id); break
      case 'osgiControlCenter': openJavaOsgi(session.id); break
      case 'osgiBuild': runOsgiBuild(session.id); break
      case 'osgiRun': runOsgiFramework(session.id); break
      case 'sendToApi': void sendFileToApiWorkspace(session.id, path); break
      case 'soapTools': void openEnterpriseFile(session.id, path, 'soap'); break
      case 'decompileJar': void decompileJarInTree(session.id, path); break
      case 'soapSecurity': void openEnterpriseFile(session.id, path, 'security'); break
      case 'xmlTools': void openEnterpriseFile(session.id, path, 'xml'); break
      case 'mtlsTools': void openEnterpriseFile(session.id, path, 'mtls'); break
      case 'pemTools': void openPemInPowerTools(session.id, path); break
    }
  }
  const runTreeActionRef = useRef(runTreeAction)
  runTreeActionRef.current = runTreeAction
  // Stabile: le righe memoizzate non si ridisegnano quando cambia lo stato del pannello.
  const onKey = useCallback<TreeKeyHandler>((entry, action) => runTreeActionRef.current(action, entry), [])
  const selectMenuItem = (id: string) => {
    if (!menu) return
    const { entry } = menu
    setMenu(null)
    runTreeAction(id, entry)
  }
  const projectSummary = projectProfile(session.project, IDE_LANGUAGE_NAMES).summary
  const hasJava = (session.project.units ?? []).some((unit) => unit.language === 'java')
  const hasPython = (session.project.units ?? []).some((unit) => unit.language === 'python')
  const menuEntries = useCodeStudioStore((state) => state.directoryEntries[session.id]?.[menu?.entry?.relativePath ?? ''])
  const hasMavenPom = !!menuEntries?.some((item) => !item.directory && item.name === 'pom.xml')
  const menuContext = { hasMavenPom, canPaste, vcsAvailable, hasGoModule: (goModules(session.project)).length > 0, hasJava, hasPython, osgi, changedPaths: vcsStatus?.changes.map((change) => change.relativePath) ?? [], remote: isRemoteSessionId(session.id) }

  return (
    <aside aria-label="Project files" className="code-studio-explorer flex h-full min-w-0 flex-col">
      <CodeStudioProjectNavigation changes={vcsAvailable ? vcsStatus?.changes.length : undefined} onReview={onReview} onCommand={onCommand} onBookmarks={onBookmarks}>
        <CodeStudioExplorerToolbar compact folder={creationFolder} hasJava={hasJava} onCreate={(action) => { setRootOpen(true); setPathRequest({ action, target: creationFolder }) }} onCollapse={() => { setCollapseEpoch((value) => value + 1); setRootOpen(false) }} />
      </CodeStudioProjectNavigation>
      <div className="code-studio-tool-header code-studio-explorer-actions">
        <span className="code-studio-tool-title min-w-0 truncate">Project</span>
        <span className="flex-1" />
        <CodeStudioExplorerToolbar folder={creationFolder} hasJava={hasJava} onCreate={(action) => { setRootOpen(true); setPathRequest({ action, target: creationFolder }) }} onCollapse={() => { setCollapseEpoch((value) => value + 1); setRootOpen(false); setSelectedPath(''); setCreationFolder('') }} />
        <span aria-hidden="true" className="mx-1.5 h-3.5 w-px shrink-0 bg-border-1" />
        <div className="flex items-center gap-1">
        <button type="button" onClick={() => void refreshProject()} disabled={refreshing} aria-label="Refresh project from disk" title="Refresh Project · re-read disk" className="code-studio-icon-button h-6 w-6 disabled:opacity-50">
          <RefreshCw size={14} className={refreshing ? 'animate-spin' : ''} />
        </button>
        <button
          type="button"
          onClick={() => void toggleShowIgnored()}
          aria-pressed={showIgnored}
          aria-label="Show ignored folders"
          title={showIgnored ? 'Hide ignored folders (.git, vendor, node_modules, build output)' : 'Show ignored folders (.git, vendor, node_modules, build output)'}
          className={`code-studio-icon-button h-6 w-6 ${showIgnored ? 'is-active text-accent' : ''}`}
        >
          {showIgnored ? <Eye size={14} /> : <EyeOff size={14} />}
        </button>
        <button type="button" onClick={() => updateLayout({ projectOpen: false })} aria-label="Hide Project pane" title="Hide · Alt+1" className="code-studio-icon-button h-6 w-6"><Minus size={14} /></button>
        </div>
      </div>
      {/* Always rendered: if it came and went with the active file, the rows would move between the two clicks of a double-click. */}
      <div className="shrink-0 border-b border-border-1 bg-surface-1/50 px-2 py-1">
        <button type="button" onClick={revealActiveDirectory} disabled={activeDirectory === null} title={activeDirectory === null ? 'No file of this project is active' : `Active directory: ${session.project.name}${activeDirectory ? `/${activeDirectory}` : ''}/${activePath ?? ''} · click to reveal the file`}
          className="flex h-6 w-full min-w-0 items-center gap-1.5 rounded px-1 text-left text-[10.5px] text-text-3 transition-colors enabled:hover:bg-surface-2 enabled:hover:text-text-1">
          <Pin size={11} className={`shrink-0 ${activeDirectory === null ? 'text-text-4' : 'text-accent'}`} aria-hidden="true" />
          <span className="min-w-0 flex-1 truncate font-mono text-[10px] text-text-2">{activeDirectory || session.project.name}</span>
          {activePath && <span className="max-w-[50%] shrink-0 truncate pl-1.5 font-mono text-[10px] text-text-4">{activePath.split('/').pop()}</span>}
        </button>
      </div>
      <div ref={treeRef} onFocusCapture={(event) => {
        const row = (event.target as HTMLElement).closest<HTMLElement>('[role="treeitem"]')
        // Le righe delle dipendenze non sono cartelle del progetto: non spostano selezione e cartella di creazione.
        if (!row || row.dataset.treeExternal !== undefined) return
        const path = row.dataset.treePath ?? ''
        setSelectedPath(path)
        setCreationFolder(row.dataset.treeDirectory === 'true' ? path : parentOf(path))
      }} role="tree" aria-label="Project files" tabIndex={0} onKeyDown={moveTreeFocus} className="min-h-0 flex-1 overflow-auto px-2 py-1" onDragOver={(event) => { event.preventDefault(); event.dataTransfer.dropEffect = 'move' }} onDrop={(event) => {
        if (event.target !== event.currentTarget) return
        event.preventDefault()
        const source = event.dataTransfer.getData('application/x-adomnia-code-studio-path')
        setDropTarget(null)
        if (source) onMove(source, '')
      }}>
        <div role="treeitem" aria-level={1} aria-expanded={rootOpen} aria-selected={selectedPath === ''} aria-current={activeDirectory === '' ? 'location' : undefined} data-tree-path="" data-tree-directory="true" tabIndex={0} aria-label={`${session.project.name} project root: press Shift+F10 for actions`} className={`code-studio-tree-root flex h-8 items-center gap-1.5 rounded pl-1.5 pr-2 text-xs focus-visible:outline focus-visible:outline-1 focus-visible:outline-accent ${activeDirectory === '' ? 'code-studio-tree-active-directory' : ''} ${selectedPath === '' ? 'code-studio-tree-row-selected' : 'hover:bg-surface-2/60'} ${dropTarget === '' ? 'bg-accent/10 ring-1 ring-inset ring-accent/70' : ''}`} title={session.project.rootPath}
          onDragOver={(event) => { event.preventDefault(); event.stopPropagation(); event.dataTransfer.dropEffect = 'move'; setDropTarget('') }}
          onDragLeave={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) setDropTarget(null) }}
          onDrop={(event) => { event.preventDefault(); event.stopPropagation(); const source = event.dataTransfer.getData('application/x-adomnia-code-studio-path'); setDropTarget(null); if (source) onMove(source, '') }}
          onContextMenu={(event) => { event.preventDefault(); onContext(null, event.clientX, event.clientY) }}
          onKeyDown={(event) => {
            if (event.key === 'ArrowRight') { event.preventDefault(); setRootOpen(true) }
            if (event.key === 'ArrowLeft') { event.preventDefault(); setRootOpen(false) }
            if (event.key === 'ContextMenu' || (event.key === 'F10' && event.shiftKey)) {
              event.preventDefault()
              const rect = event.currentTarget.getBoundingClientRect()
              onContext(null, rect.left + 16, rect.bottom)
            }
          }}>
          <button type="button" aria-label={rootOpen ? 'Collapse project' : 'Expand project'} onClick={() => setRootOpen((value) => !value)} className="grid h-5 w-3 shrink-0 place-items-center"><TreeChevron open={rootOpen} /></button>
          <CodeStudioFolderIcon open={rootOpen} size={TREE_ICON_PX} />
          <span className="min-w-0 truncate font-medium text-text-1">{session.project.name}</span>
        </div>
        {rootOpen && entries.slice(0, rootLimit).map((entry) => <DirectoryNode key={`${collapseEpoch}:${entry.relativePath}`} sessionId={session.id} entry={entry} depth={2} activePath={activePath} activeDirectory={activeDirectory} selectedPath={selectedPath} onContext={onContext} onKey={onKey} onMove={onMove} dropTarget={dropTarget} setDropTarget={setDropTarget} marks={marks} directoryMarks={directoryMarks} unitLabels={unitLabels} />)}
        {rootOpen && entries.length > rootLimit && <ShowMoreRow hidden={entries.length - rootLimit} depth={2} onShow={() => setRootLimit((value) => value + TREE_PAGE)} />}
        {rootOpen && entries.length === 0 && <p className="px-4 py-3 text-[11px] text-text-4">This folder is empty.</p>}
        <CodeStudioExternalLibraries key={session.id} session={session} activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
        <CodeStudioJavaLibraries key={`java:${session.id}`} session={session} activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
        <CodeStudioLanguageLibraries key={`python:${session.id}`} session={session} language="python" activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
        <CodeStudioLanguageLibraries key={`native:${session.id}`} session={session} language="native" activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
      </div>
      <div className="shrink-0 truncate border-t border-border-1 px-3 py-1.5 text-[10px] text-text-4" title={projectSummary}>{projectSummary}</div>
      {menu && <ContextMenu appearance="studio" x={menu.x} y={menu.y} items={buildTreeMenu(menu.entry, { ...menuContext, unitLanguage: menu.entry?.directory ? unitLabels[menu.entry.relativePath] : undefined })} onSelect={selectMenuItem} onClose={() => setMenu(null)} />}
      <CodeStudioPathDialog sessionId={session.id} request={pathRequest} onClose={() => setPathRequest(null)} />
      {diffPath && <CodeStudioModal open size="full" tall title={`Diff · ${diffPath}`} onClose={() => setDiffPath(null)}>
        <Suspense fallback={null}><FileDiff sessionId={session.id} relativePath={diffPath} /></Suspense>
      </CodeStudioModal>}
      {compareRequest && <Suspense fallback={null}><CodeStudioCompareDialog sessionId={session.id} sourcePath={compareRequest.path} sourceDirectory={compareRequest.directory} onClose={() => setCompareRequest(null)} /></Suspense>}
      <CodeStudioGistDialog sessionId={session.id} relativePath={gistRequest} onClose={() => setGistRequest(null)} />
    </aside>
  )
})
