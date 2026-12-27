import { create } from 'zustand'
import {
  cancelStress,
  deleteConnection,
  deleteRequest,
  discoverLocalModels,
  executeRequest,
  getConnectionMetadata,
  getConnectionModels,
  getStress,
  listConnections,
  listRequests,
  saveConnection,
  saveRequest,
  setDefaultConnection,
  startStress,
  type AiCompletion,
  type AiConnectionInfo,
  type AiConnectionInput,
  type AiConnectionMetadata,
  type AiDiscovery,
  type AiModel,
  type AiSavedRequest,
  type AiStressStatus,
} from '@/lib/aiRequests-api'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'

export type AiStudioSection = 'requests' | 'connections' | 'agent' | 'stress'

interface AiStudioState {
  section: AiStudioSection
  setSection: (section: AiStudioSection) => void

  connections: AiConnectionInfo[]
  connectionMetadata: AiConnectionMetadata | null
  connectionsLoaded: boolean
  connectionsError: string | null
  loadConnections: () => Promise<void>
  saveConnectionInput: (input: AiConnectionInput) => Promise<boolean>
  removeConnection: (id: string) => Promise<boolean>
  makeDefaultConnection: (id: string) => Promise<boolean>

  modelsByConnection: Record<string, AiModel[]>
  modelsError: string | null
  loadModels: (connectionId: string) => Promise<void>
  discovery: AiDiscovery | null
  discovering: boolean
  discoverLocal: () => Promise<void>

  requests: AiSavedRequest[]
  requestsLoaded: boolean
  requestsError: string | null
  loadRequests: () => Promise<void>
  saveRequestInput: (input: AiSavedRequest) => Promise<string | null>
  removeRequest: (id: string) => Promise<boolean>

  executing: boolean
  completion: AiCompletion | null
  executeError: string | null
  runRequest: (requestId: string) => Promise<void>

  stressStatus: AiStressStatus | null
  stressError: string | null
  startStressRun: (requestId: string, runs: number, concurrency: number) => Promise<void>
  stopStressRun: () => Promise<void>
  clearStress: () => void
  pollStressRun: (runId: string) => Promise<void>
  /** Stops the polling interval without clearing the status (panel unmount). */
  stopStressPolling: () => void
  /** Restarts polling when a run is still active and no interval is live. */
  resumeStressPolling: () => void
}

const messageOf = (error: unknown) => (error instanceof Error ? error.message : String(error))

/** The execution scope the renderer shares with the Go resolvers: identifiers only. */
function executionScope() {
  return {
    workspaceId: useCollectionsStore.getState().activeWorkspaceId ?? undefined,
    environmentId: useEnvironmentsStore.getState().activeEnvId ?? undefined,
  }
}

let stressTimer: ReturnType<typeof setInterval> | null = null

function stopStressTimer() {
  if (stressTimer !== null) {
    clearInterval(stressTimer)
    stressTimer = null
  }
}

export const useAiStudioStore = create<AiStudioState>((set, get) => ({
  section: 'requests',
  setSection: (section) => set({ section }),

  connections: [],
  connectionMetadata: null,
  connectionsLoaded: false,
  connectionsError: null,
  loadConnections: async () => {
    try {
      const [connections, metadata] = await Promise.all([listConnections(), getConnectionMetadata()])
      set({ connections, connectionMetadata: metadata, connectionsLoaded: true, connectionsError: null })
    } catch (error) {
      set({ connectionsError: messageOf(error), connectionsLoaded: true })
    }
  },
  saveConnectionInput: async (input) => {
    try {
      const connections = await saveConnection(input)
      set({ connections, connectionsError: null })
      return true
    } catch (error) {
      set({ connectionsError: messageOf(error) })
      return false
    }
  },
  removeConnection: async (id) => {
    try {
      const connections = await deleteConnection(id)
      set({ connections, connectionsError: null })
      return true
    } catch (error) {
      set({ connectionsError: messageOf(error) })
      return false
    }
  },
  makeDefaultConnection: async (id) => {
    try {
      const connections = await setDefaultConnection(id)
      set({ connections, connectionsError: null })
      return true
    } catch (error) {
      set({ connectionsError: messageOf(error) })
      return false
    }
  },

  modelsByConnection: {},
  modelsError: null,
  loadModels: async (connectionId) => {
    try {
      const models = await getConnectionModels(connectionId)
      set((state) => ({ modelsByConnection: { ...state.modelsByConnection, [connectionId]: models }, modelsError: null }))
    } catch (error) {
      set({ modelsError: messageOf(error) })
    }
  },
  discovery: null,
  discovering: false,
  discoverLocal: async () => {
    set({ discovering: true })
    try {
      const discovery = await discoverLocalModels()
      set({ discovery, discovering: false })
    } catch (error) {
      set({ discovering: false, modelsError: messageOf(error) })
    }
  },

  requests: [],
  requestsLoaded: false,
  requestsError: null,
  loadRequests: async () => {
    try {
      const requests = await listRequests()
      set({ requests, requestsLoaded: true, requestsError: null })
    } catch (error) {
      set({ requestsError: messageOf(error), requestsLoaded: true })
    }
  },
  saveRequestInput: async (input) => {
    try {
      const known = new Set(get().requests.map((request) => request.id))
      const requests = await saveRequest(input)
      set({ requests, requestsError: null })
      // The service returns the whole list: an update keeps its id, a create
      // adds exactly one fresh id. Identify the saved record by id, never by
      // name (two requests can share a name).
      if (input.id) return input.id
      return requests.find((request) => !known.has(request.id))?.id ?? null
    } catch (error) {
      set({ requestsError: messageOf(error) })
      return null
    }
  },
  removeRequest: async (id) => {
    try {
      const requests = await deleteRequest(id)
      set({ requests, requestsError: null })
      return true
    } catch (error) {
      set({ requestsError: messageOf(error) })
      return false
    }
  },

  executing: false,
  completion: null,
  executeError: null,
  runRequest: async (requestId) => {
    set({ executing: true, executeError: null, completion: null })
    try {
      const completion = await executeRequest({ requestId, ...executionScope() })
      set({ completion, executing: false })
    } catch (error) {
      set({ executeError: messageOf(error), executing: false })
    }
  },

  stressStatus: null,
  stressError: null,
  startStressRun: async (requestId, runs, concurrency) => {
    stopStressTimer()
    set({ stressError: null, stressStatus: null })
    try {
      const runId = await startStress({ requestId, runs, concurrency, ...executionScope() })
      set({ stressStatus: { runId, state: 'running', completed: 0, total: runs, succeeded: 0, failed: 0 } })
      stressTimer = setInterval(() => {
        void get().pollStressRun(runId)
      }, 500)
    } catch (error) {
      set({ stressError: messageOf(error) })
    }
  },
  stopStressRun: async () => {
    const status = get().stressStatus
    if (!status || status.state !== 'running') return
    try {
      await cancelStress(status.runId)
    } catch (error) {
      set({ stressError: messageOf(error) })
    }
  },
  clearStress: () => {
    stopStressTimer()
    set({ stressStatus: null, stressError: null })
  },
  pollStressRun: async (runId: string) => {
    try {
      const status = await getStress(runId)
      set({ stressStatus: status })
      if (status.state !== 'running') stopStressTimer()
    } catch (error) {
      stopStressTimer()
      set({ stressError: messageOf(error) })
    }
  },
  stopStressPolling: () => {
    stopStressTimer()
  },
  resumeStressPolling: () => {
    const status = get().stressStatus
    if (stressTimer === null && status && status.state === 'running') {
      stressTimer = setInterval(() => {
        void get().pollStressRun(status.runId)
      }, 500)
    }
  },
}))
