import { Call } from '@wailsio/runtime'
import { create } from 'zustand'

export interface Change {
  Branch: string; Head: string; Base: string; Author: string; Subject: string
  Files: string[] | null; Overlap: string[] | null; Diverged: boolean; New: boolean; Current: boolean
}
export interface Notice extends Change {
  repo: string; root: string; at: number; actor?: string
}
type Result = { Refs: Record<string, string>; Updates: Change[] | null; Host: string }
type Actor = { Branch: string; Head: string; At: string; Login: string }
const call = <T>(name: string, ...args: unknown[]) => Call.ByName('main.AgentSpace.Live' + name, ...args) as Promise<T>
const key = 'adomnia.git.activity.v1'
export const pathKey = (value: string) => {
  const clean = value.replace(/\\/g, '/').replace(/\/+$/, '')
  return /^[a-z]:|^\/\//i.test(clean) ? clean.toLowerCase() : clean
}
export function applies(change: Notice, path: string, overlap = false) {
  const repo = pathKey(change.repo)
  const target = pathKey(path)
  if (!target) return false
  if (repo === target || (repo.startsWith(target + '/') && pathKey(change.root) === target)) return !overlap || !!change.Overlap?.length
  if (!target.startsWith(repo + '/')) return false
  const files = overlap ? change.Overlap : change.Files
  return !!files?.some(file => pathKey(repo + '/' + file).startsWith(target + '/'))
}
export const severity = (item: Notice, path: string) => item.Diverged ? 'diverged' : applies(item, path, true) ? 'overlap' : item.New ? 'branch' : 'incoming'
export const noticeID = (item: Notice) => JSON.stringify([pathKey(item.repo), item.Branch, item.Head])

interface Activity { notices: Notice[]; seconds: number; busy: boolean; errors: Record<string,string> }
function initial(): Activity {
  let notices: Notice[] = []
  let seconds = 60
  try {
    const saved = JSON.parse(localStorage.getItem(key) || '{}')
    if (Array.isArray(saved.notices)) notices = saved.notices
    if ([0, 30, 60, 120, 300].includes(saved.seconds)) seconds = saved.seconds
  } catch { /* no saved activity */ }
  return { notices, seconds, errors: {}, busy: false }
}
export const useLiveGit = create<Activity>(() => initial())
const roots = new Map<string, number>()
let timer: ReturnType<typeof setTimeout> | undefined
const persist = (patch: Partial<Activity>) => {
  useLiveGit.setState(patch)
  const { notices, seconds } = useLiveGit.getState()
  try { localStorage.setItem(key, JSON.stringify({ notices, seconds })) } catch { /* memory only */ }
}
function schedule(delay?: number) {
  clearTimeout(timer)
  const { seconds, busy } = useLiveGit.getState()
  if (seconds && roots.size && !busy) timer = setTimeout(() => void pollActivity(), delay ?? seconds * 1000)
}
export function monitor(root: string) {
  roots.set(root, (roots.get(root) ?? 0) + 1)
  if (roots.get(root) === 1) schedule(500)
  return () => {
    const count = roots.get(root) ?? 0
    if (count > 1) roots.set(root, count - 1)
    else roots.delete(root)
    if (!roots.size) clearTimeout(timer)
  }
}
export function interval(seconds: number) { persist({ seconds }); schedule(0) }
export function dismiss(item: Notice) {
  persist({ notices: useLiveGit.getState().notices.filter(n => noticeID(n) !== noticeID(item)) })
}
export const details = (n: Notice) => call<string>('Details', n.root, n.repo, n.Base, n.Head)
export async function pull(n: Notice) {
  await call<void>('Pull', n.root, n.repo, n.Branch, n.Head)
  persist({ notices: useLiveGit.getState().notices.filter(item => item.repo !== n.repo || item.Branch !== n.Branch || item.at > n.at) })
}
async function actors(root: string, repo: string, host: string) {
  let token = ''
  try {
    const { loadGitProfiles, matchingGitProfile } = await import('@/lib/gitProfiles')
    const profile = matchingGitProfile(loadGitProfiles(), ['https://' + host])
    if (profile?.tokenRef && profile.provider + '.com' === host && !profile.baseURL) {
      token = await (await import('@/lib/vaultRefs')).resolveSecret(profile.tokenRef)
    }
  } catch { /* public events may still be available */ }
  return await call<Actor[]>('Actors', root, repo, host, token) ?? []
}
async function check(root: string, repo: string) {
  const refKey = key + '.refs.' + pathKey(repo)
  let previous = null
  try { previous = JSON.parse(localStorage.getItem(refKey) || 'null') } catch { /* use local refs */ }
  const response = await call<Result>('Poll', root, repo, previous)
  const fresh = (response.Updates ?? []).map(change => ({ ...change, repo, root, at: Date.now() }))
  const ids = new Set(fresh.map(noticeID))
  if (fresh.length) persist({ notices: [...fresh, ...useLiveGit.getState().notices.filter(n => !ids.has(noticeID(n)))].slice(0, 250) })
  try { localStorage.setItem(refKey, JSON.stringify(response.Refs)) } catch { /* use local refs */ }
  if (response.Host && useLiveGit.getState().notices.some(n => n.repo === repo && !n.actor && Date.now() - n.at < 15 * 60000)) {
    const events = await actors(root, repo, response.Host)
    if (events.length) persist({ notices: useLiveGit.getState().notices.map(n => {
      if (n.repo !== repo || n.actor) return n
      const event = events.find(e => e.Head === n.Head && e.Branch === n.Branch)
      return event ? { ...n, actor: event.Login, at: Date.parse(event.At) || n.at } : n
    }) })
  }
}
export async function pollActivity() {
  if (useLiveGit.getState().busy) return
  useLiveGit.setState({ busy: true })
  const errors: Record<string, string> = {}
  const queue = new Map<string, { root: string; repo: string }>()
  try {
    for (const root of roots.keys()) {
      try {
        const repos = await call<string[]>('Repositories', root)
        const allowed = new Set((repos ?? []).map(pathKey))
        const before = useLiveGit.getState().notices
        const after = before.filter(n => pathKey(n.root) !== pathKey(root) || allowed.has(pathKey(n.repo)))
        if (after.length !== before.length) persist({ notices: after })
        for (const repo of repos ?? []) {
          const existing = queue.get(pathKey(repo))
          if (!existing || root.length < existing.root.length) queue.set(pathKey(repo), { root, repo })
        }
      } catch (e) { errors[root] = String(e) }
    }
    const pending = Array.from(queue.values())
    async function worker() {
      while (pending.length) {
        const { root, repo } = pending.shift()!
        try { await check(root, repo) } catch (e) { errors[repo] = String(e) }
      }
    }
    await Promise.all([worker(), worker(), worker()])
  } finally {
    useLiveGit.setState({ errors, busy: false })
    schedule()
  }
}
