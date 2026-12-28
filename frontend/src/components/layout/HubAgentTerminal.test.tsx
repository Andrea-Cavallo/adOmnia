// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { beforeEach, expect, it, vi } from 'vitest'
import { HubAgentTerminal } from './HubAgentTerminal'

const api = vi.hoisted(() => ({ write: vi.fn(async () => undefined), sessions: [] as unknown[], screen: '', open: vi.fn() }))
vi.mock('@/lib/code-studio-api', () => ({ writeGoIDETerminal: api.write }))
vi.mock('@/components/code-studio/codeStudioTerminalBus', () => ({ startCodeStudioTerminalBus: () => undefined }))
vi.mock('@/components/code-studio/CodeStudioTerminalView', () => ({
  CodeStudioTerminalView: ({ terminalId }: { terminalId: string }) => <div data-terminal={terminalId} />,
  closeTerminal: async () => undefined,
  terminalHandle: () => ({ cleanText: () => api.screen, focus: () => undefined }),
}))
vi.mock('@/lib/hub-agent-api', () => ({
  listHubAgents: async () => [{ id: 'claude', name: 'Claude Code', path: '/bin/claude', connected: true }, { id: 'codex', name: 'Codex', path: '', connected: true }, { id: 'kimi', name: 'Kimi', path: '/bin/kimi', connected: false }],
  listHubAgentSessions: async () => api.sessions,
  openHubAgent: api.open,
  previewHubAgent: async () => ({ agent: 'kimi', command: 'kimi', config: '{"mcpServers":{}}', connected: false, where: '~/.kimi-code/mcp.json' }),
}))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: (select: (state: unknown) => unknown) => select({ sessions: [], activeSessionId: null }) }))
vi.mock('@/stores/environments', () => ({ useEnvironmentsStore: (select: (state: unknown) => unknown) => select({ environments: [], activeEnvId: null }) }))
const history = [{ id: 'h', request: { method: 'GET', url: 'http://api.test/orders', name: 'Orders' }, response: { status: 200 } }]
vi.mock('@/stores/tabs', () => ({ useTabsStore: (select: (state: unknown) => unknown) => select({ responseHistory: history }) }))

const running = (write: boolean) => ({ terminal: { id: 't1', status: 'running' }, plan: { agent: 'claude', name: 'Claude Code', workspace: '/w', write, command: 'claude', config: '{}' } })

async function render() {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const host = document.createElement('div')
  await act(async () => { createRoot(host).render(<HubAgentTerminal italian={false} />) })
  return { host, button: (text: string) => [...host.querySelectorAll('button')].find((item) => item.textContent?.includes(text))! }
}

beforeEach(() => { api.write.mockClear(); api.open.mockReset(); api.sessions = []; api.screen = '' })

it('starts read-only', async () => {
  api.open.mockResolvedValue(running(false))
  const { host, button } = await render()
  await act(async () => { button('Start').click() })
  expect(api.open).toHaveBeenCalledWith(expect.objectContaining({ agent: 'claude', write: false, sessionId: '' }))
  expect(host.querySelector('[data-terminal=t1]')).not.toBeNull()
})

it('reattaches to the running agent and sends a prompt, with Enter on its own', async () => {
  api.sessions = [running(true)]
  const { host, button } = await render()
  expect(host.querySelector('[data-terminal=t1]')).not.toBeNull()
  await act(async () => { button('Stress test').click(); await new Promise((done) => { setTimeout(done, 250) }) })
  expect(api.write).toHaveBeenNthCalledWith(1, 't1', expect.stringContaining('GET http://api.test/orders'))
  expect(api.write).toHaveBeenNthCalledWith(2, 't1', '\r')
})

it('keeps write prompts disabled in a read-only session', async () => {
  api.sessions = [running(false)]
  const { button } = await render()
  expect(button('Stress test').disabled).toBe(true)
  expect(button('Running containers').disabled).toBe(false)
})

it('never answers the folder-trust question of the agent', async () => {
  api.sessions = [running(true)]
  api.screen = 'Trust this folder?\n1. Yes, I trust this folder\nenter to confirm'
  const { host, button } = await render()
  await act(async () => { button('Stress test').click() })
  expect(api.write).not.toHaveBeenCalled()
  expect(host.querySelector('[role=alert]')?.textContent).toContain('Answer the agent')
})

it('says how to connect an agent that only reads its own configuration', async () => {
  const { host, button } = await render()
  expect(host.textContent).not.toContain('add adOmnia once')
  const select = host.querySelector('select')!
  await act(async () => { select.value = 'kimi'; select.dispatchEvent(new Event('change', { bubbles: true })) })
  expect(host.textContent).toContain('Kimi reads MCP servers only from its own configuration')
  await act(async () => { button('Show how').click() })
  expect(host.textContent).toContain('Add once to ~/.kimi-code/mcp.json')
})
