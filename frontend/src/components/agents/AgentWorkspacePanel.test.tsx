// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { beforeEach, expect, it, vi } from 'vitest'
import { blankRequest } from '@/lib/types'
import { exportSessionView, importSessionView } from '@/lib/sessionViewState'
import { useAgentSpaceStore } from '@/stores/agentSpace'
import { useStudioToastStore } from '@/stores/toasts'
import { ToastStack } from '@/components/ui/ToastStack'
import { useAppStore } from '@/stores/app'
import { useTabsStore } from '@/stores/tabs'

const api = vi.hoisted(() => ({
  states: {} as Record<string, string>,
  StartAgent: vi.fn(), SaveAgent: vi.fn(),
}))
const agent = { id: 'a1', name: 'Reader', cli: 'opencode', model: 'qwen', localUrl: 'http://127.0.0.1:11434/v1', folder: '', profile: 'read', deny: ['api', 'kafka'], conversation: '' }
const project = { id: 'p', name: 'Payments', folder: 'C:/payments', refs: {}, updatedAt: '2026-12-28T10:00:00Z' }
const session = (id: string) => ({ id, projectId: 'p', name: id, agents: id === 'one' ? [agent, { ...agent, id: 'a2', name: 'Writer', cli: 'codex' }] : [agent], layout: '{"view":"grid"}', updatedAt: '2026-12-28T10:00:00Z' })

vi.mock('@/lib/agent-space-api', () => ({
  onAgentSpaceChanged: () => () => undefined, onAgentActivity: () => () => undefined, onWindowsChanged: () => () => undefined,
  AgentView: { AgentTerminal: 'terminal', AgentActivity: 'activity' }, agentWindowKey: (view: string, id: string) => `agent-${view}-${id}`,
  discoverLocalServers: () => Promise.resolve([]),
  agentSpace: {
    Overview: () => Promise.resolve([{ project, folderMissing: false, sessions: [session('one'), session('two')] }]),
    OpenSession: (id: string) => Promise.resolve({ project: { project, folderMissing: false }, session: session(id), content: { state: api.states[id] ?? '', transcripts: { a1: 'old output' } }, running: [] }),
    SaveSession: (id: string, _layout: string, state: string) => { api.states[id] = state; return Promise.resolve() },
    CloseSession: () => Promise.resolve(), Activities: () => Promise.resolve([]), AgentWindows: () => Promise.resolve([]), Running: () => Promise.resolve([]), Processes: () => Promise.resolve([]),
    Abilities: () => Promise.resolve({ profiles: ['read', 'write', 'full'], model: true, local: true, resumes: false }),
    StartAgent: api.StartAgent, SaveAgent: api.SaveAgent,
  },
}))
vi.mock('@/components/code-studio/CodeStudioTerminalView', () => ({ CodeStudioTerminalView: () => null, terminalHandle: () => undefined, closeTerminal: () => Promise.resolve() }))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: { getState: () => ({ sessions: [], documents: [], activeSessionId: null, activeDocumentBySession: {} }) } }))

import { AgentWorkspacePanel } from './AgentWorkspacePanel'

beforeEach(() => { useTabsStore.setState({ tabs: [], activeTabId: null }); importSessionView({}); useStudioToastStore.setState({ toasts: [] }) })

const work = (name: string) => {
  useTabsStore.setState({ tabs: [{ id: name, request: { ...blankRequest('GET', name), url: `http://${name}` }, dirty: false, response: null, loading: false }] as never, activeTabId: name })
  importSessionView({ 'kafka.keyFilter': name })
}

const settle = () => act(async () => { await new Promise((resolve) => { setTimeout(resolve, 20) }) })
const buttons = (label: string) => [...document.querySelectorAll('button')].filter((item) => (item.getAttribute('aria-label') ?? item.textContent) === label)
// ponytail: a fixed 20 ms settle races the async overview on a loaded CI runner; wait for the target instead.
const click = async (label: string, index = 0) => {
  await vi.waitFor(() => { expect(buttons(label)[index]).toBeDefined() })
  act(() => buttons(label)[index].click())
  await settle()
}

it('gives each session back its own requests and filters without starting anything', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const store = useAgentSpaceStore.getState()
  for (const id of ['one', 'two']) { await store.open(id); work(id); await store.close() }
  const root = createRoot(document.body.appendChild(document.createElement('div')))
  act(() => root.render(<><AgentWorkspacePanel /><ToastStack /></>))
  await settle()
  for (const [index, id] of ['one', 'two'].entries()) {
    await click('Resume session', index)
    expect(document.body.textContent).toContain(`Payments / ${id}`)
    expect(useTabsStore.getState().tabs.map((tab) => tab.request.url)).toEqual([`http://${id}`])
    expect(exportSessionView()['kafka.keyFilter']).toBe(id)
    expect(document.body.textContent).toContain('old output')
    if (id === 'one') await click('Close session')
  }
  // The local model is off: the user chooses, nothing moves to the cloud.
  // Retry and Change model now live in the warning toast, not in a bar on top of the panel.
  await click('Start')
  expect(buttons('Retry')).toHaveLength(1)
  expect(buttons('Change model')).toHaveLength(1)
  expect(useStudioToastStore.getState().toasts.map((toast) => toast.kind)).toEqual(['warning'])
  expect(api.StartAgent).not.toHaveBeenCalled()
  act(() => root.unmount())
  await store.close()
})

it('restores the last agent per session and keeps the terminal mounted during navigation', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  useAppStore.setState({ activeRail: 'agents' })
  const store = useAgentSpaceStore.getState()
  await store.open('one')
  const host = document.body.appendChild(document.createElement('div'))
  const root = createRoot(host)
  act(() => root.render(<AgentWorkspacePanel />))
  await settle()
  const selected = () => host.querySelector('.aw-agent[aria-current=true] strong')?.textContent
  const choose = async (selector: string, index: number) => {
    act(() => host.querySelectorAll<HTMLButtonElement>(selector)[index].click())
    await settle()
  }
  await vi.waitFor(() => { expect(selected()).toBe('Reader') })
  expect(host.querySelector('.aw-terminals')?.getAttribute('data-single')).toBe('true')
  expect(host.querySelectorAll('.aw-folder-head')).toHaveLength(1)
  expect(host.querySelector('.aw-folder-head small')?.textContent).toBe('2')
  await choose('.aw-folder-head', 0)
  expect(host.querySelectorAll('.aw-agent')).toHaveLength(0)
  expect(useAgentSpaceStore.getState().layout.collapsedFolders).toEqual(['c:/payments'])
  await choose('.aw-folder-head', 0)
  await click('Permissions')
  const menuItem = (title: string) => document.querySelector<HTMLButtonElement>(`[role=menuitem][title="${title}"]`)
  expect(menuItem('Read-only')?.getAttribute('aria-checked')).toBe('true')
  expect(document.querySelectorAll('[role=menuitem]:disabled')).toHaveLength(3)
  act(() => menuItem('Read-only')!.click())
  await settle()
  expect(api.SaveAgent).not.toHaveBeenCalled()
  await click('Follow activity')
  expect(menuItem('Stay in terminal')?.getAttribute('aria-checked')).toBe('true')
  act(() => menuItem('Activity in tab')!.click())
  await settle()
  expect(useAgentSpaceStore.getState().layout.follow.a1).toBe(true)
  await click('Follow activity')
  act(() => menuItem('Stay in terminal')!.click())
  await settle()
  const reader = host.querySelector('section[aria-label="Reader"]')
  await choose('.aw-agent', 1)
  expect(selected()).toBe('Writer')
  expect(host.querySelector('section[aria-label="Reader"]')).toBe(reader)
  await choose('.aw-history button', 1)
  expect(selected()).toBe('Reader')
  await choose('.aw-history button', 0)
  expect(selected()).toBe('Writer')
  await click('Sidebar')
  expect(host.querySelectorAll('[role=tab]')).toHaveLength(2)
  await click('Sidebar')
  act(() => root.unmount())
  await store.close()
  useTabsStore.setState({ tabs: [], activeTabId: null })
  const reopened = createRoot(host)
  act(() => reopened.render(<AgentWorkspacePanel />))
  await settle()
  expect(selected()).toBe('Writer')
  expect(api.StartAgent).not.toHaveBeenCalled()
  act(() => reopened.unmount())
  await store.close()
  host.remove()
})
