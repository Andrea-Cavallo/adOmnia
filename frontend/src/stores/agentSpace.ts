import { Events } from '@wailsio/runtime'
import { create } from 'zustand'
import { closeTerminal, terminalHandle } from '@/components/code-studio/CodeStudioTerminalView'
import { exportTerminalHistory, importTerminalHistory, startCodeStudioTerminalBus } from '@/components/code-studio/codeStudioTerminalBus'
import { agentSpace, AgentView, agentWindowKey, onAgentActivity, onAgentSpaceChanged, onWindowsChanged, type Activity, type AgentWindow, type Opened, type ProjectView, type Running, type Session, type SpaceAgent } from '@/lib/agent-space-api'
import { captureSnapshot, restoreSnapshot } from '@/lib/agentSpaceSnapshot'
import { mergeActivity } from '@/lib/agentActivity'
import { windowSearch } from '@/lib/panel-windows-api'
import { immediateSave } from '@/lib/storeSave'

// Output that arrives before a view is mounted must reach the history.
startCodeStudioTerminalBus()

const AUTOSAVE_MS = 5000

export interface AgentLayout {
  view: 'grid' | 'tabs'
  sidebar?: boolean
  collapsedFolders?: string[]
  active: string
  /** Agents whose activity is shown in a tab of their pane. */
  follow: Record<string, boolean>
  /** Own windows of the agents, with their place. */
  windows: AgentWindow[]
}

/** An agent's own window shows a session of the main window: it saves nothing and restores nothing. */
const OWN_WINDOW = new URLSearchParams(windowSearch()).get('window') === 'agent'
const HISTORY_ASK = 'agentspace:history-ask'
const HISTORY = 'agentspace:history'
const TRANSCRIPT = 'agentspace:transcript'
const HISTORY_WAIT_MS = 3000
const EMPTY_LAYOUT: AgentLayout = { view: 'tabs', sidebar: true, active: '', follow: {}, windows: [] }

interface AgentSpaceState {
  projects: ProjectView[]
  current: Opened | null
  layout: AgentLayout
  /** Agents the user stopped in this run of the app. */
  stopped: Record<string, true>
  missing: string[]
  activities: Activity[]
  /** Keys of the open windows, see agentWindowKey. */
  windows: string[]
  error: string
  refresh: () => Promise<void>
  open: (sessionId: string) => Promise<void>
  /** Shows a session in an agent's own window. */
  attach: (sessionId: string) => Promise<void>
  openWindow: (agent: SpaceAgent, view: AgentView, place?: AgentWindow) => Promise<void>
  close: () => Promise<void>
  setLayout: (patch: Partial<AgentLayout>) => void
  saveNow: () => Promise<void>
  apply: (session: Session) => void
  start: (agent: SpaceAgent, fullMinutes: number) => Promise<void>
  stop: (agentId: string) => Promise<void>
  syncRunning: () => Promise<void>
  run: (work: () => Promise<unknown>) => Promise<boolean>
}

const messageOf = (reason: unknown) => (reason instanceof Error ? reason.message : String(reason))
let timer: ReturnType<typeof setInterval> | null = null
let lastSaved = ''
let transcripts: Record<string, string> = {}

function parseLayout(raw: string): AgentLayout {
  try {
    const saved = JSON.parse(raw) as Partial<AgentLayout>
    // The old grid was automatic. Only restore grids explicitly chosen in the new workspace.
    const view = saved.sidebar !== undefined && saved.view === 'grid' ? 'grid' : 'tabs'
    return { ...EMPTY_LAYOUT, ...saved, view }
  } catch { return EMPTY_LAYOUT }
}

export const useAgentSpaceStore = create<AgentSpaceState>((set, get) => ({
  projects: [], current: null, layout: EMPTY_LAYOUT, stopped: {}, missing: [], activities: [], windows: [], error: '',

  refresh: async () => { set({ projects: (await agentSpace.Overview()) ?? [] }) },

  open: async (sessionId) => {
    if (get().current?.session.id === sessionId) return
    if (get().current) await get().saveNow()
    const opened = await agentSpace.OpenSession(sessionId)
    const { missing } = await restoreSnapshot(opened.content.state)
    transcripts = Object.fromEntries(Object.entries(opened.content.transcripts ?? {}).map(([id, text]) => [id, text ?? '']))
    lastSaved = ''
    const layout = { ...parseLayout(opened.session.layout) }
    // A quick exit can precede the next five-second transcript save.
    try {
      const active = localStorage.getItem('adomnia.agents.selected.' + sessionId)
      if (active && opened.session.agents?.some(item => item.id === active)) layout.active = active
    } catch { /* The saved session layout still applies. */ }
    set({ current: opened, layout, stopped: {}, missing, activities: (await agentSpace.Activities(sessionId)) ?? [], error: '' })
    timer ??= setInterval(() => { void get().saveNow() }, AUTOSAVE_MS)
    for (const place of layout.windows) {
      const agent = opened.session.agents?.find((item) => item.id === place.agentId)
      if (agent) await get().openWindow(agent, place.view, place)
    }
  },

  attach: async (sessionId) => {
    const opened = await agentSpace.OpenSession(sessionId)
    await Promise.all(opened.running.map((item) => askHistory(item.terminal.id)))
    transcripts = Object.fromEntries(Object.entries(opened.content.transcripts ?? {}).map(([id, text]) => [id, text ?? '']))
    set({ current: opened, activities: (await agentSpace.Activities(sessionId)) ?? [] })
  },

  openWindow: async (agent, view, place) => {
    const sessionId = get().current?.session.id
    if (!sessionId) return
    await get().saveNow()
    const { x = 0, y = 0, width = 0, height = 0 } = place ?? {}
    await agentSpace.OpenAgentWindow(sessionId, agent.name, { agentId: agent.id, view, x, y, width, height })
  },

  close: async () => {
    const { current } = get()
    if (!current) return
    await get().saveNow()
    for (const { agentId, view } of await openWindows(current)) await agentSpace.CloseAgentWindow(agentId, view)
    await agentSpace.CloseSession(current.session.id)
    if (timer) clearInterval(timer)
    timer = null
    set({ current: null, missing: [], activities: [] })
    await get().refresh()
  },

  setLayout: (patch) => {
    const { current, layout } = get()
    if (!OWN_WINDOW && current && patch.active && patch.active !== layout.active) {
      try { localStorage.setItem('adomnia.agents.selected.' + current.session.id, patch.active) } catch { /* autosave still applies */ }
    }
    set({ layout: { ...layout, ...patch } })
  },

  saveNow: async () => {
    const { current } = get()
    if (!current || OWN_WINDOW) return
    const layout = { ...get().layout, windows: await openWindows(current) }
    for (const { agentId, terminal } of current.running) {
      const text = terminalHandle(terminal.id)?.cleanText()
      if (text?.trim()) transcripts[agentId] = text
    }
    const state = await captureSnapshot()
    const payload = JSON.stringify([current.session.id, layout, state, transcripts])
    if (payload === lastSaved) return
    lastSaved = payload
    const id = current.session.id
    const copy = { ...transcripts }
    await new Promise<void>((resolve) => {
      immediateSave('agentspace', async () => {
        try { await agentSpace.SaveSession(id, JSON.stringify(layout), state, copy) } catch (reason) { lastSaved = ''; throw reason } finally { resolve() }
      })
    })
  },

  apply: (session) => set((state) => (state.current?.session.id === session.id ? { current: { ...state.current, session } } : {})),

  start: async (agent, fullMinutes) => {
    const { current } = get()
    if (!current) return
    await get().saveNow()
    const running = await agentSpace.StartAgent(current.session.id, agent.id, 0, 0, fullMinutes)
    set((state) => {
      const stopped = { ...state.stopped }
      delete stopped[agent.id]
      return { stopped, current: state.current && { ...state.current, running: [...state.current.running.filter((item) => item.agentId !== agent.id), running] } }
    })
  },

  stop: async (agentId) => {
    const { current } = get()
    if (!current) return
    await get().saveNow()
    const terminal = current.running.find((item) => item.agentId === agentId)?.terminal
    await agentSpace.StopAgent(current.session.id, agentId)
    if (terminal) await closeTerminal(terminal.id) // already closed: only forgets its history
    set((state) => ({ stopped: { ...state.stopped, [agentId]: true } }))
    await get().syncRunning()
  },

  syncRunning: async () => {
    const id = get().current?.session.id
    if (!id) return
    const [running, opened] = [(await agentSpace.Running(id)) ?? [], await agentSpace.OpenSession(id)]
    set((state) => {
      if (state.current?.session.id !== id) return {}
      const ended = state.current.running.filter((item) => item.terminal.status === 'running' && !running.some((now) => now.agentId === item.agentId))
      const stopped = { ...state.stopped, ...Object.fromEntries(ended.map((item) => [item.agentId, true as const])) }
      for (const item of running) delete stopped[item.agentId]
      return { stopped, current: { ...state.current, running, session: opened.session, project: opened.project } }
    })
  },

  run: async (work) => {
    set({ error: '' })
    try { await work(); return true } catch (reason) { set({ error: messageOf(reason) }); return false }
  },
}))

const openWindows = async (current: Opened): Promise<AgentWindow[]> =>
  (await agentSpace.AgentWindows((current.session.agents ?? []).map((item) => item.id))) ?? []

const waiting = new Map<string, () => void>()

/** The output printed before this window opened comes from the main window. */
function askHistory(terminalId: string): Promise<void> {
  return new Promise((resolve) => {
    const done = () => { waiting.delete(terminalId); resolve() }
    waiting.set(terminalId, done)
    setTimeout(done, HISTORY_WAIT_MS)
    void Events.Emit(HISTORY_ASK, terminalId)
  })
}

if (OWN_WINDOW) {
  Events.On(HISTORY, (event) => {
    const { terminalId, history } = event.data as { terminalId: string; history: unknown }
    const done = waiting.get(terminalId)
    if (!done) return
    importTerminalHistory(history)
    done()
  })
} else {
  Events.On(HISTORY_ASK, (event) => {
    const terminalId = String(event.data)
    if (useAgentSpaceStore.getState().current?.running.some((item) => item.terminal.id === terminalId)) void Events.Emit(HISTORY, { terminalId, history: exportTerminalHistory([terminalId]) })
  })
  Events.On(TRANSCRIPT, (event) => {
    const { agentId, text } = event.data as { agentId: string; text: string }
    if (text.trim()) transcripts[agentId] = text
  })
}

/** In an agent's own window: the main window, which saves the session, gets the text of this terminal. */
export function sendTranscript(agentId: string): void {
  const terminalId = runningOf(useAgentSpaceStore.getState().current, agentId)?.terminal.id
  const text = terminalHandle(terminalId ?? null)?.cleanText()
  if (text) void Events.Emit(TRANSCRIPT, { agentId, text })
}

export const isInWindow = (windows: string[], view: AgentView, agentId: string): boolean => windows.includes(agentWindowKey(view, agentId))

export const transcriptOf = (agentId: string): string => transcripts[agentId] ?? ''
export const runningOf = (current: Opened | null, agentId: string): Running | undefined => current?.running.find((item) => item.agentId === agentId)

onWindowsChanged((windows) => useAgentSpaceStore.setState({ windows }))
onAgentActivity((activity) => {
  const { current } = useAgentSpaceStore.getState()
  if (current?.session.id !== activity.sessionId) return
  useAgentSpaceStore.setState((state) => ({ activities: mergeActivity(state.activities, activity) }))
  // A reconnected server may have sent events this window missed: align on the kept list.
  if (activity.phase === 'connected') void agentSpace.Activities(activity.sessionId).then((activities) => useAgentSpaceStore.setState({ activities: activities ?? [] }))
})

onAgentSpaceChanged((sessionId) => {
  const store = useAgentSpaceStore.getState()
  if (store.current?.session.id === sessionId) void store.run(() => store.syncRunning())
})
