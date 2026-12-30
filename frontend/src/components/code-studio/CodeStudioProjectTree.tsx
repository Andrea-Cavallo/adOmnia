import { GitActivity } from '../GitActivity'
import { isRemoteSessionId, sessionStorageKey } from '@/lib/code-studio/remoteSession'
import { useOriginTreeReveal } from './codeStudioOriginTree'
import { goModules } from '@/lib/code-studio/goProject'
import { projectProfile } from '@/lib/code-studio/projectProfile'
import { unitBadges } from '@/lib/code-studio/projectUnits'
import { ancestorsOf, projectTreeRows, rowIndexOf, type ProjectTreeRow } from '@/lib/code-studio/projectTreeRows'
import { useVirtualRows } from './useVirtualRows'
import { activeDirectoryOf, isActiveDirectoryTrail } from '@/lib/code-studio/activeDirectory'
import { IDE_LANGUAGE_NAMES } from '@/components/ide/languages'
import { Suspense, lazy, useCallback, useEffect, useMemo, useRef, useState, memo } from 'react'
import { ListFilter, Loader2, Play, Square } from 'lucide-react'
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

const noRows: ProjectTreeRow[] = []
const emptyDirectories: Record<string, GoIDEFileEntry[]> = {}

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

function shortUnitLabel(label: string) {
  if (/^TypeScript/i.test(label)) return 'TS'
  if (/^JavaScript/i.test(label)) return 'JS'
  if (label === 'Python') return 'PY'
  return label
}

/** Tono di ogni guida verticale della riga, una lettera per cartella che la contiene. */
type GuideTones = string
const GUIDE_CLASS: Record<string, string> = { n: '', t: 'code-studio-tree-guide-trail', a: 'code-studio-tree-guide-active', s: 'code-studio-tree-guide-selected' }

interface ProjectRowProps {
  sessionId: string
  entry: GoIDEFileEntry
  targetEntry: GoIDEFileEntry
  displayName: string
  depth: number
  open: boolean
  top: number
  guides: GuideTones
  selected: boolean
  activeDirectoryRow: boolean
  activeTrailRow: boolean
  dropping: boolean
  mark: CodeStudioTreeMark | undefined
  directoryMark: CodeStudioDirectoryMark | undefined
  unitLanguage: string | undefined
  onToggle: (entry: GoIDEFileEntry, target: GoIDEFileEntry, open: boolean) => void
  onContext: TreeContextHandler
  onKey: TreeKeyHandler
  onMove: TreeMoveHandler
  setDropTarget: (path: string | null) => void
}

/** Memoizzata con sole proprietà della riga: una diagnostica o un ramo aperto altrove non la ridisegnano. */
const ProjectRow = memo(function ProjectRow({ sessionId, entry, targetEntry, displayName, depth, open, top, guides, selected, activeDirectoryRow, activeTrailRow, dropping, mark, directoryMark, unitLanguage, onToggle, onContext, onKey, onMove, setDropTarget }: ProjectRowProps) {
  const gitRoot = useCodeStudioStore(state => entry.directory && !isRemoteSessionId(sessionId) ? state.sessions.find(s => s.id === sessionId)?.project.rootPath : '')
  const isCompiledBinary = !targetEntry.directory && COMPILED_BINARY_RE.test(targetEntry.name)
  const loading = useCodeStudioStore((state) => state.directoryLoading[`${sessionId}:${targetEntry.relativePath}`] ?? false)
  const setOpen = (next: boolean) => onToggle(entry, targetEntry, next)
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

  return (
    <div role="none" className="code-studio-tree-line" style={{ top }}>
      {[...guides].map((tone, level) => <span key={level} aria-hidden="true" className={`code-studio-tree-guide ${GUIDE_CLASS[tone]}`} style={{ left: ROW_BASE_PX + (level + 1) * ROW_INDENT_PX + 6 }} />)}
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
        onClick={entry.directory ? () => setOpen(!open) : () => void openDocument(entry.relativePath, { preview: useCodeStudioLspStore.getState().preferences.previewTab })}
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
        className={`code-studio-tree-row group flex h-7 w-full items-center gap-1.5 overflow-hidden rounded pr-2 text-left text-xs transition-colors ${isCut ? 'opacity-50' : ''} ${activeDirectoryRow ? 'code-studio-tree-active-directory' : ''} ${activeTrailRow ? 'code-studio-tree-active-trail' : ''} ${dropping ? 'bg-accent/10 ring-1 ring-inset ring-accent/70' : ''} ${selected ? 'code-studio-tree-row-selected' : `hover:bg-surface-2/60 hover:text-text-1 ${entry.ignored || (entry.directory && /^(node_modules|target|vendor|dist|build|\.git|__pycache__)$/.test(entry.name)) ? 'text-text-3' : 'text-text-2'}`}`}
        style={{ paddingLeft: ROW_BASE_PX + (depth - 1) * ROW_INDENT_PX }}
        title={`${entry.relativePath}${entry.ignored ? ' (ignored by default)' : ''}${directoryMark ? ` · ${directoryMarkLabel(directoryMark)}` : ''}${markTitle(mark)}`}
      >
        {entry.directory
          ? loading ? <Loader2 size={12} className="shrink-0 animate-spin text-text-4" /> : <TreeChevron open={open} />
          : <span className="w-3 shrink-0" />}
        {entry.directory
          ? <CodeStudioFolderIcon open={open} size={TREE_ICON_PX} />
          : <span className={entry.name.startsWith('.') ? 'gs-dotfile-icon' : 'shrink-0'}><CodeStudioFileIcon name={entry.name} relativePath={entry.relativePath} size={TREE_ICON_PX} /></span>}
        <span className={`min-w-0 flex-1 truncate ${isCompiledBinary && !selected ? 'opacity-55 text-text-4' : ''} ${mark?.vcs && !selected ? VCS_CLASS[mark.vcs] : ''} ${mark?.problem ? `underline decoration-wavy underline-offset-[3px] ${mark.problem === 'error' ? 'decoration-danger' : 'decoration-warning'}` : ''}`}>{displayName}</span>
        {/* La cartella che è una unità di build dichiara il suo linguaggio: in un monorepo misto le
            righe non si somigliano tutte (6.5). */}
        {gitRoot && <GitActivity path={gitRoot + '/' + entry.relativePath} embedded />}
        {unitLanguage && <span className="gs-unit-language" title={`Build unit: ${unitLanguage}`}>{shortUnitLabel(unitLanguage)}</span>}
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
    </div>
  )
}, (previous, next) => {
  // La mappa dei segni si ricostruisce a ogni diagnostica: conta il segno, non la sua identità.
  const keys = Object.keys(next) as (keyof ProjectRowProps)[]
  return keys.every((key) => key === 'mark' ? sameTreeMark(previous.mark, next.mark) : previous[key] === next[key])
})

/** Memoizzato: il pannello genitore si ridisegna a ogni tasto, questo solo quando cambia la sessione. */
export const CodeStudioProjectTree = memo(function CodeStudioProjectTree({ session, activePath, activeExternalPath, onCommand, onBookmarks, onReview }: CodeStudioProjectTreeProps) {
  const directories = useCodeStudioStore((state) => state.directoryEntries[session.id] ?? emptyDirectories)
  const rootLoaded = !!directories['']
  const loadDirectory = useCodeStudioStore((state) => state.loadDirectory)
  const showIgnored = useCodeStudioStore((state) => state.showIgnoredBySession[session.id] ?? false)
  const toggleShowIgnored = useCodeStudioStore((state) => state.toggleShowIgnored)
  const rootKey = useMemo(() => `${session.id}:${session.project.realPath}`, [session.id, session.project.realPath])
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set())
  // Riga da portare in vista appena il suo ramo è letto.
  const [pendingReveal, setPendingReveal] = useState<{ path: string; focus: boolean } | null>(null)
  const expand = useCallback((paths: string[]) => setExpanded((current) => paths.every((path) => current.has(path)) ? current : new Set([...current, ...paths])), [])
  const [selectedPath, setSelectedPath] = useState<string | null>(null)
  const [creationFolder, setCreationFolder] = useState('')
  const [rootOpen, setRootOpen] = useState(true)
  const originReveal = useOriginTreeReveal()
  useEffect(() => {
    if (originReveal.sessionId === session.id && originReveal.path) { setRootOpen(true); expand(ancestorsOf(originReveal.path)); setPendingReveal({ path: originReveal.path, focus: true }); setSelectedPath(originReveal.path) }
  }, [originReveal, session.id, expand])

  const [collapseEpoch, setCollapseEpoch] = useState(0)
  useEffect(() => { setSelectedPath(null); setCreationFolder(''); setRootOpen(true); setExpanded(new Set()) }, [rootKey])
  // La cartella del file attivo si apre quando il file cambia, mai dopo che l'utente l'ha chiusa.
  // I livelli si leggono insieme: su SSH aprire un ramo profondo costa un solo viaggio.
  useEffect(() => {
    if (!activePath) return
    setSelectedPath(null); setCreationFolder(parentOf(activePath)); setRootOpen(true)
    expand(ancestorsOf(activePath)); setPendingReveal({ path: activePath, focus: false })
    const cached = useCodeStudioStore.getState().directoryEntries[session.id] ?? {}
    for (const folder of ancestorsOf(activePath)) if (!cached[folder]) void loadDirectory(folder)
  }, [activePath, expand, loadDirectory, rootKey, session.id])
  // The directory that owns the active editor file: the pinned breadcrumb and the
  // tinted row both derive from it, so every navigation follows the same source.
  const activeDirectory = useMemo(() => activeDirectoryOf(activePath), [activePath])
  const treeRef = useRef<HTMLDivElement>(null)
  const tree = useMemo(() => projectTreeRows(directories, expanded), [directories, expanded])
  const rows = rootOpen ? tree.rows : noRows
  const { listRef, rowHeight, start, end, scrollToRow } = useVirtualRows(treeRef, rows.length)
  const revealActiveDirectory = useCallback(() => {
    if (activeDirectory === null) return
    setRootOpen(true)
    expand(ancestorsOf(activePath ?? activeDirectory))
    setPendingReveal({ path: activePath ?? activeDirectory, focus: false })
  }, [activeDirectory, activePath, expand])
  useEffect(() => {
    if (!pendingReveal) return
    const index = rowIndexOf(rows, pendingReveal.path)
    if (index < 0) return
    scrollToRow(index)
    if (pendingReveal.focus) {
      const element = treeRef.current?.querySelector<HTMLElement>(`[data-tree-path="${CSS.escape(rows[index].target.relativePath)}"]`)
      // Non ancora montata: lo scorrimento cambia `start` e l'effetto riprova.
      if (!element) return
      element.focus({ preventScroll: true })
    }
    setPendingReveal(null)
  }, [pendingReveal, rows, scrollToRow, start])
  // Legge le cartelle aperte che mancano dalla cache; una che non si è potuta leggere aspetta un gesto dell'utente.
  useEffect(() => {
    const { directoryLoading, directoryFailed } = useCodeStudioStore.getState()
    for (const folder of tree.missing) {
      const key = `${session.id}:${folder}`
      if (!directoryLoading[key] && !directoryFailed[key]) void loadDirectory(folder)
    }
  }, [loadDirectory, session.id, tree])
  const onToggle = useCallback((entry: GoIDEFileEntry, target: GoIDEFileEntry, open: boolean) => {
    setExpanded((current) => {
      const next = new Set(current)
      if (open) next.add(entry.relativePath)
      else next.delete(entry.relativePath)
      return next
    })
    if (open && useCodeStudioStore.getState().directoryFailed[`${session.id}:${target.relativePath}`]) void loadDirectory(target.relativePath)
  }, [loadDirectory, session.id])

  // Un file di dipendenza attivo è selezionato in External Libraries: qui non resta selezionato il precedente.
  useEffect(() => { if (activeExternalPath) setSelectedPath(null) }, [activeExternalPath])

  useEffect(() => { if (!useCodeStudioStore.getState().directoryEntries[session.id]?.['']) void loadDirectory('') }, [loadDirectory, rootKey, session.id])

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
    // Il menu cambia se la cartella contiene un pom.xml.
    const folder = entry?.relativePath ?? ''
    if ((!entry || entry.directory) && !useCodeStudioStore.getState().directoryEntries[session.id]?.[folder]) void useCodeStudioStore.getState().loadDirectory(folder)
  }, [session.id])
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
  const projectSummary = projectProfile(session.project, { ...IDE_LANGUAGE_NAMES, typescript: 'TS / JS', python: 'PY' }, true).summary
  const hasJava = (session.project.units ?? []).some((unit) => unit.language === 'java')
  const hasPython = (session.project.units ?? []).some((unit) => unit.language === 'python')
  const menuEntries = useCodeStudioStore((state) => state.directoryEntries[session.id]?.[menu?.entry?.relativePath ?? ''])
  const hasMavenPom = !!menuEntries?.some((item) => !item.directory && item.name === 'pom.xml')
  const menuContext = { hasMavenPom, canPaste, vcsAvailable, hasGoModule: (goModules(session.project)).length > 0, hasJava, hasPython, osgi, changedPaths: vcsStatus?.changes.map((change) => change.relativePath) ?? [], remote: isRemoteSessionId(session.id) }

  const selectedIndex = rowIndexOf(rows, selectedPath ?? activePath)
  const selectedParent = rows[selectedIndex]?.parents.slice(-1)[0]
  const guideTone = (folder: string): string => {
    if (folder === selectedParent) return 's'
    if (folder === activeDirectory) return 'a'
    return isActiveDirectoryTrail(folder, activeDirectory) ? 't' : 'n'
  }
  // La riga selezionata (a fuoco, trascinata) resta montata anche fuori dalla finestra: tastiera e trascinamento non la perdono.
  const mounted = Array.from({ length: Math.max(0, end - start) }, (_, offset) => start + offset)
  if (selectedIndex >= 0 && selectedIndex < start) mounted.unshift(selectedIndex)
  if (selectedIndex >= end) mounted.push(selectedIndex)

  // Scorrendo lontano dalla riga a fuoco, le sue vicine non sono montate: la freccia riparte comunque da lì.
  const onTreeKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    if (event.key === 'End' && rows.length > 0 && !event.currentTarget.querySelector('[data-tree-external]')) {
      event.preventDefault()
      setPendingReveal({ path: rows[rows.length - 1].target.relativePath, focus: true })
      return
    }
    const step = { ArrowUp: -1, ArrowDown: 1 }[event.key] ?? 0
    const next = rows[selectedIndex + step]
    const away = selectedIndex >= 0 && (selectedIndex < start || selectedIndex >= end)
    if (!step || !next || !away || event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) { moveTreeFocus(event); return }
    event.preventDefault()
    setPendingReveal({ path: next.target.relativePath, focus: true })
  }

  return (
    <aside aria-label="Project files" className="code-studio-explorer flex h-full min-w-0 flex-col">
      <CodeStudioProjectNavigation project={session.project.name} reveal={activeDirectory === null ? undefined : revealActiveDirectory}
        changes={vcsAvailable ? vcsStatus?.changes.length : undefined} onReview={onReview} onCommand={onCommand} onBookmarks={onBookmarks}
        refreshing={refreshing} refresh={() => void refreshProject()} hide={() => updateLayout({ projectOpen: false })}>
        <CodeStudioExplorerToolbar compact folder={creationFolder} hasJava={hasJava} onCreate={(action) => { setRootOpen(true); setPathRequest({ action, target: creationFolder }) }}
          onCollapse={() => { setCollapseEpoch(value => value + 1); setExpanded(new Set()); setRootOpen(false); setSelectedPath(''); setCreationFolder('') }} />
        <button type="button" onClick={() => void toggleShowIgnored()} aria-pressed={showIgnored} aria-label="Show ignored folders"
          title={showIgnored ? 'Hide ignored folders' : 'Show ignored folders (.git, vendor, node_modules, build output)'}><ListFilter size={15} /></button>
      </CodeStudioProjectNavigation>
      <div ref={treeRef} onFocusCapture={(event) => {
        const row = (event.target as HTMLElement).closest<HTMLElement>('[role="treeitem"]')
        // Le righe delle dipendenze non sono cartelle del progetto: non spostano selezione e cartella di creazione.
        if (!row || row.dataset.treeExternal !== undefined) return
        const path = row.dataset.treePath ?? ''
        setSelectedPath(path)
        setCreationFolder(row.dataset.treeDirectory === 'true' ? path : parentOf(path))
      }} role="tree" aria-label="Project files" tabIndex={0} onKeyDown={onTreeKeyDown} className="min-h-0 flex-1 overflow-auto px-2 py-1" onDragOver={(event) => { event.preventDefault(); event.dataTransfer.dropEffect = 'move' }} onDrop={(event) => {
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
          {!isRemoteSessionId(session.id) && <GitActivity path={session.project.rootPath} watch compact />}
          {unitLabels[''] && <span className="gs-unit-language ml-auto" title={`Build unit: ${unitLabels['']}`}>{shortUnitLabel(unitLabels[''])}</span>}
          {unitLabels[''] && <button type="button" tabIndex={-1} aria-label={`Run ${session.project.name}`} title={`Run ${session.project.name}`} onClick={(event) => { event.stopPropagation(); runUnitFromTree(session.id, '') }} className="grid h-5 w-5 shrink-0 place-items-center rounded text-success hover:bg-surface-3"><Play size={11} fill="currentColor" /></button>}
        </div>
        <div ref={listRef} role="none" className="code-studio-tree-rows" style={{ height: rows.length * rowHeight }}>
          {mounted.map((index) => {
            const { entry, target, name, depth, open, parents } = rows[index]
            const path = entry.relativePath
            const activeRow = entry.directory && path === activeDirectory
            return <ProjectRow key={path} sessionId={session.id} entry={entry} targetEntry={target} displayName={name} depth={depth} open={open} top={index * rowHeight}
              guides={parents.map(guideTone).join('')} selected={index === selectedIndex} activeDirectoryRow={activeRow} activeTrailRow={entry.directory && !activeRow && isActiveDirectoryTrail(path, activeDirectory)}
              dropping={dropTarget === path} mark={marks.get(path)} directoryMark={entry.directory ? directoryMarks[path] : undefined} unitLanguage={entry.directory ? unitLabels[path] : undefined}
              onToggle={onToggle} onContext={onContext} onKey={onKey} onMove={onMove} setDropTarget={setDropTarget} />
          })}
        </div>
        {rootOpen && rootLoaded && rows.length === 0 && <p className="px-4 py-3 text-[11px] text-text-4">This folder is empty.</p>}
        <CodeStudioExternalLibraries key={session.id} session={session} activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
        <CodeStudioJavaLibraries key={`java:${session.id}`} session={session} activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
        <CodeStudioLanguageLibraries key={`python:${session.id}`} session={session} language="python" activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
        <CodeStudioLanguageLibraries key={`native:${session.id}`} session={session} language="native" activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
        <CodeStudioLanguageLibraries key={`blood:${session.id}`} session={session} language="blood" activeExternalPath={activeExternalPath} collapseEpoch={collapseEpoch} />
      </div>
      <div className="gs-project-summary" title={projectSummary}>{projectSummary}</div>
      {menu && <ContextMenu appearance="studio" x={menu.x} y={menu.y} items={buildTreeMenu(menu.entry, { ...menuContext, unitLanguage: !menu.entry || menu.entry.directory ? unitLabels[menu.entry?.relativePath ?? ''] : undefined })} onSelect={selectMenuItem} onClose={() => setMenu(null)} />}
      <CodeStudioPathDialog sessionId={session.id} request={pathRequest} onClose={() => setPathRequest(null)} />
      {diffPath && <CodeStudioModal open size="full" tall title={`Diff · ${diffPath}`} onClose={() => setDiffPath(null)}>
        <Suspense fallback={null}><FileDiff sessionId={session.id} relativePath={diffPath} /></Suspense>
      </CodeStudioModal>}
      {compareRequest && <Suspense fallback={null}><CodeStudioCompareDialog sessionId={session.id} sourcePath={compareRequest.path} sourceDirectory={compareRequest.directory} onClose={() => setCompareRequest(null)} /></Suspense>}
      <CodeStudioGistDialog sessionId={session.id} relativePath={gistRequest} onClose={() => setGistRequest(null)} />
    </aside>
  )
})
