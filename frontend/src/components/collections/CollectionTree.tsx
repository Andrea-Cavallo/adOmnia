import { useContext, useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { TreeInteraction, treeSessions, useTreeInteraction } from './useTreeInteraction'
import { QUICK_REQUESTS_COLLECTION_ID, useCollectionsStore } from '@/stores/collections'
import { locateNode } from '@/lib/collectionMoves'
import {
  ChevronRight,
  Code,
  Copy,
  Download,
  Folder,
  FolderOpen,
  FolderPlus,
  GripVertical,
  Link,
  Layers,
  Plus,
  Search,
  Trash2,
  Upload,
  UploadCloud,
  X,
  Cable,
  Gauge,
} from 'lucide-react'
import type { Collection, FolderItem, HttpMethod, RequestItem, TreeNode } from '@/lib/types'
import { methodLabel } from '@/lib/protocolModules'
import { cn } from '@/lib/utils'
import { useUiTranslation } from '@/lib/uiI18n'
import { Prompt } from '@/components/ui/prompt'
import { CollectionFolderDialog } from './CollectionFolderDialog'
import { ImportScriptsConsentDialog } from './ImportScriptsConsentDialog'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DialogOverlay, DialogContent, DialogHeader, DialogBody } from '@/components/ui/dialog'
import { copyToClipboard, generateCode } from '@/lib/codegen'
import { findTreeNode } from '@/lib/workspaceSplit'
import {
  cloneCollection,
  importCollectionsFromText,
  type ExportFormat,
} from '@/lib/collectionTransfer'
import { exportCollectionInBackground } from '@/lib/collectionExport'
import { droppedOutsideWindow, exportToDesktop } from '@/lib/dragOutExport'
import { showEntityNotice } from '@/lib/entities/notice'
import { httpRequestsOf, prepareLoadTests } from '@/lib/loadTestPrepare'
import { rememberScenarioFolder, scenarioFolder } from '@/lib/loadtest-api'
import { pickFolder } from '@/lib/fileDialogs'
import type { CollectionExportJob } from '@/lib/collectionExport.worker'

interface CollectionTreeProps {
  collections: Collection[]
  /** The WebSocket module: only WebSocket requests exist here, so HTTP actions are hidden. */
  /** In a protocol module: the one kind of item its menus create ("New WebSocket", "New gRPC call"). */
  newItem?: { method: HttpMethod; label: string }
  activeRequestId: string | null
  onOpenRequest: (request: RequestItem, collectionId: string, preview?: boolean) => void
  onNewRequest: (method?: HttpMethod) => string | null
  onDeleteCollection: (id: string) => void
  onDeleteNode: (collectionId: string, nodeId: string) => void
  onAddCollection: () => void
  onRenameCollection: (id: string, name: string) => void
  onRenameNode: (collectionId: string, nodeId: string, name: string) => void
  onAddFolder: (collectionId: string, parentId: string | null, name: string) => void
  onDuplicateRequest: (collectionId: string, request: RequestItem) => void
  onDuplicateNode: (collectionId: string, nodeId: string) => TreeNode | null
  onAddRequestToFolder: (collectionId: string, parentId: string | null, method?: HttpMethod) => string | null
  onImportCollection: (collection: Collection) => void
  workspaceTargets: Array<{ id: string; name: string }>
  onMoveCollectionToWorkspace: (collectionId: string, workspaceId: string) => void
  onReorderCollections: (fromId: string, toId: string) => void
  onMoveNode: (collectionId: string, nodeId: string, targetCollectionId: string, targetParentId: string | null, targetIndex: number) => void
}

const METHOD_COLORS: Record<string, string> = {
  GET: 'text-method-get',
  QUERY: 'text-info',
  POST: 'text-method-post',
  PUT: 'text-method-put',
  PATCH: 'text-method-patch',
  DELETE: 'text-method-delete',
  HEAD: 'text-method-head',
  OPTIONS: 'text-method-head',
  WS: 'text-info',
  GRPC: 'text-method-patch',
  SOAP: 'text-info',
}

type DragPayload =
  | { type: 'collection'; collectionId: string }
  | { type: 'node'; collectionId: string; nodeId: string; nodeType: TreeNode['type'] }

type DropPosition = 'before' | 'inside' | 'after'

type ContextTarget =
  // Right-clicking the empty tree area is still a real target: it is where the
  // "create something here" actions belong.
  | { kind: 'panel'; x: number; y: number }
  | { kind: 'collection'; collection: Collection; x: number; y: number }
  | { kind: 'folder'; collectionId: string; node: FolderItem; x: number; y: number }
  | { kind: 'request'; collectionId: string; node: RequestItem; x: number; y: number }

/** Everything the tree can act on. The empty-panel menu has no such subject. */
type ItemContextTarget = Exclude<ContextTarget, { kind: 'panel' }>

function countRequests(nodes: TreeNode[]): number {
  return nodes.reduce((count, node) => count + (node.type === 'request' ? 1 : countRequests(node.children)), 0)
}

function requestMatchesQuery(node: RequestItem, lower: string): boolean {
  if (node.name.toLowerCase().includes(lower)) return true
  if (node.url.toLowerCase().includes(lower)) return true
  if (node.headers?.some((h) => h.key.toLowerCase().includes(lower) || h.value.toLowerCase().includes(lower))) return true
  if (node.params?.some((p) => p.key.toLowerCase().includes(lower) || p.value.toLowerCase().includes(lower))) return true
  const body = node.bodies?.[node.activeBodyIdx ?? 0]
  if (body?.raw?.toLowerCase().includes(lower)) return true
  if (body?.form?.some((f) => f.key.toLowerCase().includes(lower) || f.value.toLowerCase().includes(lower))) return true
  if (node.description?.toLowerCase().includes(lower)) return true
  return false
}

/** Returns a short hint string if the match is NOT in name/url, so the user knows why it appeared. */
function getMatchHint(node: RequestItem, lower: string): string | null {
  if (node.name.toLowerCase().includes(lower) || node.url.toLowerCase().includes(lower)) return null
  const hdr = node.headers?.find((h) => h.key.toLowerCase().includes(lower) || h.value.toLowerCase().includes(lower))
  if (hdr) return `hdr:${hdr.key || hdr.value}`
  const param = node.params?.find((p) => p.key.toLowerCase().includes(lower) || p.value.toLowerCase().includes(lower))
  if (param) return `param:${param.key || param.value}`
  const body = node.bodies?.[node.activeBodyIdx ?? 0]
  if (body?.form?.length) {
    const f = body.form.find((r) => r.key.toLowerCase().includes(lower) || r.value.toLowerCase().includes(lower))
    if (f) return `form:${f.key || f.value}`
  }
  if (body?.raw?.toLowerCase().includes(lower)) return 'body'
  if (node.description?.toLowerCase().includes(lower)) return 'notes'
  return null
}

function filterTree(nodes: TreeNode[], query: string): TreeNode[] {
  const lower = query.toLowerCase()
  return nodes
    .map((node) => {
      if (node.type === 'folder') {
        const children = filterTree(node.children, query)
        if (children.length || node.name.toLowerCase().includes(lower)) return { ...node, children }
        return null
      }
      return requestMatchesQuery(node as RequestItem, lower) ? node : null
    })
    .filter(Boolean) as TreeNode[]
}

/**
 * Returns the collection and folder IDs that must be expanded to reveal a
 * request. Keeping this separate from the rendered (and potentially filtered)
 * tree ensures selecting a tab can always reveal its saved request.
 */
function expansionPathForRequest(collections: Collection[], requestId: string): string[] {
  const findFolderPath = (nodes: TreeNode[], ancestors: string[]): string[] | null => {
    for (const node of nodes) {
      if (node.type === 'request' && node.id === requestId) return ancestors
      if (node.type === 'folder') {
        const result = findFolderPath(node.children, [...ancestors, node.id])
        if (result) return result
      }
    }
    return null
  }

  for (const collection of collections) {
    const folders = findFolderPath(collection.children, [])
    if (folders) return [collection.id, ...folders]
  }
  return []
}

function listFolders(nodes: TreeNode[]): FolderItem[] {
  const folders: FolderItem[] = []
  for (const node of nodes) {
    if (node.type === 'folder') {
      folders.push(node)
      folders.push(...listFolders(node.children))
    }
  }
  return folders
}

function MoveToFolderDialog({
  open,
  folders,
  onSelect,
  onCancel,
}: {
  open: boolean
  folders: FolderItem[]
  onSelect: (folderId: string | null) => void
  onCancel: () => void
}) {
  const tr = useUiTranslation()
  return (
    <DialogOverlay open={open} onClose={onCancel}>
      <DialogContent size="sm">
        <DialogHeader>
          <span className="text-sm font-semibold text-text-1">{tr('Move to Folder')}</span>
          <button onClick={onCancel} title={tr('Close')} className="text-text-4 hover:text-text-1 transition-colors">
            <X size={16} />
          </button>
        </DialogHeader>
        <DialogBody className="p-0 max-h-64 overflow-y-auto">
          <button
            onClick={() => onSelect(null)}
            className="flex w-full items-center gap-2 px-3 py-2 text-xs text-text-2 hover:bg-surface-2 transition-colors border-b border-border-1"
          >
            <Folder size={12} className="shrink-0 text-text-4" />
            <span className="italic">{tr('Collection Root')}</span>
          </button>
          {folders.length === 0 ? (
            <p className="px-3 py-4 text-xs text-text-4 text-center">{tr('No folders in this collection')}</p>
          ) : (
            folders.map((folder) => (
              <button
                key={folder.id}
                onClick={() => onSelect(folder.id)}
                className="flex w-full items-center gap-2 px-3 py-2 text-xs text-text-2 hover:bg-surface-2 transition-colors"
              >
                <Folder size={12} className="shrink-0 text-accent" />
                {folder.name}
              </button>
            ))
          )}
        </DialogBody>
      </DialogContent>
    </DialogOverlay>
  )
}

function downloadText(filename: string, text: string, type = 'application/json') {
  const blob = new Blob([text], { type })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

function slug(name: string) {
  return name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/(^-|-$)/g, '') || 'collection'
}

function InlineEdit({
  value,
  onCommit,
  onCancel,
}: {
  value: string
  onCommit: (value: string) => void
  onCancel: () => void
}) {
  const [next, setNext] = useState(value)
  const inputRef = useRef<HTMLInputElement>(null)
  // L'input di rinomina compare al posto del nodo: prende il focus al mount.
  useEffect(() => { inputRef.current?.focus() }, [])
  return (
    <input
      ref={inputRef}
      value={next}
      onChange={(event) => setNext(event.target.value)}
      onClick={(event) => event.stopPropagation()}
      onBlur={() => (next.trim() ? onCommit(next.trim()) : onCancel())}
      onKeyDown={(event) => {
        if (event.key === 'Enter') {
          event.preventDefault()
          next.trim() ? onCommit(next.trim()) : onCancel()
        }
        if (event.key === 'Escape') {
          event.preventDefault()
          onCancel()
        }
      }}
      className="min-w-0 flex-1 rounded border border-accent/60 bg-surface-3 px-1 text-xs text-text-1 outline-none"
    />
  )
}

function MenuButton({ children, onClick, danger = false }: { children: ReactNode; onClick: () => void; danger?: boolean }) {
  return (
    <button
      onClick={onClick}
      className={cn(
        'flex w-full items-center gap-2 px-3 py-1.5 text-left text-xs transition-colors hover:bg-surface-2',
        danger ? 'text-error' : 'text-text-3 hover:text-text-1',
      )}
    >
      {children}
    </button>
  )
}

function TreeNodeRow({
  node,
  collection,
  parentId,
  index,
  depth,
  activeRequestId,
  openIds,
  editingId,
  dragPayload,
  dropTarget,
  focusedId,
  query,
  onToggle,
  onOpenRequest,
  onSetEditing,
  onCommitRename,
  onContext,
  onDragStartNode,
  onDropNode,
  onDragOverNode,
  onClearDrop,
  onSetFocused,
}: {
  node: TreeNode
  collection: Collection
  parentId: string | null
  index: number
  depth: number
  activeRequestId: string | null
  openIds: Set<string>
  editingId: string | null
  dragPayload: DragPayload | null
  dropTarget: { id: string; position: DropPosition } | null
  focusedId: string | null
  query: string
  onToggle: (id: string) => void
  onOpenRequest: (request: RequestItem, collectionId: string, preview?: boolean) => void
  onSetEditing: (id: string | null) => void
  onCommitRename: (collectionId: string, nodeId: string, name: string) => void
  onContext: (target: ContextTarget) => void
  onDragStartNode: (event: React.DragEvent, payload: DragPayload) => void
  onDropNode: (event: React.DragEvent, collectionId: string, node: TreeNode, parentId: string | null, index: number) => void
  onDragOverNode: (event: React.DragEvent, collectionId: string, node: TreeNode) => void
  onClearDrop: () => void
  onSetFocused: (id: string) => void
}) {
  const isFolder = node.type === 'folder'
  const isOpen = isFolder && openIds.has(node.id)
  const interaction = useContext(TreeInteraction)
  const isInvalidDrop = interaction.invalid(node, dropTarget?.position === 'inside')
  const target = dropTarget?.id === node.id ? dropTarget.position : null
  const matchHint = query && !isFolder ? getMatchHint(node as RequestItem, query.toLowerCase()) : null

  return (
    <div>
      <div
        data-node-id={node.id}
        data-collection-request={isFolder ? undefined : 'true'}
        data-request-active={!isFolder && activeRequestId === node.id ? 'true' : undefined}
        role="treeitem"
        tabIndex={-1}
        onKeyDown={() => onSetFocused(node.id)}
        aria-selected={interaction.selected.has(node.id)}
        aria-current={!isFolder && activeRequestId === node.id ? 'page' : undefined}
        aria-expanded={isFolder ? isOpen : undefined}
        draggable={editingId !== node.id}
        onDragStart={(event) => { event.stopPropagation(); onDragStartNode(event, { type: 'node', collectionId: collection.id, nodeId: node.id, nodeType: node.type }) }}
        onDragOver={(event) => { event.stopPropagation(); onDragOverNode(event, collection.id, node) }}
        onDrop={(event) => { event.stopPropagation(); onDropNode(event, collection.id, node, parentId, index) }}
        onDragLeave={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) onClearDrop() }}
        onDragEnd={onClearDrop}
        onClick={(event) => { onSetFocused(node.id); if (editingId === node.id) return; if (!isFolder && interaction.select(event, node.id)) return; isFolder ? onToggle(node.id) : onOpenRequest(node as RequestItem, collection.id, true) }}
        onDoubleClick={() => { if (!isFolder && editingId !== node.id) onOpenRequest(node as RequestItem, collection.id, false) }}
        onContextMenu={(event) => {
          event.preventDefault()
          event.stopPropagation()
          onContext(isFolder ? { kind: 'folder', collectionId: collection.id, node: node as FolderItem, x: event.clientX, y: event.clientY } : { kind: 'request', collectionId: collection.id, node: node as RequestItem, x: event.clientX, y: event.clientY })
        }}
        className={cn(
          'group relative flex h-7 items-center gap-1 rounded px-1 text-xs transition-colors',
          activeRequestId === node.id ? 'bg-accent/10 font-medium text-text-1 shadow-[inset_2px_0_0_var(--color-accent)]' : 'text-text-2 hover:bg-surface-2/70',
          target === 'inside' && !isInvalidDrop && 'ring-1 ring-accent/70 bg-accent/10',
          isInvalidDrop && target && 'ring-1 ring-error/60 bg-error/8',
          focusedId === node.id && 'ring-1 ring-inset ring-accent/50',
          interaction.selected.has(node.id) && 'bg-accent/15',
          interaction.dragging.has(node.id) && 'opacity-40',
        )}
        style={{ paddingLeft: depth * 12 + 4 }}
      >
        {target === 'before' && !isInvalidDrop && <span className="absolute left-1 right-1 top-0 h-0.5 rounded bg-accent" />}
        {target === 'after' && !isInvalidDrop && <span className="absolute bottom-0 left-1 right-1 h-0.5 rounded bg-accent" />}
        <GripVertical size={10} className="shrink-0 cursor-grab text-text-4 opacity-0 group-hover:opacity-60" />
        {isFolder ? (
          <>
            <ChevronRight size={12} className={cn('shrink-0 text-text-4 transition-transform', isOpen && 'rotate-90')} />
            <Folder size={13} className="shrink-0 text-text-3" />
          </>
        ) : (
          <span className={cn('w-12 shrink-0 pr-1 text-[9px] font-mono font-bold', METHOD_COLORS[(node as RequestItem).method] ?? 'text-text-3')}>{methodLabel((node as RequestItem).method)}</span>
        )}
        {editingId === node.id ? (
          <InlineEdit
            value={node.name}
            onCommit={(name) => {
              onCommitRename(collection.id, node.id, name)
              onSetEditing(null)
            }}
            onCancel={() => onSetEditing(null)}
          />
        ) : (
          <span
            className="min-w-0 flex-1 truncate"
            onDoubleClick={(event) => { event.stopPropagation(); onSetEditing(node.id) }}
          >
            {node.name}
          </span>
        )}
        {matchHint && (
          <span className="shrink-0 rounded bg-surface-3 px-1 py-0.5 font-mono text-[8px] text-text-4 truncate max-w-[72px]" title={matchHint}>
            {matchHint}
          </span>
        )}
        {isFolder && <span className="text-[10px] text-text-4">{countRequests((node as FolderItem).children)}</span>}
      </div>
      {isFolder && isOpen && (
        <div>
          {(node as FolderItem).children.map((child, childIndex) => (
            <TreeNodeRow
              key={child.id}
              node={child}
              collection={collection}
              parentId={node.id}
              index={childIndex}
              depth={depth + 1}
              activeRequestId={activeRequestId}
              openIds={openIds}
              editingId={editingId}
              dragPayload={dragPayload}
              dropTarget={dropTarget}
              focusedId={focusedId}
              query={query}
              onToggle={onToggle}
              onOpenRequest={onOpenRequest}
              onSetEditing={onSetEditing}
              onCommitRename={onCommitRename}
              onContext={onContext}
              onDragStartNode={onDragStartNode}
              onDropNode={onDropNode}
              onDragOverNode={onDragOverNode}
              onClearDrop={onClearDrop}
              onSetFocused={onSetFocused}
            />
          ))}
        </div>
      )}
    </div>
  )
}

export function CollectionTree({
  collections,
  newItem,
  activeRequestId,
  onOpenRequest,
  onNewRequest,
  onDeleteCollection,
  onDeleteNode,
  onAddCollection,
  onRenameCollection,
  onRenameNode,
  onAddFolder,
  onDuplicateRequest,
  onDuplicateNode,
  onAddRequestToFolder,
  onImportCollection,
  workspaceTargets,
  onMoveCollectionToWorkspace,
  onReorderCollections,
  onMoveNode,
}: CollectionTreeProps) {
  const tr = useUiTranslation()
  const workspaceId = useCollectionsStore(s => s.activeWorkspaceId)
  const savedSession = treeSessions.get(workspaceId)
  const [query, setQuery] = useState(savedSession?.query ?? '')
  const [openIds, setOpenIds] = useState<Set<string>>(() => new Set(savedSession?.open ?? collections.map((c) => c.id)))
  const [editingId, setEditingId] = useState<string | null>(null)
  const [collectionFolder, setCollectionFolder] = useState<{ collectionId: string } | null>(null)
  const [folderPrompt, setFolderPrompt] = useState<{ collectionId: string; parentId: string | null } | null>(null)
  const [moveTarget, setMoveTarget] = useState<{ collectionId: string; requestId: string; folders: FolderItem[] } | null>(null)
  const [importError, setImportError] = useState<string | null>(null)
  // F-6b2decf49b: script embedded di una collection importata in attesa di consenso esplicito.
  const [scriptConsent, setScriptConsent] = useState<{ text: string; count: number; collections: Collection[] } | null>(null)
  const [loadTestNotice, setLoadTestNotice] = useState<{ text: string; tone: 'ok' | 'error' } | null>(null)

  /** One scenario file per HTTP request under these nodes, in the workspace's .adomnia/loadtests. */
  const prepareLoadTestsFor = async (nodes: TreeNode[]) => {
    setContext(null)
    const hydrate = useCollectionsStore.getState().hydratedRequest
    const requests = httpRequestsOf(nodes).map((request) => hydrate(request.id) ?? request)
    if (requests.length === 0) { setLoadTestNotice({ text: tr('No HTTP request here to load test.'), tone: 'error' }); return }
    let folder = scenarioFolder()
    if (!folder) {
      folder = await pickFolder('Workspace folder for load test scenarios (.adomnia/loadtests)')
      if (!folder) return
      rememberScenarioFolder(folder)
    }
    const { saved, failed } = await prepareLoadTests(folder, requests)
    setLoadTestNotice({
      tone: failed.length ? 'error' : 'ok',
      text: `${tr('Prepared')} ${saved.length} ${tr('load tests in')} ${folder}/.adomnia/loadtests (10 VUs · 30 s · p95 < 1000 ms · errors < 1%). ${tr('Open a request → Load test to tune and run them, or run them in CI with adomnia stress.')}${failed.length ? ` ${tr('Failed')}: ${failed.join('; ')}` : ''}`,
    })
  }
  const openLoadTest = (request: RequestItem, collectionId: string) => {
    setContext(null)
    onOpenRequest(request, collectionId)
    // MainArea opens the drawer once the tab is active.
    window.setTimeout(() => document.dispatchEvent(new CustomEvent('adomnia:open-load-test')), 0)
  }
  const [exporting, setExporting] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<ItemContextTarget | null>(null)
  const [selectedCollectionIds, setSelectedCollectionIds] = useState<Set<string>>(() => new Set())
  const [bulkDeleteOpen, setBulkDeleteOpen] = useState(false)
  const [context, setContext] = useState<ContextTarget | null>(null)
  const [menuPos, setMenuPos] = useState<{ left: number; top: number } | null>(null)
  const [dragPayload, setDragPayload] = useState<DragPayload | null>(null)
  const [dropTarget, setDropTarget] = useState<{ id: string; position: DropPosition } | null>(null)
  const [focusedId, setFocusedId] = useState<string | null>(savedSession?.focused ?? null)
  const fileInputRef = useRef<HTMLInputElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)
  const searchInputRef = useRef<HTMLInputElement>(null)
  const treeRef = useRef<HTMLDivElement>(null)
  const interaction = useTreeInteraction(collections, treeRef, id => setOpenIds(current => current.has(id) ? current : new Set([...current, id])))
  const sessionRef = useRef({ open: [...openIds], query, focused: focusedId, scroll: savedSession?.scroll ?? 0 })
  sessionRef.current = { ...sessionRef.current, open: [...openIds], query, focused: focusedId }
  useLayoutEffect(() => {
    if (treeRef.current) treeRef.current.scrollTop = savedSession?.scroll ?? 0
    return () => { treeSessions.set(workspaceId, sessionRef.current) }
  }, [])
  const knownCollections = useRef(new Set(collections.map(c => c.id)))
  const initialReveal = useRef(!!savedSession)
  const initialScroll = useRef(!!savedSession)
  const initialFocus = useRef(!!savedSession)

  // Focus the request search on Cmd/Ctrl+Shift+F (dispatched by the global shortcuts hook).
  useEffect(() => {
    const focusSearch = () => { searchInputRef.current?.focus(); searchInputRef.current?.select() }
    document.addEventListener('adomnia:focus-search', focusSearch)
    return () => document.removeEventListener('adomnia:focus-search', focusSearch)
  }, [])

  useEffect(() => {
    setOpenIds((current) => {
      const next = new Set(current)
      for (const collection of collections) if (!knownCollections.current.has(collection.id)) next.add(collection.id)
      knownCollections.current = new Set(collections.map(c => c.id))
      return next
    })
  }, [collections])

  // A request may live several folders deep. Whenever its tab becomes active,
  // expand its complete path so the highlighted source request is immediately
  // visible in the sidebar.
  useEffect(() => {
    if (initialReveal.current) { initialReveal.current = false; return }
    if (!activeRequestId) return
    const path = expansionPathForRequest(collections, activeRequestId)
    if (path.length === 0) return
    setOpenIds((current) => {
      const next = new Set(current)
      let changed = false
      for (const id of path) {
        if (!next.has(id)) {
          next.add(id)
          changed = true
        }
      }
      return changed ? next : current
    })
  }, [activeRequestId])

  // Once the path is open, keep the active request in the visible viewport.
  // An active search is intentionally preserved; clearing it is the user's
  // choice, and the request is revealed again as soon as the search is cleared.
  useEffect(() => {
    if (initialScroll.current) { initialScroll.current = false; return }
    if (!activeRequestId || query.trim()) return
    const frame = requestAnimationFrame(() => {
      const requestRow = treeRef.current?.querySelector<HTMLElement>(`[data-node-id="${CSS.escape(activeRequestId)}"]`)
      requestRow?.scrollIntoView({ block: 'nearest' })
    })
    return () => cancelAnimationFrame(frame)
  }, [activeRequestId, query])

  useEffect(() => {
    if (!context) return
    const close = (event: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) setContext(null)
    }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [context])

  useEffect(() => {
    if (!importError) return
    const timer = setTimeout(() => setImportError(null), 4000)
    return () => clearTimeout(timer)
  }, [importError])

  // Keep the context menu fully inside the viewport: after it mounts, measure it
  // and shift left/up so the bottom (Delete) is never clipped off-screen.
  useLayoutEffect(() => {
    if (!context) {
      setMenuPos(null)
      return
    }
    const el = menuRef.current
    if (!el) return
    const rect = el.getBoundingClientRect()
    const pad = 8
    const left = Math.max(pad, Math.min(context.x, window.innerWidth - rect.width - pad))
    const top = Math.max(pad, Math.min(context.y, window.innerHeight - rect.height - pad))
    setMenuPos({ left, top })
  }, [context])

  // Drop collections from the selection once they no longer exist.
  useEffect(() => {
    setSelectedCollectionIds((prev) => {
      if (prev.size === 0) return prev
      const live = new Set(collections.map((c) => c.id))
      const next = new Set([...prev].filter((id) => live.has(id)))
      return next.size === prev.size ? prev : next
    })
  }, [collections])

  const clearSelection = () => setSelectedCollectionIds(new Set())

  const deleteSelectedCollections = () => {
    for (const id of selectedCollectionIds) onDeleteCollection(id)
    clearSelection()
    setBulkDeleteOpen(false)
  }

  const filtered = useMemo(() => {
    const regularCollections = collections.filter((collection) => collection.id !== QUICK_REQUESTS_COLLECTION_ID)
    if (!query.trim()) return regularCollections
    return regularCollections
      .map((collection) => ({ ...collection, children: filterTree(collection.children, query) }))
      .filter((collection) => collection.name.toLowerCase().includes(query.toLowerCase()) || collection.children.length)
  }, [collections, query])

  const quickRequests = useMemo(() => {
    const quickCollection = collections.find((collection) => collection.id === QUICK_REQUESTS_COLLECTION_ID)
    if (!quickCollection) return []
    return query.trim() ? filterTree(quickCollection.children, query) : quickCollection.children
  }, [collections, query])
  const quickRequestCollection = collections.find((collection) => collection.id === QUICK_REQUESTS_COLLECTION_ID)

  type FlatItem = { id: string; kind: 'collection' | 'folder' | 'request'; collectionId: string; parentId: string | null; data: Collection | TreeNode }

  const flatItems = useMemo(() => {
    const items: FlatItem[] = []
    const addNodes = (nodes: TreeNode[], collectionId: string, parentId: string | null) => {
      for (const node of nodes) {
        items.push({ id: node.id, kind: node.type === 'folder' ? 'folder' : 'request', collectionId, parentId, data: node })
        if (node.type === 'folder' && openIds.has(node.id)) addNodes((node as FolderItem).children, collectionId, node.id)
      }
    }
    if (quickRequestCollection) addNodes(quickRequests, quickRequestCollection.id, null)
    for (const col of filtered) {
      items.push({ id: col.id, kind: 'collection', collectionId: col.id, parentId: null, data: col })
      if (openIds.has(col.id)) addNodes(col.children, col.id, col.id)
    }
    return items
  }, [filtered, openIds, quickRequestCollection, quickRequests])

  // Auto-scroll focused item into view
  useEffect(() => {
    if (initialFocus.current) { initialFocus.current = false; return }
    if (!focusedId) return
    const el = treeRef.current?.querySelector<HTMLElement>(`[data-node-id="${CSS.escape(focusedId)}"]`)
    el?.scrollIntoView({ block: 'nearest' })
    el?.focus()
  }, [focusedId])

  const toggle = (id: string) => {
    setOpenIds((current) => {
      const next = new Set(current)
      next.has(id) ? next.delete(id) : next.add(id)
      return next
    })
  }

  const handleTreeKeyDown = (event: React.KeyboardEvent) => {
    if (editingId) return
    const idx = focusedId ? flatItems.findIndex((i) => i.id === focusedId) : -1
    const current = flatItems[idx] ?? null
    if (event.key === 'Escape') { event.preventDefault(); interaction.clear(); interaction.finish(); setDragPayload(null); clearDrop(); return }
    if (event.key === ' ' && (event.ctrlKey || event.metaKey) && current?.kind === 'request') { event.preventDefault(); interaction.select(event, current.id); return }
    switch (event.key) {
      case 'ArrowDown': {
        event.preventDefault()
        const next = flatItems[idx + 1] ?? (idx < 0 ? flatItems[0] : null)
        if (next) setFocusedId(next.id)
        break
      }
      case 'ArrowUp': {
        event.preventDefault()
        if (idx < 0 && flatItems.length > 0) { setFocusedId(flatItems[0].id); break }
        if (idx > 0) setFocusedId(flatItems[idx - 1].id)
        break
      }
      case 'ArrowRight': {
        event.preventDefault()
        if (current && (current.kind === 'collection' || current.kind === 'folder') && !openIds.has(current.id)) toggle(current.id)
        else if (current && flatItems[idx + 1]?.parentId === current.id) setFocusedId(flatItems[idx + 1].id)
        break
      }
      case 'ArrowLeft': {
        event.preventDefault()
        if (current && (current.kind === 'collection' || current.kind === 'folder') && openIds.has(current.id)) toggle(current.id)
        else if (current?.parentId) setFocusedId(current.parentId)
        break
      }
      case 'Home': {
        event.preventDefault()
        if (flatItems.length > 0) setFocusedId(flatItems[0].id)
        break
      }
      case 'End': {
        event.preventDefault()
        if (flatItems.length > 0) setFocusedId(flatItems[flatItems.length - 1].id)
        break
      }
      case 'Enter':
      case ' ': {
        event.preventDefault()
        if (!current) { if (flatItems.length > 0) setFocusedId(flatItems[0].id); break }
        if (current.kind === 'request') onOpenRequest(current.data as RequestItem, current.collectionId)
        else toggle(current.id)
        break
      }
      case 'F2': {
        event.preventDefault()
        if (current) setEditingId(current.id)
        break
      }
      case 'ContextMenu':
      case 'F10': {
        if (event.key === 'F10' && !event.shiftKey) break
        event.preventDefault()
        if (!current) break
        const rect = document.querySelector(`[data-node-id="${CSS.escape(current.id)}"]`)?.getBoundingClientRect()
        const x = rect?.left ?? 0
        const y = rect?.bottom ?? 0
        if (current.kind === 'collection') {
          setContext({ kind: 'collection', collection: current.data as Collection, x, y })
        } else if (current.kind === 'folder') {
          setContext({ kind: 'folder', collectionId: current.collectionId, node: current.data as FolderItem, x, y })
        } else {
          setContext({ kind: 'request', collectionId: current.collectionId, node: current.data as RequestItem, x, y })
        }
        break
      }
      case 'Delete': {
        event.preventDefault()
        if (selectedCollectionIds.size > 0) { setBulkDeleteOpen(true); break }
        if (!current) break
        if (current.kind === 'collection') setDeleteTarget({ kind: 'collection', collection: current.data as Collection, x: 0, y: 0 })
        else if (current.kind === 'folder') setDeleteTarget({ kind: 'folder', collectionId: current.collectionId, node: current.data as FolderItem, x: 0, y: 0 })
        else setDeleteTarget({ kind: 'request', collectionId: current.collectionId, node: current.data as RequestItem, x: 0, y: 0 })
        break
      }
    }
  }

  const importCollectionList = (list: Collection[]) => {
    for (const collection of list) {
      const exists = collections.some((current) => current.name === collection.name)
      onImportCollection(exists ? cloneCollection(collection, `${collection.name} Import`) : collection)
    }
  }

  const handleImport = async (file: File | undefined) => {
    if (!file) return
    try {
      const text = await file.text()
      // Senza consenso esplicito importCollectionsFromText rimuove gli script embedded:
      // se ce ne sono, chiediamo prima se installarli (ImportScriptsConsentDialog).
      const result = importCollectionsFromText(text, 'auto')
      if (result.scriptCount > 0) setScriptConsent({ text, count: result.scriptCount, collections: result.collections })
      else importCollectionList(result.collections)
    } catch (err) {
      setImportError(err instanceof Error ? err.message : 'Import failed')
    } finally {
      if (fileInputRef.current) fileInputRef.current.value = ''
    }
  }

  const runExport = async (filename: string, job: CollectionExportJob, type?: string) => {
    if (exporting) return
    setExporting(true)
    setContext(null)
    try {
      downloadText(filename, await exportCollectionInBackground(job), type)
    } catch (error) {
      setImportError(error instanceof Error ? error.message : 'Collection export failed')
    } finally {
      setExporting(false)
    }
  }

  // Export paths always read the hydrated model: preview tree stubs carry no
  // request contents and must never be written to a file.
  const exportSource = (): Collection[] => {
    useCollectionsStore.getState().hydrateNow()
    return useCollectionsStore.getState().collections
  }

  const exportCollection = (collection: Collection, format: ExportFormat) => {
    const full = exportSource().find((item) => item.id === collection.id) ?? collection
    void runExport(`${slug(full.name)}.${format}.json`, { kind: 'collection', collection: full, format })
  }

  // Dragged out of the window onto the desktop: the adOmnia export lands on the Desktop, like a file.
  const exportCollectionToDesktop = async (collection: Collection) => {
    const full = exportSource().find((item) => item.id === collection.id) ?? collection
    try {
      const text = await exportCollectionInBackground({ kind: 'collection', collection: full, format: 'adomnia' })
      const path = await exportToDesktop(`${slug(full.name)}.adomnia.json`, text)
      showEntityNotice(`${full.name} exported to the Desktop · ${path}`)
    } catch (error) {
      setImportError(error instanceof Error ? error.message : 'Could not export the collection to the Desktop')
    }
  }

  const exportCollectionOASYaml = (collection: Collection) => {
    const full = exportSource().find((item) => item.id === collection.id) ?? collection
    void runExport(`${slug(full.name)}.openapi.yaml`, { kind: 'oas-yaml', collection: full }, 'text/yaml')
  }

  const exportNode = (collectionId: string, node: TreeNode, format: ExportFormat) => {
    const hydrated = exportSource()
    const collection = hydrated.find((item) => item.id === collectionId)
    if (!collection) return
    const full = findTreeNode(hydrated, node.id) ?? node
    void runExport(`${slug(full.name)}.${format}.json`, { kind: 'node', collection, node: full, format })
  }

  const exportAll = (format: ExportFormat) => {
    void runExport(`adomnia-collections.${format}.json`, { kind: 'all', collections: exportSource(), format })
  }

  const openMoveDialog = (collectionId: string, requestId: string) => {
    const collection = collections.find((item) => item.id === collectionId)
    if (!collection) return
    setMoveTarget({ collectionId, requestId, folders: listFolders(collection.children) })
    setContext(null)
  }

  const handleMoveSelect = (folderId: string | null) => {
    if (!moveTarget) return
    const { collectionId, requestId, folders } = moveTarget
    const collection = collections.find((c) => c.id === collectionId)
    if (!collection) return
    const folder = folderId ? folders.find((f) => f.id === folderId) ?? null : null
    onMoveNode(collectionId, requestId, collectionId, folderId, folder ? folder.children.length : collection.children.length)
    setMoveTarget(null)
  }

  const dragPosition = (event: React.DragEvent, node: TreeNode): DropPosition => {
    const rect = (event.currentTarget as HTMLElement).getBoundingClientRect()
    const offset = event.clientY - rect.top
    if (node.type === 'folder' && offset > rect.height * 0.28 && offset < rect.height * 0.72) return 'inside'
    return offset < rect.height / 2 ? 'before' : 'after'
  }

  const startDrag = (event: React.DragEvent, payload: DragPayload) => {
    if (payload.type === 'node') interaction.start(event, payload.nodeId)
    setDragPayload(payload)
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('application/json', JSON.stringify(payload))
  }

  const clearDrop = () => { setDropTarget(null); interaction.over(null) }

  const handleNodeDragOver = (event: React.DragEvent, _collectionId: string, node: TreeNode) => {
    if (!dragPayload || dragPayload.type !== 'node') return
    event.preventDefault()
    const position = dragPosition(event, node)
    const invalid = interaction.invalid(node, position === 'inside')
    event.dataTransfer.dropEffect = invalid ? 'none' : 'move'
    interaction.over(!invalid && position === 'inside' && node.type === 'folder' ? node.id : null)
    setDropTarget(current => current?.id === node.id && current.position === position ? current : { id: node.id, position })
  }

  const handleNodeDrop = (event: React.DragEvent, targetCollectionId: string, node: TreeNode, _parentId: string | null, _index: number) => {
    event.preventDefault()
    if (!dragPayload || dragPayload.type !== 'node') return
    const position = dropTarget?.id === node.id ? dropTarget.position : dragPosition(event, node)
    if (interaction.invalid(node, position === 'inside')) { interaction.finish(); setDragPayload(null); clearDrop(); return }
    const real = locateNode(collections, node.id)
    if (!real) return
    if (position === 'inside' && node.type === 'folder') {
      interaction.move(targetCollectionId, node.id, real.node.type === 'folder' ? real.node.children.length : 0)
      setOpenIds((current) => new Set([...current, node.id]))
    } else {
      interaction.move(targetCollectionId, real.parentId, position === 'before' ? real.index : real.index + 1)
    }
    setDragPayload(null)
    setDropTarget(null)
  }

  const handleCollectionDrop = (event: React.DragEvent, collection: Collection, index: number) => {
    event.preventDefault()
    if (!dragPayload) return
    if (dragPayload.type === 'collection') {
      if (dragPayload.collectionId !== collection.id) onReorderCollections(dragPayload.collectionId, collection.id)
    } else {
      interaction.move(collection.id, null, collections.find(c => c.id === collection.id)?.children.length ?? index)
    }
    setDragPayload(null)
    setDropTarget(null)
  }

  const contextExportMenu = (target: ItemContextTarget) => (
    <div className="border-t border-border-1 py-1">
      {(['adomnia', 'postman', 'insomnia', 'bruno', 'openapi', 'swagger2'] as ExportFormat[]).map((format) => (
        <MenuButton
          key={format}
          onClick={() => target.kind === 'collection' ? exportCollection(target.collection, format) : exportNode(target.collectionId, target.node, format)}
        >
          <Download size={12} /> Export {format === 'openapi' ? 'OpenAPI 3' : format === 'swagger2' ? 'Swagger 2.0' : format}
        </MenuButton>
      ))}
      {target.kind === 'collection' && (
        <MenuButton onClick={() => exportCollectionOASYaml(target.collection)}>
          <Download size={12} /> Export OpenAPI 3 (YAML)
        </MenuButton>
      )}
    </div>
  )

  return (
    <TreeInteraction.Provider value={interaction}>
    <div data-collection-tree className="relative flex min-h-0 flex-1 flex-col">
      <div data-collections-toolbar className="flex h-9 flex-shrink-0 items-center gap-1 border-b border-border-1 bg-surface-1/35 px-2">
        <span className="flex-1 text-[10px] font-semibold uppercase tracking-wider text-text-3">{tr('Collections')}</span>
        <input ref={fileInputRef} type="file" accept=".json,.yaml,.yml,.bru" className="hidden" onChange={(event) => void handleImport(event.target.files?.[0])} />
        <button onClick={() => fileInputRef.current?.click()} title={tr('Import Postman, Insomnia, Bruno, adOmnia or OpenAPI')} className="grid h-6 w-6 place-items-center rounded text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1">
          <Upload size={14} />
        </button>
        <button onClick={() => exportAll('adomnia')} disabled={exporting} title={exporting ? 'Exporting collections' : tr('Export all collections')} className="grid h-6 w-6 place-items-center rounded text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1 disabled:opacity-50">
          <Download size={14} className={exporting ? 'animate-pulse' : undefined} />
        </button>
        <button
          onClick={() => {
            const collectionId = onNewRequest(newItem?.method)
            if (collectionId) setOpenIds((current) => new Set(current).add(collectionId))
          }}
          title={newItem ? newItem.label : tr('New request')}
          className="grid h-6 w-6 place-items-center rounded text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1"
        >
          <Plus size={14} />
        </button>
        <button onClick={onAddCollection} title={tr('New collection')} className="grid h-6 w-6 place-items-center rounded text-text-3 transition-colors hover:bg-surface-2 hover:text-text-1">
          <FolderPlus size={14} />
        </button>
      </div>

      <div className="px-2 py-1.5">
        <div className="flex h-7 items-center gap-1.5 rounded border border-border-2 bg-surface-2 px-2">
          <Search size={12} className="text-text-4" />
          <input ref={searchInputRef} className="flex-1 bg-transparent text-xs text-text-1 outline-none placeholder:text-text-4" placeholder={tr('Search requests...')} value={query} onChange={(event) => setQuery(event.target.value)} />
        </div>
      </div>

      {selectedCollectionIds.size > 0 && (
        <div className="flex items-center gap-2 border-b border-border-1 bg-accent/5 px-2 py-1.5">
          <span className="flex-1 text-[11px] font-medium text-text-2">
            {selectedCollectionIds.size} {tr('collections')} {tr('selected')}
          </span>
          <button
            onClick={() => setBulkDeleteOpen(true)}
            className="flex items-center gap-1 rounded bg-error/15 px-2 py-1 text-[11px] font-medium text-error hover:bg-error/25 transition-colors"
          >
            <Trash2 size={12} /> {tr('Delete')}
          </button>
          <button
            onClick={clearSelection}
            className="rounded px-2 py-1 text-[11px] text-text-3 hover:bg-surface-2 hover:text-text-1 transition-colors"
          >
            {tr('Clear')}
          </button>
        </div>
      )}

      <div
        ref={treeRef}
        role="tree"
        aria-multiselectable="true"
        onScroll={event => { sessionRef.current.scroll = event.currentTarget.scrollTop }}
        onDragOverCapture={interaction.scroll}
        onDragLeave={event => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) { interaction.stopScroll(); clearDrop() } }}
        onDragEnd={() => { interaction.finish(); setDragPayload(null); clearDrop() }}
        aria-label={tr('Collections')}
        className="flex-1 overflow-y-auto px-1 pb-2 outline-none focus-visible:ring-2 focus-visible:ring-inset focus-visible:ring-accent"
        tabIndex={0}
        onKeyDown={handleTreeKeyDown}
        onContextMenu={(event) => {
          // Rows stop propagation with their own menu, so reaching here means
          // the click landed on empty space.
          event.preventDefault()
          setMenuPos(null)
          setContext({ kind: 'panel', x: event.clientX, y: event.clientY })
        }}
      >
        {filtered.length === 0 && quickRequests.length === 0 ? (
          <div className="flex flex-col items-center gap-3 px-4 py-8 text-center">
            <div className="grid h-10 w-10 place-items-center rounded-lg border border-dashed border-border-2 bg-surface-1 text-text-3">
              <UploadCloud size={18} />
            </div>
            <div>
              <p className="text-xs font-medium text-text-3">{tr('No collections yet')}</p>
              <p className="mt-1 text-[10px] leading-relaxed text-text-4">
                {tr('Drop Postman, OpenAPI, Insomnia, Bruno, .adomnia or HAR files anywhere in adOmnia.')}
              </p>
            </div>
            <div className="flex items-center gap-2">
              <button onClick={() => fileInputRef.current?.click()} className="text-xs text-accent hover:text-accent-light">{tr('Import file')}</button>
              <span className="text-text-4">/</span>
              <button onClick={onAddCollection} className="text-xs text-accent hover:text-accent-light">{tr('Create collection')}</button>
            </div>
          </div>
        ) : <>
          {quickRequestCollection && quickRequests.map((node, index) => (
            <TreeNodeRow
              key={node.id}
              node={node}
              collection={quickRequestCollection}
              parentId={null}
              index={index}
              depth={0}
              activeRequestId={activeRequestId}
              openIds={openIds}
              editingId={editingId}
              dragPayload={dragPayload}
              dropTarget={dropTarget}
              focusedId={focusedId}
              query={query}
              onToggle={toggle}
              onOpenRequest={onOpenRequest}
              onSetEditing={setEditingId}
              onCommitRename={onRenameNode}
              onContext={setContext}
              onDragStartNode={startDrag}
              onDropNode={handleNodeDrop}
              onDragOverNode={handleNodeDragOver}
              onClearDrop={clearDrop}
              onSetFocused={setFocusedId}
            />
          ))}
          {quickRequests.length > 0 && filtered.length > 0 && <div className="mx-1 my-1 border-t border-border-1" />}
          {filtered.map((collection, collectionIndex) => (
          <div
            key={collection.id}
            className="mt-1 rounded"
            draggable
            onDragStart={(event) => startDrag(event, { type: 'collection', collectionId: collection.id })}
            onDragOver={(event) => {
              if (!dragPayload) return
              event.preventDefault()
              interaction.over(collection.id)
              setDropTarget(current => current?.id === collection.id ? current : { id: collection.id, position: 'inside' })
            }}
            onDrop={(event) => handleCollectionDrop(event, collection, collection.children.length)}
            onDragEnd={(event) => {
              setDragPayload(null); setDropTarget(null)
              if (droppedOutsideWindow(event)) void exportCollectionToDesktop(collection)
            }}
          >
            <div
              data-node-id={collection.id}
              role="treeitem"
              tabIndex={-1}
              onKeyDown={() => setFocusedId(collection.id)}
              aria-selected={focusedId === collection.id}
              aria-expanded={openIds.has(collection.id)}
              onClick={(event) => {
                if (event.ctrlKey || event.metaKey) {
                  event.preventDefault()
                  setFocusedId(collection.id)
                  setSelectedCollectionIds((prev) => {
                    const next = new Set(prev)
                    next.has(collection.id) ? next.delete(collection.id) : next.add(collection.id)
                    return next
                  })
                  return
                }
                if (selectedCollectionIds.size > 0) clearSelection()
                setFocusedId(collection.id)
                toggle(collection.id)
              }}
              onContextMenu={(event) => {
                event.preventDefault()
                event.stopPropagation()
                setContext({ kind: 'collection', collection, x: event.clientX, y: event.clientY })
              }}
              className={cn(
                'group relative flex h-7 cursor-pointer items-center gap-1 rounded px-1 text-xs font-medium text-text-2 hover:bg-surface-2/70 hover:text-text-1',
                dropTarget?.id === collection.id && dragPayload?.type === 'node' && 'ring-1 ring-accent/70 bg-accent/10',
                selectedCollectionIds.has(collection.id) && 'bg-accent/15 text-text-1 ring-1 ring-inset ring-accent/50',
                focusedId === collection.id && !selectedCollectionIds.has(collection.id) && 'ring-1 ring-inset ring-accent/50',
              )}
            >
              {collection.color && <span className="absolute bottom-0.5 left-0 top-0.5 w-[2px] rounded-r" style={{ backgroundColor: collection.color }} />}
              <GripVertical size={11} className="shrink-0 cursor-grab text-text-4 opacity-0 group-hover:opacity-60" />
              <ChevronRight size={12} className={cn('shrink-0 text-text-4 transition-transform', openIds.has(collection.id) && 'rotate-90')} />
              <Folder size={13} className="shrink-0 text-text-3" style={collection.color ? { color: collection.color } : undefined} />
              {editingId === collection.id ? (
                <InlineEdit value={collection.name} onCommit={(name) => { onRenameCollection(collection.id, name); setEditingId(null) }} onCancel={() => setEditingId(null)} />
              ) : (
                <span onDoubleClick={(event) => { event.stopPropagation(); setEditingId(collection.id) }} className="min-w-0 flex-1 truncate">{collection.name}</span>
              )}
              <span className="text-[10px] text-text-4">{countRequests(collection.children)}</span>
            </div>
            {openIds.has(collection.id) && collection.children.map((node, index) => (
              <TreeNodeRow
                key={node.id}
                node={node}
                collection={collection}
                parentId={null}
                index={index}
                depth={1}
                activeRequestId={activeRequestId}
                openIds={openIds}
                editingId={editingId}
                dragPayload={dragPayload}
                dropTarget={dropTarget}
                focusedId={focusedId}
                query={query}
                onToggle={toggle}
                onOpenRequest={onOpenRequest}
                onSetEditing={setEditingId}
                onCommitRename={onRenameNode}
                onContext={setContext}
                onDragStartNode={startDrag}
                onDropNode={handleNodeDrop}
                onDragOverNode={handleNodeDragOver}
                onClearDrop={clearDrop}
                onSetFocused={setFocusedId}
              />
            ))}
            {collectionIndex === filtered.length - 1 && dragPayload?.type === 'node' && collection.children.length === 0 && (
              <button onDragOver={(event) => event.preventDefault()} onDrop={(event) => handleCollectionDrop(event, collection, 0)} className="ml-6 mt-1 h-6 w-[calc(100%-1.5rem)] rounded border border-dashed border-border-2 text-[10px] text-text-4 hover:border-accent hover:text-accent">
                Drop into collection root
              </button>
            )}
          </div>
          ))}
        </>}
      </div>

      <div className="flex items-center gap-2 border-t border-border-1 px-3 py-1.5 text-[10px] text-text-4">
        <span>{collections.reduce((count, collection) => count + countRequests(collection.children), 0)} {tr('requests')}</span>
        {interaction.selected.size > 1 && <button onClick={interaction.clear} className="text-accent">{interaction.selected.size} {tr('selected')} · {tr('Clear')}</button>}
      </div>
      {interaction.notice && <div role="status" className="flex items-center gap-2 border-t border-accent/30 bg-surface-2 p-2 text-xs text-text-1">
        <span className="min-w-0 flex-1 truncate">{interaction.notice.message}</span>
        {interaction.notice.undo && <button className="text-accent" onClick={() => { const ok = interaction.notice?.undo?.(); interaction.setNotice(ok ? null : { message: tr('Undo unavailable after subsequent changes.') }) }}>{tr('Undo')}</button>}
        <button aria-label={tr('Close')} onClick={() => interaction.setNotice(null)}><X size={12} /></button>
      </div>}

      {context && (
        <div ref={menuRef} className="fixed z-50 max-h-[70vh] w-52 overflow-y-auto rounded-md border border-border-1 bg-surface-1 py-1 shadow-xl" style={{ left: menuPos?.left ?? context.x, top: menuPos?.top ?? context.y, visibility: menuPos ? 'visible' : 'hidden' }}>
          {context.kind === 'panel' && (
            <>
              {!newItem && <MenuButton onClick={() => {
                const collectionId = onNewRequest()
                if (collectionId) setOpenIds((current) => new Set(current).add(collectionId))
                setContext(null)
              }}><Plus size={12} /> {tr('New Request')}</MenuButton>}
              {newItem && <MenuButton onClick={() => {
                const collectionId = onNewRequest(newItem.method)
                if (collectionId) setOpenIds((current) => new Set(current).add(collectionId))
                setContext(null)
              }}><Cable size={12} /> {newItem.label}</MenuButton>}
              <MenuButton onClick={() => { onAddCollection(); setContext(null) }}><FolderPlus size={12} /> {tr('New Collection')}</MenuButton>
              <MenuButton onClick={() => { fileInputRef.current?.click(); setContext(null) }}><Upload size={12} /> {tr('Import file')}</MenuButton>
              <MenuButton onClick={() => { exportAll('adomnia'); setContext(null) }}><Download size={12} /> {tr('Export all collections')}</MenuButton>
              <MenuButton onClick={() => { setCollectionFolder({ collectionId: '' }); setContext(null) }}><FolderOpen size={12} /> {tr('Collection folder...')}</MenuButton>
              <div className="border-t border-border-1 py-1">
                <MenuButton onClick={() => { document.dispatchEvent(new CustomEvent('adomnia:open-environments')); setContext(null) }}><Layers size={12} /> {tr('Manage environments')}</MenuButton>
                <MenuButton onClick={() => { setOpenIds(new Set(collections.map((collection) => collection.id))); setContext(null) }}><ChevronRight size={12} /> {tr('Expand all')}</MenuButton>
                <MenuButton onClick={() => { setOpenIds(new Set()); setContext(null) }}><ChevronRight size={12} className="rotate-90" /> {tr('Collapse all')}</MenuButton>
              </div>
            </>
          )}
          {context.kind === 'collection' && (
            <>
              <MenuButton onClick={() => { setEditingId(context.collection.id); setContext(null) }}><Copy size={12} /> {tr('Rename')}</MenuButton>
              <MenuButton onClick={() => { onImportCollection(cloneCollection(context.collection)); setContext(null) }}><Copy size={12} /> {tr('Duplicate')}</MenuButton>
              <MenuButton onClick={() => { setCollectionFolder({ collectionId: context.collection.id }); setContext(null) }}><FolderOpen size={12} /> {tr('Collection folder...')}</MenuButton>
              <MenuButton onClick={() => { setFolderPrompt({ collectionId: context.collection.id, parentId: null }); setContext(null) }}><FolderPlus size={12} /> {tr('New Folder')}</MenuButton>
              {!newItem && <MenuButton onClick={() => { onAddRequestToFolder(context.collection.id, null); setContext(null) }}><Plus size={12} /> {tr('New Request')}</MenuButton>}
              {newItem && <MenuButton onClick={() => { onAddRequestToFolder(context.collection.id, null, newItem.method); setContext(null) }}><Cable size={12} /> {newItem.label}</MenuButton>}
              {workspaceTargets.length > 0 && (
                <div className="border-t border-border-1 py-1">
                  <div className="px-3 py-1 text-[9px] font-semibold uppercase tracking-wider text-text-4">{tr('Move to workspace')}</div>
                  {workspaceTargets.map((workspace) => (
                    <MenuButton
                      key={workspace.id}
                      onClick={() => {
                        onMoveCollectionToWorkspace(context.collection.id, workspace.id)
                        setContext(null)
                      }}
                    >
                      <Layers size={12} /> {workspace.name}
                    </MenuButton>
                  ))}
                </div>
              )}
              {!newItem && <MenuButton onClick={() => void prepareLoadTestsFor(context.collection.children)}><Gauge size={12} /> {tr('Prepare load tests')}</MenuButton>}
              {contextExportMenu(context)}
              <MenuButton danger onClick={() => { setDeleteTarget(context); setContext(null) }}><Trash2 size={12} /> {tr('Delete')}</MenuButton>
            </>
          )}
          {context.kind === 'folder' && (
            <>
              <MenuButton onClick={() => { setEditingId(context.node.id); setContext(null) }}><Copy size={12} /> {tr('Rename')}</MenuButton>
              <MenuButton onClick={() => { onDuplicateNode(context.collectionId, context.node.id); setContext(null) }}><Copy size={12} /> {tr('Duplicate')}</MenuButton>
              <MenuButton onClick={() => { setFolderPrompt({ collectionId: context.collectionId, parentId: context.node.id }); setContext(null) }}><FolderPlus size={12} /> {tr('New Subfolder')}</MenuButton>
              {!newItem && <MenuButton onClick={() => { onAddRequestToFolder(context.collectionId, context.node.id); setOpenIds((s) => { const n = new Set(s); n.add(context.node.id); return n }); setContext(null) }}><Plus size={12} /> {tr('New Request')}</MenuButton>}
              {newItem && <MenuButton onClick={() => { onAddRequestToFolder(context.collectionId, context.node.id, newItem.method); setOpenIds((s) => { const n = new Set(s); n.add(context.node.id); return n }); setContext(null) }}><Cable size={12} /> {newItem.label}</MenuButton>}
              {!newItem && <MenuButton onClick={() => void prepareLoadTestsFor(context.node.children)}><Gauge size={12} /> {tr('Prepare load tests')}</MenuButton>}
              {contextExportMenu(context)}
              <MenuButton danger onClick={() => { setDeleteTarget(context); setContext(null) }}><Trash2 size={12} /> {tr('Delete')}</MenuButton>
            </>
          )}
          {context.kind === 'request' && (
            <>
              <MenuButton onClick={() => { setEditingId(context.node.id); setContext(null) }}><Copy size={12} /> {tr('Rename')}</MenuButton>
              <MenuButton onClick={() => { onDuplicateRequest(context.collectionId, context.node); setContext(null) }}><Copy size={12} /> {tr('Duplicate')}</MenuButton>
              <MenuButton onClick={() => openMoveDialog(context.collectionId, context.node.id)}><FolderPlus size={12} /> {tr('Move to Folder')}</MenuButton>
              <MenuButton onClick={() => { const full = useCollectionsStore.getState().hydratedRequest(context.node.id) ?? context.node; void copyToClipboard(generateCode(full, 'curl')); setContext(null) }}><Code size={12} /> {tr('Copy as cURL')}</MenuButton>
              <MenuButton onClick={() => { void copyToClipboard(context.node.url); setContext(null) }}><Link size={12} /> {tr('Copy URL')}</MenuButton>
              <MenuButton onClick={() => { onOpenRequest(context.node, context.collectionId); setContext(null) }}><Plus size={12} /> {tr('Open in New Tab')}</MenuButton>
              {httpRequestsOf([context.node]).length > 0 && <MenuButton onClick={() => openLoadTest(context.node, context.collectionId)}><Gauge size={12} /> {tr('Load test')}</MenuButton>}
              {contextExportMenu(context)}
              <MenuButton danger onClick={() => { setDeleteTarget(context); setContext(null) }}><Trash2 size={12} /> {tr('Delete')}</MenuButton>
            </>
          )}
        </div>
      )}

      {importError && (
        <div className="absolute bottom-10 left-2 right-2 z-50 flex items-start gap-2 rounded-md border border-error/30 bg-error/15 px-3 py-2 text-xs text-error shadow-xl">
          <span className="flex-1">{importError}</span>
          <button onClick={() => setImportError(null)} className="shrink-0 opacity-70 hover:opacity-100 transition-opacity">
            <X size={12} />
          </button>
        </div>
      )}
      {loadTestNotice && (
        <div role="status" className={cn('absolute bottom-10 left-2 right-2 z-50 flex items-start gap-2 rounded-md border px-3 py-2 text-xs shadow-xl', loadTestNotice.tone === 'error' ? 'border-error/30 bg-error/15 text-error' : 'border-border-2 bg-surface-2 text-text-2')}>
          <span className="flex-1 break-words">{loadTestNotice.text}</span>
          <button onClick={() => setLoadTestNotice(null)} aria-label={tr('Dismiss')} className="shrink-0 opacity-70 hover:opacity-100 transition-opacity"><X size={12} /></button>
        </div>
      )}
      {exporting && <div role="status" className="absolute bottom-2 left-2 right-2 z-50 rounded border border-border-2 bg-surface-2 px-3 py-2 text-xs text-text-2 shadow-lg">{tr('Exporting collection...')}</div>}

      <CollectionFolderDialog open={Boolean(collectionFolder)} collectionId={collectionFolder?.collectionId} onClose={() => setCollectionFolder(null)} />

      <Prompt
        open={Boolean(folderPrompt)}
        title={tr('New Folder')}
        placeholder={tr('Folder name...')}
        confirmLabel={tr('Create')}
        onConfirm={(name) => {
          if (folderPrompt) {
            onAddFolder(folderPrompt.collectionId, folderPrompt.parentId, name)
            // Expand where the folder lands, otherwise a new subfolder looks like nothing happened.
            const { collectionId, parentId } = folderPrompt
            setOpenIds((current) => new Set(current).add(collectionId).add(parentId ?? collectionId))
          }
          setFolderPrompt(null)
        }}
        onCancel={() => setFolderPrompt(null)}
      />

      <MoveToFolderDialog
        open={Boolean(moveTarget)}
        folders={moveTarget?.folders ?? []}
        onSelect={handleMoveSelect}
        onCancel={() => setMoveTarget(null)}
      />

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        title={deleteTarget?.kind === 'collection' ? tr('Delete collection?') : deleteTarget?.kind === 'folder' ? tr('Delete folder?') : tr('Delete request?')}
        message={deleteTarget ? `"${deleteTarget.kind === 'collection' ? deleteTarget.collection.name : deleteTarget.node.name}": ${tr('Delete the selected item and all nested data? This cannot be undone.')}` : ''}
        confirmLabel={tr('Delete')}
        variant="danger"
        onConfirm={() => {
          if (!deleteTarget) return
          if (deleteTarget.kind === 'collection') onDeleteCollection(deleteTarget.collection.id)
          else onDeleteNode(deleteTarget.collectionId, deleteTarget.node.id)
        }}
        onCancel={() => setDeleteTarget(null)}
      />

      <ConfirmDialog
        open={bulkDeleteOpen}
        title={tr('Delete selected collections?')}
        message={`${selectedCollectionIds.size}: ${tr('Delete the selected item and all nested data? This cannot be undone.')}`}
        confirmLabel={tr('Delete all')}
        variant="danger"
        onConfirm={deleteSelectedCollections}
        onCancel={() => setBulkDeleteOpen(false)}
      />

      <ImportScriptsConsentDialog
        open={Boolean(scriptConsent)}
        scriptCount={scriptConsent?.count ?? 0}
        onImportWithScripts={() => {
          if (!scriptConsent) return
          const result = importCollectionsFromText(scriptConsent.text, 'auto', { allowScripts: true })
          importCollectionList(result.collections)
          setScriptConsent(null)
        }}
        onImportWithoutScripts={() => {
          if (scriptConsent) importCollectionList(scriptConsent.collections)
          setScriptConsent(null)
        }}
      />
    </div>
    </TreeInteraction.Provider>
  )
}
