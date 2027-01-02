import { create } from 'zustand'
import { Events } from '@wailsio/runtime'
import * as RemoteSSH from '../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import type { Profile, Prompt, Status, HostKey, Recent } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'
import type { Listing } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/models'
import type { GoIDESession } from '@/lib/code-studio-api'
import { useCodeStudioStore, type GoIDEEditorDocument } from './codeStudio'
import { hasActiveGoIDERuns, listGoIDERuns, stopGoIDERun } from '@/lib/code-studio-api'
import { useCodeStudioLspStore } from './codeStudioLsp'
import { useIdeLanguageServersStore } from './ideLanguageServers'
import { useCodeStudioVCSStore } from './codeStudioVcs'
import { subscribeRemotePortsEvents } from './codeStudioRemotePorts'
import { isRemoteSessionId } from '@/lib/code-studio/goideRemoteRouting'
import { saveTextFile } from '@/lib/fileUtils'

export type RemoteStep = 'connect' | 'hostkey' | 'browse' | 'manage'

interface RemoteSSHState {
  open: boolean
  step: RemoteStep
  busy: boolean
  error: string | null
  aliases: string[]
  profiles: Profile[]
  recents: Recent[]
  statuses: Record<string, Status>
  prompt: { key: HostKey; token: string; label: string } | null
  /** Open questions of ssh (passphrase, password, bastion key). Answers are never kept here. */
  asks: Prompt[]
  connectionId: string | null
  /** Connection that API requests, load tests, brokers and network tools start from; '' is this computer. */
  route: string
  /** The connect dialog was opened to choose where requests start from: no folder is needed afterwards. */
  forRequests: boolean
  routeRequests: (connectionId: string) => Promise<void>
  listing: Listing | null
  logs: string
  /** Esito dell'ultima operazione di manutenzione (es. Remove inactive helpers). */
  notice: string | null
  /** Disconnect waiting for Save/Discard: the dirty documents of that connection. */
  unsaved: { connectionId: string; documents: GoIDEEditorDocument[] } | null
  show: (step?: RemoteStep, connectionId?: string | null, forRequests?: boolean) => Promise<void>
  close: () => void
  connect: (profile: Profile) => Promise<void>
  /** Forgets a saved host. Open connections, recents and known_hosts are not touched. */
  deleteProfile: (id: string) => Promise<void>
  acceptHostKey: () => Promise<void>
  cancel: () => void
  browse: (path: string, append?: boolean) => Promise<void>
  openFolder: (path: string) => Promise<void>
  reconnect: (connectionId: string) => Promise<void>
  disconnect: (connectionId: string, discardDocuments?: boolean) => Promise<void>
  settleUnsaved: (save: boolean) => Promise<void>
  answerAsk: (id: string, answer: string | null) => Promise<void>
  loadLogs: (connectionId: string) => Promise<void>
  saveLogs: (connectionId: string) => Promise<void>
  /** Delete the helper versions on the server that no connection runs; returns the removed names. */
  removeInactiveHelpers: (connectionId: string) => Promise<void>
}

/** Phase, message and recovery action of a Remote SSH error (internal/remotessh/client/errors.go). */
export function describeRemoteError(error: unknown): string {
  const text = error instanceof Error ? error.message : String(error)
  const cause = error instanceof Error ? (error as { cause?: { phase?: string; action?: string } | null }).cause : null
  return `${cause?.phase ? `${cause.phase}: ` : ''}${text}${cause?.action ? `\n${cause.action}` : ''}`
}
const message = describeRemoteError

/** Connection id of a remote session id (ssh~<connection>~<session>), or null for local sessions. */
export function connectionOfSession(sessionId: string | null | undefined): string | null {
  if (!isRemoteSessionId(sessionId)) return null
  return sessionId.split('~')[1] || null
}

/** Changes made while the connection was down sent no events: re-check open files and loaded folders. */
async function resyncSessions(sessions: GoIDESession[]): Promise<void> {
  const studio = useCodeStudioStore.getState()
  studio.clearError() // "not active, reconnect" is no longer true
  await Promise.all(sessions.map((session) => studio.handleFilesChanged(session.id, { changes: [], overflow: true, limited: false })))
  // The new helper has no gopls and only knows the saved text: buffers first, then the server.
  const { resyncCodeStudioSession } = await import('@/components/code-studio/codeStudioLspSync')
  await Promise.all(sessions.map(async (session) => {
    await resyncCodeStudioSession(session.id)
    await useCodeStudioLspStore.getState().ensureStarted(session.id)
    // The other languages' servers died with the old helper too, whether their entry says "ready" or already "stopped".
    const servers = useIdeLanguageServersStore.getState()
    const lost = Object.entries(servers.servers[session.id] ?? {}).filter(([, entry]) => !entry.userStopped && entry.state !== 'missing')
    await Promise.all(lost.map(([language]) => servers.restart(session.id, language)))
  }))
  // A commit or push cut by the lost connection may have finished: show the real branch state.
  await Promise.all(sessions.map((session) => useCodeStudioVCSStore.getState().refreshStatus(session.id)))
}

/** A folder with a running process does not close: stop its runs (installs too) and wait for them to end. */
async function stopRuns(sessionId: string): Promise<void> {
  const running = (await listGoIDERuns(sessionId)).filter((run) => run.status === 'running')
  await Promise.all(running.map((run) => stopGoIDERun(run.id)))
  for (let attempt = 0; attempt < 40 && await hasActiveGoIDERuns(sessionId); attempt++) await new Promise((resolve) => setTimeout(resolve, 250))
}

/** The last folder listing asked for: a slow answer to an older one is dropped. */
let lastBrowse = 0

const openSessions = (connectionId: string) => useCodeStudioStore.getState().sessions.filter((session) => connectionOfSession(session.id) === connectionId)

/** After a sign-in: requests need no folder, Code Studio asks for one. */
async function arrive(connectionId: string): Promise<void> {
  const store = useRemoteSSHStore.getState()
  if (store.forRequests) {
    useRemoteSSHStore.setState({ open: false, forRequests: false })
    return store.routeRequests(connectionId)
  }
  useRemoteSSHStore.setState({ step: 'browse' })
  await store.browse('')
}

export const useRemoteSSHStore = create<RemoteSSHState>((set, get) => ({
  open: false, step: 'connect', busy: false, error: null, aliases: [], profiles: [], recents: [],
  statuses: {}, prompt: null, connectionId: null, listing: null, logs: '', unsaved: null, notice: null, asks: [], route: '', forRequests: false,

  routeRequests: async (connectionId) => {
    try {
      await RemoteSSH.RouteRequests(connectionId)
      set({ route: connectionId })
    } catch (error) { set({ error: message(error), open: true, step: 'connect' }) }
  },

  show: async (step = 'connect', connectionId = null, forRequests = false) => {
    const ready = Object.values(get().statuses).find((status) => status.state === 'ready')
    const target = connectionId ?? (step === 'browse' ? ready?.connectionId ?? null : null)
    set({ open: true, forRequests, error: null, notice: null, step: step === 'browse' && !target ? 'connect' : step, connectionId: target, prompt: null })
    try {
      const [hosts, recents, statuses] = await Promise.all([RemoteSSH.ListHosts(), RemoteSSH.ListRecents(), RemoteSSH.Statuses()])
      set({ aliases: hosts.aliases ?? [], profiles: hosts.profiles ?? [], recents: recents ?? [], statuses: Object.fromEntries((statuses ?? []).map((s) => [s.connectionId, s])) })
      if (get().step === 'browse' && target) await get().browse('')
      if (step === 'manage' && target) await get().loadLogs(target)
    } catch (error) { set({ error: message(error) }) }
  },
  close: () => { if (!get().busy) set({ open: false, prompt: null, listing: null }) },

  connect: async (profile) => {
    set({ busy: true, error: null })
    try {
      const saved = profile.id ? profile : await RemoteSSH.SaveProfile(profile)
      // The backend reuses the entry of the same host: replace it here too.
      set((state) => ({ profiles: state.profiles.some((item) => item.id === saved.id) ? state.profiles.map((item) => item.id === saved.id ? saved : item) : [...state.profiles, saved] }))
      const result = await RemoteSSH.Connect(saved)
      set({ connectionId: result.status.connectionId })
      if (result.hostKeyPrompt && result.promptToken) {
        set({ step: 'hostkey', prompt: { key: result.hostKeyPrompt, token: result.promptToken, label: result.status.label } })
      } else await arrive(result.status.connectionId)
    } catch (error) { set({ error: message(error) }) }
    finally { set({ busy: false }) }
  },

  deleteProfile: async (id) => {
    try {
      await RemoteSSH.DeleteProfile(id)
      set((state) => ({ error: null, profiles: state.profiles.filter((profile) => profile.id !== id) }))
    } catch (error) { set({ error: message(error) }) }
  },

  acceptHostKey: async () => {
    const prompt = get().prompt
    if (!prompt) return
    set({ busy: true, error: null })
    try {
      const result = await RemoteSSH.AcceptHostKey(prompt.token)
      if (result.hostKeyPrompt && result.promptToken) {
        const error = result.hostKeyPrompt.fingerprint === prompt.key.fingerprint
          ? 'The key was accepted, but ssh still does not find it in known_hosts. Check UserKnownHostsFile in your ssh config and which ssh comes first on PATH.'
          : 'The server now presents a different key. Compare the new fingerprint before trusting it.'
        return set({ prompt: { key: result.hostKeyPrompt, token: result.promptToken, label: result.status.label }, error })
      }
      set({ prompt: null, step: 'browse', connectionId: result.status.connectionId })
      if (openSessions(result.status.connectionId).length) {
        // Asked during a Reconnect: the open folders still need their new helper sessions.
        set({ open: false })
        return await get().reconnect(result.status.connectionId)
      }
      await arrive(result.status.connectionId)
    } catch (error) { set({ error: message(error), step: 'connect', prompt: null }) }
    finally { set({ busy: false }) }
  },

  cancel: () => {
    const id = get().connectionId
    if (id) void RemoteSSH.Cancel(id)
  },

  browse: async (path, append = false) => {
    const id = get().connectionId
    if (!id) return
    const request = ++lastBrowse
    try {
      const offset = append ? get().listing?.nextOffset ?? 0 : 0
      const listing = await RemoteSSH.Browse(id, path, offset, 200)
      if (request !== lastBrowse) return // a newer folder is already asked for or shown
      set((state) => ({ error: null, listing: append && state.listing ? { ...listing, entries: [...state.listing.entries, ...listing.entries] } : listing }))
    } catch (error) { if (request === lastBrowse) set({ error: message(error) }) }
  },

  openFolder: async (path) => {
    const id = get().connectionId
    if (!id) return
    set({ busy: true, error: null })
    try {
      const session = await RemoteSSH.OpenFolder(id, path) as unknown as GoIDESession
      const reopened = openSessions(id).some((item) => item.id === session.id)
      useCodeStudioStore.setState((state) => ({ sessions: [...state.sessions.filter((item) => item.id !== session.id), session], activeSessionId: session.id }))
      set({ open: false, listing: null })
      await useCodeStudioStore.getState().selectSession(session.id)
      // The folder was open before the connection dropped: its helper is new, its buffers are not.
      if (reopened) await resyncSessions([session])
    } catch (error) { set({ error: message(error) }) }
    finally { set({ busy: false }) }
  },

  reconnect: async (connectionId) => {
    set({ busy: true, error: null, connectionId })
    try {
      const result = await RemoteSSH.Reconnect(connectionId)
      if (result.hostKeyPrompt && result.promptToken) set({ open: true, step: 'hostkey', prompt: { key: result.hostKeyPrompt, token: result.promptToken, label: result.status.label } })
      else await resyncSessions(openSessions(connectionId))
    } catch (error) { set({ error: message(error), open: true, step: 'manage' }) }
    finally { set({ busy: false }) }
  },

  disconnect: async (connectionId, discardDocuments = false) => {
    const studio = useCodeStudioStore.getState()
    const documents = studio.documents.filter((item) => item.dirty && connectionOfSession(item.document.sessionId) === connectionId)
    if (documents.length && !discardDocuments) return set({ unsaved: { connectionId, documents } })
    const remote = studio.sessions.filter((session) => connectionOfSession(session.id) === connectionId)
    for (const session of remote) {
      await studio.selectSession(session.id)
      await stopRuns(session.id)
      if (!await useCodeStudioStore.getState().closeActiveSession(discardDocuments)) return
    }
    await RemoteSSH.Disconnect(connectionId)
    set({ open: false })
  },

  settleUnsaved: async (save) => {
    const pending = get().unsaved
    if (!pending) return
    set({ unsaved: null })
    if (save) {
      for (const item of pending.documents) {
        // A refused save (conflict) keeps the connection up and shows the editor, where the banner explains it.
        if (!await useCodeStudioStore.getState().saveDocument(item.document.id)) return set({ open: false })
      }
    }
    await get().disconnect(pending.connectionId, true)
  },

  answerAsk: async (id, answer) => {
    set((state) => ({ asks: state.asks.filter((ask) => ask.id !== id) }))
    try { await RemoteSSH.AnswerPrompt(id, answer ?? '', answer !== null) } catch (error) { set({ error: message(error) }) }
  },

  saveLogs: async (connectionId) => {
    try {
      const path = await saveTextFile('adomnia-remote-ssh.log', await RemoteSSH.LogReport(connectionId))
      if (path) set({ error: null, notice: `Logs saved to ${path}` })
    } catch (error) { set({ error: message(error) }) }
  },

  loadLogs: async (connectionId) => {
    try { set({ logs: await RemoteSSH.Logs(connectionId) }) } catch (error) { set({ error: message(error) }) }
  },

  removeInactiveHelpers: async (connectionId) => {
    set({ busy: true, error: null, notice: null })
    try {
      const removed = await RemoteSSH.RemoveInactiveHelpers(connectionId)
      set({ notice: removed?.length ? `Removed inactive helper ${removed.length === 1 ? 'version' : 'versions'}: ${removed.join(', ')}` : 'No inactive helper versions on this server.' })
    } catch (error) { set({ error: message(error) }) }
    finally { set({ busy: false }) }
  },
}))

/** Connects to a saved host to choose a folder, as from the connect dialog. */
export async function openSavedHost(profileId: string): Promise<void> {
  await useRemoteSSHStore.getState().show()
  const { profiles, connect } = useRemoteSSHStore.getState()
  const profile = profiles.find((item) => item.id === profileId)
  if (profile) await connect(profile)
}

let subscribed = false
/** Lifecycle events from internal/remotessh/client (remote-ssh:state). Idempotent. */
export function subscribeRemoteSSHEvents(): void {
  if (subscribed) return
  subscribed = true
  subscribeRemotePortsEvents()
  void RemoteSSH.Prompts().then((asks) => useRemoteSSHStore.setState({ asks: asks ?? [] })).catch(() => undefined) // later ones arrive as events
  void Promise.all([RemoteSSH.Statuses(), RemoteSSH.RequestRoute()]).then(([statuses, route]) => useRemoteSSHStore.setState((state) => (
    { route, statuses: { ...Object.fromEntries((statuses ?? []).map((status) => [status.connectionId, status])), ...state.statuses } }
  ))).catch(() => undefined) // no desktop backend (tests, browser preview)
  Events.On('remote-ssh:route', (event) => {
    useRemoteSSHStore.setState({ route: (event.data as { connectionId: string }).connectionId })
  })
  Events.On('remote-ssh:prompt', (event) => {
    const ask = event.data as Prompt
    if (ask?.id) useRemoteSSHStore.setState((state) => ({ asks: [...state.asks.filter((item) => item.id !== ask.id), ask] }))
  })
  Events.On('remote-ssh:prompt-closed', (event) => {
    useRemoteSSHStore.setState((state) => ({ asks: state.asks.filter((ask) => ask.id !== event.data) }))
  })
  Events.On('remote-ssh:state', (event) => {
    const status = event.data as Status
    if (status?.connectionId) useRemoteSSHStore.setState((state) => ({ statuses: { ...state.statuses, [status.connectionId]: status } }))
  })
}
