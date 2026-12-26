import { deleteFlowNode } from '@/lib/flowEditing'
import '@/styles/studioNothing.css'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { AlertTriangle, Download, FileInput, FileJson, GitBranch, GitFork, Grid3X3, Loader2, PanelRight, List, Focus, Gauge, Play, Plus, Save, Sparkles } from 'lucide-react'
import { DEFAULT_MERMAID_FLOW, graphFromMermaid } from '@/lib/flowMermaid'
import { appendMockEndpoints } from '@/lib/mockEndpointStore'
import { createMockCommerceCollection, createMockCommerceEndpoints, createMockCommerceFlow, MOCK_FLOW_DEMO_NAME } from '@/lib/mockFlowDemo'
import { runApiFlow, validateFlowGraph, type RunEntry, type RuntimeByNode } from '@/lib/flowRunner'
import { loadFlowDefinitions, saveFlowDefinitions, createBlankFlowGraph, normalizeFlowDefinitions, type FlowCondition, type FlowGraphDefinition, type FlowNodeDefinition, type SavedFlowDefinition } from '@/lib/flowStorage'
import { flattenApiCatalog } from '@/lib/apiCatalog'
import { generateAiFlowPreview, type AiFlowPreview } from '@/lib/aiFlow'
import { blankRequest, type RequestItem, uid } from '@/lib/types'
import { cn } from '@/lib/utils'
import { serverUrl, sidecarFetch, useServerPort } from '@/lib/useServerPort'
import { useAppStore } from '@/stores/app'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'
import { useSettingsStore } from '@/stores/settings'
import { FlowDockPanel } from './FlowDockPanel'
import { flowScopeVars } from '@/lib/flowScopeVars'
import { FlowStressPanel } from './FlowStressPanel'
import { layoutFlow } from '@/lib/flowLayout'
import { conditionOverridesFromGraph, downloadBlob, exportRunMarkdown, nodeOverrideKey, requestOverridesFromGraph } from './flowsPanelHelpers'
import { FlowSwitcher } from './FlowSwitcher'
import { FlowToolbarMenu } from './FlowToolbarMenu'
import { FlowCanvas } from './FlowCanvas'
import { FlowInspectorDrawer } from './FlowInspectorDrawer'
import { FlowRunTimeline } from './FlowRunTimeline'
import { MermaidModal } from './MermaidModal'
import { AiFlowDrawer } from './AiFlowDrawer'
import { readTextFileCapped } from '../../lib/fileUtils'

export function FlowsPanel() {
  const fileRef = useRef<HTMLInputElement>(null)
  const sidecarPort = useServerPort()
  const collections = useCollectionsStore((s) => s.collections)
  const importCollection = useCollectionsStore((s) => s.importCollection)
  const envVars = useEnvironmentsStore((s) => s.getResolvedVars)
  const environments = useEnvironmentsStore((s) => s.environments)
  const activeEnvId = useEnvironmentsStore((s) => s.activeEnvId)
  const mockSettings = useSettingsStore((s) => s.settings.mock)
  const setMockRunning = useAppStore((s) => s.setMockRunning)
  const catalog = useMemo(() => flattenApiCatalog(collections), [collections])

  const [flowName, setFlowName] = useState('Untitled API flow')
  const [activeFlowId, setActiveFlowId] = useState<string | null>(null)
  const [savedFlows, setSavedFlows] = useState<SavedFlowDefinition[]>([])
  const [mermaid, setMermaid] = useState(DEFAULT_MERMAID_FLOW)
  const [draftMermaid, setDraftMermaid] = useState(DEFAULT_MERMAID_FLOW)
  const [directGraph, setDirectGraph] = useState<FlowGraphDefinition | null>(null)
  const [runtime, setRuntime] = useState<RuntimeByNode>({})
  const [lastRun, setLastRun] = useState<RunEntry[]>([])
  const [vars, setVars] = useState<Record<string, string>>({})
  const [running, setRunning] = useState(false)
  const [stressOpen, setStressOpen] = useState(false)
  const [stressRunning, setStressRunning] = useState(false)
  const runAbortRef = useRef<AbortController | null>(null)
  const [saveError, setSaveError] = useState('')
  const [saveNotice, setSaveNotice] = useState('')
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)
  const [inspectorOpen, setInspectorOpen] = useState(false)
  const [timelineOpen, setTimelineOpen] = useState(true)
  const [focusMode, setFocusMode] = useState(false)
  const selectNode = (id: string | null) => { setSelectedNodeId(id); if (id) { setInspectorOpen(true); setFocusMode(false) } }
  const [catalogSearch, setCatalogSearch] = useState('')
  const [zoom, setZoom] = useState(1)
  const [fitVersion, setFitVersion] = useState(0)
  const [requestOverrides, setRequestOverrides] = useState<Record<string, RequestItem>>({})
  const [conditionOverrides, setConditionOverrides] = useState<Record<string, FlowCondition>>({})
  const [positions, setPositions] = useState<Record<string, { x: number; y: number }>>({})
  const [mermaidOpen, setMermaidOpen] = useState(false)
  const [aiOpen, setAiOpen] = useState(false)
  const [aiInstructions, setAiInstructions] = useState('')
  const [aiPreview, setAiPreview] = useState<AiFlowPreview | null>(null)
  const [aiLoading, setAiLoading] = useState(false)
  const [aiError, setAiError] = useState('')

  useEffect(() => {
    const instructions = sessionStorage.getItem('adomnia.ai.flow-instructions')
    if (!instructions) return
    sessionStorage.removeItem('adomnia.ai.flow-instructions')
    setAiInstructions(instructions)
    setAiPreview(null)
    setAiError('')
    setAiOpen(true)
  }, [])

  const savedSortedFlows = useMemo(() => [...savedFlows].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt)), [savedFlows])

  useEffect(() => {
    let cancelled = false
    void loadFlowDefinitions().then((flows) => {
      if (cancelled) return
      setSavedFlows(flows)
      const first = [...flows].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt))[0]
      if (first) {
        setActiveFlowId(first.id)
        setFlowName(first.name)
        setMermaid(first.mermaidSource || '')
        setDraftMermaid(first.mermaidSource || '')
        setDirectGraph(first.graph)
        setRequestOverrides(requestOverridesFromGraph(first.graph))
        setConditionOverrides(conditionOverridesFromGraph(first.graph))
      }
    })
    return () => { cancelled = true }
  }, [])

  const graph = useMemo(() => {
    if (directGraph) return directGraph
    // Mermaid parsing emits a single row; the canvas layout gives branches their
    // own lane so a false edge never crosses the happy path.
    const next = layoutFlow(graphFromMermaid(mermaid, catalog))
    return {
      ...next,
      nodes: next.nodes.map((node) => {
        const key = nodeOverrideKey(node)
        if (node.type === 'request' && requestOverrides[key]) {
          return { ...node, config: { ...node.config, request: { ...requestOverrides[key], id: uid(), name: node.label } } }
        }
        if (node.type === 'condition' && conditionOverrides[key]) {
          return { ...node, config: { ...node.config, condition: conditionOverrides[key] } }
        }
        return node
      }),
    }
  }, [catalog, conditionOverrides, directGraph, mermaid, requestOverrides])

  const draftGraph = useMemo(() => graphFromMermaid(draftMermaid, catalog), [catalog, draftMermaid])
  const validationErrors = useMemo(() => validateFlowGraph(graph), [graph])
  const activeEnv = environments.find((env) => env.id === activeEnvId)
  const selectedNode = graph.nodes.find((node) => node.id === selectedNodeId) ?? null
  const firstProblem = validationErrors[0]
  const requestCount = graph.nodes.filter((node) => node.type === 'request').length

  useEffect(() => {
    setPositions(Object.fromEntries(graph.nodes.map((node) => [node.id, { x: node.x, y: node.y }])))
    setSelectedNodeId((current) => current && graph.nodes.some((node) => node.id === current) ? current : null)
  }, [graph.nodes])

  const persist = async (next: SavedFlowDefinition[]) => {
    setSaveError('')
    setSaveNotice('')
    setSavedFlows(next)
    try {
      setSavedFlows(await saveFlowDefinitions(next))
    } catch (error) {
      setSaveError(error instanceof Error ? error.message : String(error))
    }
  }

  const saveFlow = () => {
    const id = activeFlowId ?? uid()
    // Dragging is a user edit: persist the canvas coordinates, rather than only
    // keeping them in the renderer's transient position map.
    const graphToSave: FlowGraphDefinition = {
      ...graph,
      nodes: graph.nodes.map((node) => ({ ...node, ...(positions[node.id] ?? {}) })),
    }
    const saved: SavedFlowDefinition = {
      id,
      name: flowName.trim() || 'Untitled API flow',
      graph: graphToSave,
      mermaidSource: '',
      updatedAt: new Date().toISOString(),
      version: 4,
      schemaVersion: 4,
    }
    setDirectGraph(graphToSave)
    setMermaid('')
    setActiveFlowId(id)
    setFlowName(saved.name)
    void persist([saved, ...savedFlows.filter((flow) => flow.id !== id)])
  }

  const createMockDemo = useCallback(async () => {
    const mockPort = mockSettings.defaultMockPort || 3000
    const mockBaseUrl = `http://127.0.0.1:${mockPort}`
    const endpoints = createMockCommerceEndpoints()
    const collection = createMockCommerceCollection(mockBaseUrl)
    const demoFlow = createMockCommerceFlow(collection)

    importCollection(collection)
    await appendMockEndpoints(endpoints)
    await persist([demoFlow, ...savedFlows.filter((flow) => flow.name !== MOCK_FLOW_DEMO_NAME)])
    loadFlow(demoFlow)
    setCatalogSearch('')

    let startMessage = `Created ${MOCK_FLOW_DEMO_NAME}.`
    if (sidecarPort) {
      try {
        const response = await sidecarFetch(serverUrl(sidecarPort, '/mock/start'), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            port: mockPort,
            password: mockSettings.mockServerPassword || '',
            endpoints,
          }),
        })
        if (response.ok) {
          const data = await response.json() as { ok?: boolean; running?: boolean }
          const started = data.ok === true || data.running === true
          setMockRunning(started)
          startMessage = started
            ? `Created ${MOCK_FLOW_DEMO_NAME} and started Mock Server on ${mockBaseUrl}.`
            : `${startMessage} Open Mock Server and press Start, then run the flow.`
        } else {
          startMessage = `${startMessage} Open Mock Server and press Start, then run the flow.`
        }
      } catch {
        startMessage = `${startMessage} Open Mock Server and press Start, then run the flow.`
      }
    } else {
      startMessage = `${startMessage} Open Mock Server and press Start, then run the flow.`
    }
    setSaveNotice(startMessage)
  }, [importCollection, mockSettings.defaultMockPort, mockSettings.mockServerPassword, persist, savedFlows, setMockRunning, sidecarPort])

  const newFlow = () => {
    setActiveFlowId(null)
    setFlowName('Untitled API flow')
    setMermaid('')
    setDraftMermaid('')
    setDirectGraph(createBlankFlowGraph())
    setRuntime({})
    setLastRun([])
    setVars({})
    setSelectedNodeId(null)
    setRequestOverrides({})
    setConditionOverrides({})
  }

  // Function declaration (hoisted) so `createMockDemo` can call it before this line.
  function loadFlow(flow: SavedFlowDefinition) {
    setActiveFlowId(flow.id)
    setFlowName(flow.name)
    setMermaid(flow.mermaidSource || '')
    setDraftMermaid(flow.mermaidSource || '')
    setDirectGraph(flow.graph)
    setRequestOverrides(requestOverridesFromGraph(flow.graph))
    setConditionOverrides(conditionOverridesFromGraph(flow.graph))
    setRuntime({})
    setLastRun([])
    setVars({})
    setSelectedNodeId(null)
  }

  const deleteFlow = (id: string) => {
    void persist(savedFlows.filter((flow) => flow.id !== id))
    if (activeFlowId === id) newFlow()
  }

  const updateFlowNode = (nodeId: string, update: (node: FlowNodeDefinition) => FlowNodeDefinition) => {
    // A user edit turns a Mermaid-derived graph into the persisted visual graph.
    // This prevents the next Mermaid parse from silently discarding editor changes.
    setMermaid('')
    setDirectGraph({ ...graph, nodes: graph.nodes.map((node) => { const positioned = { ...node, ...positions[node.id] }; return node.id === nodeId ? update(positioned) : positioned }) })
  }

  const updateNodeRequest = (nodeId: string, request: RequestItem) => {
    updateFlowNode(nodeId, (node) => ({
      ...node,
      label: request.name ? `${node.config.seq ? `${node.config.seq}. ` : ''}${request.name}` : node.label,
      config: { ...node.config, request },
    }))
  }

  const patchNodeConfig = (nodeId: string, patch: Partial<FlowNodeDefinition['config']>) => {
    updateFlowNode(nodeId, (node) => ({ ...node, config: { ...node.config, ...patch } }))
  }

  const removeNode = (id: string) => {
    if (running || stressRunning) return
    const next = deleteFlowNode(graph, id)
    if (next === graph) return
    setMermaid('')
    setDirectGraph({ ...next, nodes: next.nodes.map(node => ({ ...node, ...positions[node.id] })) })
    setSelectedNodeId(current => current === id ? null : current)
    setRuntime({})
  }

  const arrangeNodes = () => {
    setFitVersion(value => value + 1)
    setMermaid('')
    setDirectGraph(layoutFlow(graph))
    setSelectedNodeId(null)
  }

  const addNode = (type: 'request' | 'condition') => {
    const base = directGraph ?? graph
    const start = base.nodes.find((node) => node.type === 'start')
    const end = base.nodes.find((node) => node.type === 'end')
    if (!start || !end) return
    const ordinal = base.nodes.filter((node) => node.type === 'request' || node.type === 'condition').length + 1
    const node: FlowNodeDefinition = type === 'request'
      ? { id: uid(), type, label: `${ordinal}. API Request`, x: 300 + (ordinal - 1) * 270, y: 190, width: 244, height: 126, config: { request: blankRequest('GET', 'API Request'), expectedStatus: '2xx', stopOnFailure: true, retryCount: 0, extractions: [], seq: ordinal } }
      : { id: uid(), type, label: `Condition ${ordinal}`, x: 300 + (ordinal - 1) * 270, y: 170, width: 170, height: 170, config: { condition: { source: 'status', path: 'response.status', operator: 'eq', value: '200' } } }
    const incoming = base.edges.filter((edge) => edge.target === end.id)
    const retained = base.edges.filter((edge) => edge.target !== end.id)
    const nextEdges = type === 'condition'
      ? [...retained, ...incoming.map(edge => ({ ...edge, target: node.id })), { id: uid(), source: node.id, target: end.id, branch: 'true' as const, label: 'true' }, { id: uid(), source: node.id, target: end.id, branch: 'false' as const, label: 'false' }]
      : [...retained, ...incoming.map(edge => ({ ...edge, target: node.id })), { id: uid(), source: node.id, target: end.id, branch: 'next' as const, label: '' }]
    setMermaid('')
    setDirectGraph(layoutFlow({ ...base, nodes: [...base.nodes, node], edges: nextEdges }))
    selectNode(node.id)
  }

  const applyVisualOrder = () => {
    if (!directGraph || graph.nodes.some(node => node.type === 'condition' || node.type === 'extract')) return
    const start = graph.nodes.find((node) => node.type === 'start')
    const end = graph.nodes.find((node) => node.type === 'end')
    const requests = graph.nodes
      .filter((node) => node.type === 'request')
      .sort((a, b) => (positions[a.id]?.x ?? a.x) - (positions[b.id]?.x ?? b.x))
      .map((node, index) => ({ ...node, label: node.label.replace(/^\d+\.\s*/, `${index + 1}. `), config: { ...node.config, seq: index + 1 } }))
    if (!start || !end || requests.length === 0) return
    const nodesById = new Map<string, FlowNodeDefinition>(requests.map((node) => [node.id, node]))
    nodesById.set(start.id, start)
    nodesById.set(end.id, end)
    const linearNodes = [start, ...requests, end]
    setDirectGraph({
      ...directGraph,
      nodes: graph.nodes.map((node) => nodesById.get(node.id) ?? node),
      edges: linearNodes.slice(1).map((node, index) => ({ id: uid(), source: linearNodes[index].id, target: node.id, branch: 'next' as const, label: '' })),
    })
  }

  const patchCondition = (nodeId: string, patch: Partial<FlowCondition>) => {
    const node = graph.nodes.find((item) => item.id === nodeId)
    if (!node || node.type !== 'condition') return
    updateFlowNode(nodeId, (current) => ({
      ...current,
      config: { ...current.config, condition: { ...(current.config.condition ?? { source: 'body', path: '', operator: 'eq', value: '' }), ...patch } },
    }))
  }

  const runFlow = useCallback(async (fromNodeId?: string) => {
    if (running || stressRunning) return
    const errors = validateFlowGraph(graph)
    if (errors.length > 0) return
    setRunning(true)
    setLastRun([])
    const controller = new AbortController()
    runAbortRef.current = controller
    try {
      await runApiFlow(graph, {
        initialVars: envVars(),
        startNodeId: fromNodeId,
        signal: controller.signal,
        onRuntime: setRuntime,
        onEntry: setLastRun,
        onVars: setVars,
        onSelectedNode: setSelectedNodeId,
      })
    } finally {
      runAbortRef.current = null
      setRunning(false)
    }
  }, [envVars, graph, running, stressRunning])

  const handleImportFile = async (file: File) => {
    const text = await readTextFileCapped(file)
    if (/\.json$/i.test(file.name)) {
      try {
        const parsed = JSON.parse(text) as { definition?: { name?: string; graph?: unknown; mermaidSource?: string }; name?: string; graph?: unknown; mermaidSource?: string }
        const definition = parsed.definition ?? parsed
        if (!definition.graph) throw new Error('This JSON file does not contain an adOmnia Flow definition.')
        const [imported] = normalizeFlowDefinitions([{
          id: uid(), name: definition.name || file.name.replace(/\.json$/i, ''), graph: definition.graph,
          mermaidSource: definition.mermaidSource || '', updatedAt: new Date().toISOString(), version: 4, schemaVersion: 4,
        }])
        if (!imported) throw new Error('Could not read this Flow definition.')
        await persist([imported, ...savedFlows.filter((flow) => flow.id !== imported.id)])
        loadFlow(imported)
        return
      } catch (error) {
        setSaveError(error instanceof Error ? error.message : 'Could not import Flow JSON.')
        return
      }
    }
    setDraftMermaid(text)
    setMermaid(text)
    setDirectGraph(null)
    setFlowName(file.name.replace(/\.(mmd|mermaid|txt)$/i, '') || 'Imported API flow')
    setActiveFlowId(null)
    setRuntime({})
    setLastRun([])
    setRequestOverrides({})
    setConditionOverrides({})
  }

  const openMermaidModal = () => {
    setDraftMermaid(mermaid)
    setMermaidOpen(true)
  }

  const applyMermaidModal = () => {
    setMermaid(draftMermaid)
    setDirectGraph(null)
    setActiveFlowId(null)
    setRuntime({})
    setLastRun([])
    setRequestOverrides({})
    setConditionOverrides({})
    setMermaidOpen(false)
  }

  const exportJson = () => downloadBlob(JSON.stringify({ format: 'adomnia-flow', version: 4, schemaVersion: 4, definition: { name: flowName, graph, mermaidSource: mermaid }, lastRun }, null, 2), `${flowName.replace(/[^\w.-]+/g, '-').toLowerCase() || 'flow'}.json`, 'application/json')
  const exportRun = () => downloadBlob(exportRunMarkdown(flowName, lastRun), `${flowName.replace(/[^\w.-]+/g, '-').toLowerCase() || 'flow'}-run.md`, 'text/markdown')

  const generateAiPreview = async () => {
    if (!aiInstructions.trim()) return
    setAiLoading(true)
    setAiError('')
    try {
      setAiPreview(await generateAiFlowPreview({
        instructions: aiInstructions,
        context: { collections, environments },
      }))
    } catch (error) {
      setAiError(error instanceof Error ? error.message : String(error))
    } finally {
      setAiLoading(false)
    }
  }

  const applyAiPreview = () => {
    if (!aiPreview) return
    const generated = aiPreview.definition
    setActiveFlowId(null)
    setFlowName(generated.name)
    setMermaid('')
    setDraftMermaid('')
    setDirectGraph(generated.graph)
    setRequestOverrides(requestOverridesFromGraph(generated.graph))
    setConditionOverrides(conditionOverridesFromGraph(generated.graph))
    setRuntime({})
    setLastRun([])
    setVars({})
    setSelectedNodeId(generated.graph.nodes.find((node) => node.type === 'request')?.id ?? generated.graph.nodes[0]?.id ?? null)
    setPositions(Object.fromEntries(generated.graph.nodes.map((node) => [node.id, { x: node.x, y: node.y }])))
    void persist([generated, ...savedFlows])
    setAiOpen(false)
  }


  const conditionCount = graph.nodes.filter((node) => node.type === 'condition').length
  const canOrderSteps = !!directGraph && requestCount > 0 && !graph.nodes.some((node) => node.type === 'condition' || node.type === 'extract')

  return (
    <div data-flow-workspace className="nothing-studio flow-studio relative flex min-h-0 flex-1 flex-col overflow-hidden bg-surface-0">
      <input ref={fileRef} type="file" accept=".mmd,.mermaid,.txt,.json" className="hidden" onChange={(event) => { const file = event.target.files?.[0]; if (file) void handleImportFile(file); event.currentTarget.value = '' }} />

      <header className="relative z-30 flex min-h-[60px] flex-wrap flex-shrink-0 items-center gap-2 border-b border-border-1 bg-surface-0 px-4 py-3">
        <FlowSwitcher
          flowName={flowName}
          setFlowName={setFlowName}
          savedFlows={savedSortedFlows}
          activeFlowId={activeFlowId}
          onNew={newFlow}
          onCreateMockDemo={() => void createMockDemo()}
          onLoad={loadFlow}
          onDelete={deleteFlow}
        />
        <span className="hidden shrink truncate text-[11px] text-text-3 xl:inline">
          {requestCount} steps · {conditionCount} conditions · saved locally
        </span>

        {firstProblem && (
          <span className="hidden max-w-[260px] shrink items-center gap-1.5 truncate text-[11px] text-warning 2xl:inline-flex" title={firstProblem}>
            <AlertTriangle size={12} className="shrink-0" />
            <span className="truncate">{firstProblem}</span>
          </span>
        )}

        <span className="flex-1" />

        <div className="flex h-8 shrink-0 items-center gap-2 rounded border border-border-1 bg-surface-0 pl-2.5 text-text-2 hover:border-border-3">
          <span className={cn('h-[6px] w-[6px] shrink-0 rounded-full', activeEnv ? 'bg-accent' : 'bg-text-4')} />
          <select
            aria-label="Flow environment"
            value={activeEnvId ?? ''}
            onChange={(event) => useEnvironmentsStore.getState().setActiveEnv(event.target.value || null)}
            className="h-full max-w-[160px] cursor-pointer border-0 bg-transparent pr-6 text-xs text-text-2 outline-none"
          >
            <option value="">No environment</option>
            {environments.map((env) => <option key={env.id} value={env.id}>{env.name}</option>)}
          </select>
        </div>

        <button onClick={() => addNode('request')} className="flex h-8 shrink-0 items-center gap-1.5 rounded border border-border-1 bg-surface-0 px-2.5 text-xs text-text-2 hover:border-border-3 hover:text-text-1">
          <Plus size={12} /> Step
        </button>
        <FlowToolbarMenu
          items={[
            { label: 'Add condition', icon: GitFork, onClick: () => addNode('condition') },
            { label: inspectorOpen && !focusMode ? 'Hide inspector' : 'Show inspector', icon: PanelRight, onClick: () => { setInspectorOpen(!inspectorOpen || focusMode); setFocusMode(false) } },
            { label: timelineOpen && !focusMode ? 'Hide timeline' : 'Show timeline', icon: List, onClick: () => { setTimelineOpen(!timelineOpen || focusMode); setFocusMode(false) } },
            { label: focusMode ? 'Restore panels' : 'Focus canvas', icon: Focus, onClick: () => setFocusMode(value => !value) },
            { label: 'Save flow', icon: Save, onClick: saveFlow },
            { label: 'Generate with AI', icon: Sparkles, onClick: () => { setFocusMode(false); setAiOpen(true) } },
            { label: 'Arrange layout', icon: Grid3X3, onClick: arrangeNodes },
            { label: 'Order steps', icon: GitBranch, onClick: applyVisualOrder, disabled: !canOrderSteps },
            { label: 'Import Mermaid...', icon: FileInput, onClick: openMermaidModal },
            { label: 'Open flow file...', icon: Download, onClick: () => fileRef.current?.click() },
            { label: 'Export flow JSON', icon: FileJson, onClick: exportJson },
            { label: 'Export run report', icon: Download, onClick: exportRun, disabled: lastRun.length === 0 },
          ]}
        />

        <button
          title="Stress test: run this flow with concurrent virtual users"
          aria-pressed={stressOpen && !focusMode}
          onClick={() => { setStressOpen(true); setFocusMode(false) }}
          className={cn('flex h-8 shrink-0 items-center gap-1.5 rounded border bg-surface-0 px-2.5 text-xs transition-colors hover:text-text-1', stressRunning ? 'border-accent/60 text-accent' : 'border-border-1 text-text-2 hover:border-border-3')}
        >
          {stressRunning ? <Loader2 size={12} className="animate-spin" /> : <Gauge size={12} />} Stress
        </button>
        <button
          onClick={() => running ? runAbortRef.current?.abort() : void runFlow()}
          disabled={(!running && validationErrors.length > 0) || stressRunning}
          className={cn('flex h-8 shrink-0 items-center gap-2 rounded px-3.5 text-xs font-medium text-white transition-colors disabled:cursor-not-allowed disabled:opacity-45', running ? 'bg-error hover:bg-error/85' : 'bg-accent hover:bg-accent-hover')}
        >
          {running ? <Loader2 size={12} className="animate-spin" /> : <Play size={12} fill="currentColor" />}
          {running ? 'Stop' : 'Run'}
        </button>
      </header>

      <div className="flex min-h-0 flex-1">
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <FlowCanvas
          graph={graph}
          runtime={runtime}
          selectedNodeId={selectedNodeId}
          positions={positions}
          zoom={zoom}
          fitVersion={fitVersion}
          onZoom={setZoom}
          onSelect={selectNode}
          onArrange={arrangeNodes}
          onDelete={removeNode}
          editingDisabled={running || stressRunning}
          onMove={(id, position) => setPositions((current) => ({ ...current, [id]: position }))}
        />
        <FlowDockPanel title="Execution timeline" side="bottom" open={timelineOpen && !focusMode} onClose={() => setTimelineOpen(false)}><FlowRunTimeline entries={lastRun} running={running} selectedNodeId={selectedNodeId} onSelect={selectNode} onClear={() => setLastRun([])} /></FlowDockPanel>
        <FlowDockPanel title="Stress test" side="bottom" open={stressOpen && !focusMode} onClose={() => setStressOpen(false)}>
          <FlowStressPanel
            graph={graph}
            flowName={flowName}
            blockedReason={running ? 'Wait for the current flow run to finish.' : validationErrors[0]}
            getInitialVars={envVars}
            onRunningChange={setStressRunning}
          />
        </FlowDockPanel>
        </div>

        <FlowDockPanel title="Inspector" side="right" open={inspectorOpen && !focusMode} onClose={() => setInspectorOpen(false)}>
        {selectedNode ? (
          <FlowInspectorDrawer
            node={selectedNode}
            graph={graph}
            scopeVars={flowScopeVars(graph, selectedNode.id, vars)}
            runtime={runtime[selectedNode.id]}
            lastEntry={lastRun.find((entry) => entry.nodeId === selectedNode.id)}
            catalog={catalog}
            activeEnvName={activeEnv?.name ?? 'No environment'}
            search={catalogSearch}
            setSearch={setCatalogSearch}
            onBindRequest={updateNodeRequest}
            onPatchNodeConfig={patchNodeConfig}
            onPatchCondition={patchCondition}
            onRunStep={(nodeId) => void runFlow(nodeId)}
          />
        ) : <div className="p-4 text-xs text-text-3">Select a step to edit its request, inspect the response or map variables.</div>}
        </FlowDockPanel>

      {mermaidOpen && (
        <MermaidModal
          value={draftMermaid}
          onChange={setDraftMermaid}
          onClose={() => setMermaidOpen(false)}
          onImport={applyMermaidModal}
          catalog={catalog}
          graph={draftGraph}
        />
      )}

        {aiOpen && (
          <FlowDockPanel title="Generate flow" side="right" open={!focusMode} initialFloating initialWidth={560} onClose={() => setAiOpen(false)}>
              <AiFlowDrawer
                instructions={aiInstructions}
                setInstructions={(value) => { setAiInstructions(value); setAiPreview(null); setAiError('') }}
                preview={aiPreview}
                loading={aiLoading}
                error={aiError}
                onGeneratePreview={() => void generateAiPreview()}
                onApply={applyAiPreview}
                onClose={() => setAiOpen(false)}
              />
          </FlowDockPanel>
        )}
      </div>

      <footer className="flex h-[22px] flex-shrink-0 items-center gap-3 border-t border-border-1 bg-surface-1 px-3 text-[11px] text-text-4">
        <span className="inline-flex shrink-0 items-center gap-1.5">
          <span className={cn('h-[5px] w-[5px] rounded-full', sidecarPort ? 'bg-success' : 'bg-warning')} />
          {sidecarPort ? 'connected' : 'backend offline'}
        </span>
        <span className="shrink-0">{catalog.length} catalog requests</span>
        {saveNotice && <span className="min-w-0 truncate text-info" title={saveNotice}>{saveNotice}</span>}
        {saveError && <span className="min-w-0 truncate text-error" title={saveError}>{saveError}</span>}
        <span className="flex-1" />
        <span className="shrink-0">{activeEnv?.name ?? 'No environment'}</span>
        <span className="shrink-0">Default Workspace</span>
      </footer>


    </div>
  )
}
