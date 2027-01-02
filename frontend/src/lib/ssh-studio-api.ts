import { Events } from '@wailsio/runtime'
import { create } from 'zustand'
import * as SSH from '../../bindings/github.com/Andrea-Cavallo/adOmnia/sshstudio'
import * as Remote from '../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import type { Connection, State, Stats, Transfer, Tunnel } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/sshstudio/models'
import type { Profile } from '../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'

export { SSH }
export type { Connection, Stats, Transfer, Tunnel, Profile }

interface SshStudioState {
  profiles: Profile[]
  aliases: string[]
  connections: Connection[]
  transfers: Transfer[]
  tunnels: Tunnel[]
  load: () => Promise<void>
  save: (profile: Profile) => Promise<Profile>
  remove: (id: string) => Promise<void>
}

const fromState = (state: State) => ({ connections: state.connections ?? [], transfers: state.transfers ?? [], tunnels: state.tunnels ?? [] })

export const useSshStudio = create<SshStudioState>((set, get) => ({
  profiles: [], aliases: [], connections: [], transfers: [], tunnels: [],
  load: async () => {
    const [hosts, state] = await Promise.all([Remote.ListHosts(), SSH.State()])
    set({ profiles: hosts.profiles ?? [], aliases: hosts.aliases ?? [], ...fromState(state) })
  },
  save: async (profile) => {
    const saved = await Remote.SaveProfile(profile)
    await get().load()
    return saved
  },
  remove: async (id) => {
    await SSH.Disconnect(id)
    await Remote.DeleteProfile(id)
    await get().load()
  },
}))

let subscribed = false

/** One subscription for the life of the window: transfers and tunnels go on while the panel is hidden. */
export function startSshStudio(): void {
  if (subscribed) return
  subscribed = true
  Events.On('ssh-studio:state', (event) => useSshStudio.setState(fromState(event.data as State)))
  SSH.State().then((state) => useSshStudio.setState(fromState(state))).catch(() => undefined) // the next event brings it
}

/** Traffic changes without an event: the views that show it ask. */
export async function refreshSshStudio(): Promise<void> {
  useSshStudio.setState(fromState(await SSH.State()))
}

/** Name of the request route that starts from a connected host (OwnerPrefix in internal/sshstudio). */
const ROUTE = 'ssh-studio:'
export const routeOf = (host: string): string => ROUTE + host
export const hostOfRoute = (route: string): string | null => (route.startsWith(ROUTE) ? route.slice(ROUTE.length) : null)

export const errorText = (error: unknown): string => (error instanceof Error ? error.message : String(error))

export function formatBytes(bytes: number): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  const step = bytes > 0 ? Math.min(Math.floor(Math.log2(bytes) / 10), units.length - 1) : 0
  return `${(bytes / 1024 ** step).toFixed(step ? 1 : 0)} ${units[step]}`
}

/** Saved hosts by group, ungrouped first, filtered by name, address, group and tag. */
export function groupHosts(profiles: Profile[], query: string): [string, Profile[]][] {
  const needle = query.trim().toLowerCase()
  const groups = new Map<string, Profile[]>()
  for (const profile of profiles) {
    if (needle && ![profile.name, profile.alias, profile.host, profile.user, profile.group, ...(profile.tags ?? [])].some((text) => text?.toLowerCase().includes(needle))) continue
    const group = profile.group ?? ''
    groups.set(group, [...(groups.get(group) ?? []), profile])
  }
  return [...groups].sort(([a], [b]) => a.localeCompare(b))
}

export const parentFolder = (path: string): string => path.replace(/\/+$/, '').replace(/\/[^/]*$/, '') || '/'
export const joinPath = (folder: string, name: string): string => `${folder.replace(/\/+$/, '')}/${name}`

export const parseTags = (text: string): string[] => [...new Set(text.split(',').map((tag) => tag.trim()).filter(Boolean))]

export const MAX_PANES = 4
/** Terminals side by side after choosing one: it takes the place of the focused one, unless it is already visible. */
export const showPane = (panes: string[], focused: string | undefined, id: string): string[] =>
  panes.includes(id) ? panes : focused && panes.includes(focused) ? panes.map((pane) => (pane === focused ? id : pane)) : [id]

export interface Load { cpu: number; received: number; sent: number }
/** CPU percentage and bytes per second between two readings; null after a restart of the server. */
export function loadBetween(before: Stats, after: Stats): Load | null {
  const seconds = after.uptime - before.uptime
  const ticks = after.cpuTotal - before.cpuTotal
  if (seconds <= 0 || ticks <= 0) return null
  const rate = (from: number, to: number) => Math.max(0, to - from) / seconds // an interface may disappear
  return { cpu: Math.min(100, Math.max(0, (after.cpuBusy - before.cpuBusy) / ticks * 100)), received: rate(before.received, after.received), sent: rate(before.sent, after.sent) }
}

export function formatUptime(seconds: number): string {
  const [days, hours, minutes] = [Math.floor(seconds / 86400), Math.floor(seconds / 3600) % 24, Math.floor(seconds / 60) % 60]
  return days ? `${days}d ${hours}h` : `${hours}h ${minutes}m`
}
