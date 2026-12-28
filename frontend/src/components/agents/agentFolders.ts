import type { SpaceAgent } from '@/lib/agent-space-api'

export function agentFolders<T extends Pick<SpaceAgent, 'id' | 'folder'>>(agents: T[], projectFolder: string, running: { agentId: string; folder: string }[]) {
  const paths = new Map(running.map(run => [run.agentId, run.folder]))
  const groups = new Map<string, { key: string; path: string; name: string; agents: T[] }>()
  for (const agent of agents) {
    const path = paths.get(agent.id) || agent.folder || projectFolder
    const windows = /^(?:[a-z]:[\\/]|\\\\)/i.test(path)
    const normalized = (windows ? path.replace(/\\/g, '/') : path).replace(/\/+$/, '') || '/'
    const key = windows ? normalized.toLowerCase() : normalized
    const name = normalized.split('/').pop() || path
    const group = groups.get(key) ?? { key, path, name, agents: [] as T[] }
    group.agents.push(agent)
    groups.set(key, group)
  }
  const folders = [...groups.values()]
  return folders.map(folder => folders.some(other => other !== folder && other.name === folder.name)
    ? { ...folder, name: folder.path }
    : folder)
}
