// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

// The chat talks to the backend through these; every one is stubbed so the test
// only exercises the composer behaviour (focus, draft timing, busy state).
vi.mock('@wailsio/runtime', async (importOriginal) => ({ ...(await importOriginal<object>()), Browser: { OpenURL: vi.fn() } }))
vi.mock('./CodeStudioCopilotChat', () => ({ selectedRange: () => null }))
vi.mock('@/lib/code-studio-api', () => ({
  listGoIDEDirectory: vi.fn(async () => []),
  getAgentReview: vi.fn(async () => null),
  subscribeAgentReviewChanges: vi.fn(() => () => undefined),
  acceptAgentFile: vi.fn(), rejectAgentFile: vi.fn(), acceptAllAgentChanges: vi.fn(), rejectAllAgentChanges: vi.fn(),
  applyAgentReviewSelection: vi.fn(),
}))
vi.mock('@/lib/code-studio/studioChatContext', () => ({
  prepareStudioChat: vi.fn(async (_root: string, message: string) => ({ message, labels: [] })),
}))

import { createAgentChatStore, type AgentChatApi } from '@/stores/agentChat'
import type { MilkSettings, MilkStatus } from '@/lib/milk-api'
import type { GoIDESession } from '@/lib/code-studio-api'
import { useStudioTools } from './studioToolState'
import { CodeStudioAgentChat, type ChatAgent } from './CodeStudioAgentChat'

const session = { id: 's-milk', project: { realPath: '/proj', name: 'proj' } } as unknown as GoIDESession

let root: Root
let host: HTMLDivElement
let resolvePrompt: (value: unknown) => void
let rejectPrompt: (error: unknown) => void
let prompt: ReturnType<typeof vi.fn>
let store: ReturnType<typeof createAgentChatStore>

const agent: ChatAgent = {
  tool: 'milk', name: 'milk',
  // store is replaced per test below; the component reads it through the agent object.
  store: null as unknown as ChatAgent['store'],
  Logo: () => null,
  suggestions: ['suggestion'], intro: 'intro', setupHint: 'hint',
  setupTitle: () => 'not running', setupAction: () => 'open settings',
}

const api = (): AgentChatApi => ({
  status: async () => ({ state: 'ready' }) as MilkStatus,
  settings: async () => ({}) as MilkSettings,
  saveSettings: async (settings) => settings,
  restart: async () => undefined,
  setWorkspace: async () => undefined,
  prompt: prompt as AgentChatApi['prompt'],
  cancelPrompt: async () => undefined,
  resetSession: async () => undefined,
  respondPermission: async () => undefined,
  subscribe: () => () => undefined,
})

const flush = async () => {
  await act(async () => { for (let round = 0; round < 8; round += 1) await Promise.resolve() })
}

const textarea = () => host.querySelector('HTMLTextAreaElement, textarea') as HTMLTextAreaElement
const setValue = (value: string) => {
  const setter = Object.getOwnPropertyDescriptor(window.HTMLTextAreaElement.prototype, 'value')!.set!
  setter.call(textarea(), value)
  textarea().dispatchEvent(new window.Event('input', { bubbles: true }))
}
const pressEnter = async () => {
  await act(async () => { textarea().dispatchEvent(new window.KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })) })
  await flush()
}

beforeEach(() => {
  localStorage.clear()
  useStudioTools.setState({ views: {} })
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  // Deterministic focus restore: the component refocuses the composer on the next frame.
  vi.stubGlobal('requestAnimationFrame', (callback: (time: number) => void) => setTimeout(() => callback(0), 0))
  prompt = vi.fn(() => new Promise((resolve, reject) => { resolvePrompt = resolve; rejectPrompt = reject }))
  store = createAgentChatStore(api())
  host = window.document.body.appendChild(window.document.createElement('div'))
  root = createRoot(host)
})
afterEach(() => {
  act(() => root.unmount())
  host.remove()
  vi.unstubAllGlobals()
})

const show = async () => {
  await act(async () => root.render(<CodeStudioAgentChat agent={{ ...agent, store }} session={session} />))
  await flush()
  expect(textarea().disabled).toBe(false)
}

it('keeps the composer focused and usable while the agent answers', async () => {
  await show()
  textarea().focus()
  setValue('hello')
  await pressEnter()

  // The turn is running: the composer must NOT be disabled (a disabled textarea is
  // blurred by the browser, which is what dropped the focus on submit).
  expect(prompt).toHaveBeenCalledTimes(1)
  expect(textarea().disabled).toBe(false)
  expect(host.ownerDocument.activeElement).toBe(textarea())
  // The sent draft is cleared at once, not when the answer lands.
  expect(textarea().value).toBe('')
  // Enter while busy does not start a second turn.
  setValue('again')
  await pressEnter()
  expect(prompt).toHaveBeenCalledTimes(1)

  // Typing during the turn survives its end.
  resolvePrompt({})
  await flush()
  expect(textarea().value).toBe('again')
  expect(host.ownerDocument.activeElement).toBe(textarea())
})

it('returns the message to the composer when the turn fails, unless the user already typed', async () => {
  await show()
  setValue('hello')
  await pressEnter()
  rejectPrompt(new Error('boom'))
  await flush()
  expect(textarea().value).toBe('hello')

  setValue('second')
  await pressEnter()
  setValue('typed during the failing turn')
  rejectPrompt(new Error('boom'))
  await flush()
  expect(textarea().value).toBe('typed during the failing turn')
})

it('keeps focus in the composer when the turn is sent with the mouse', async () => {
  await show()
  setValue('hello')
  const send = host.querySelector('[aria-label="Send"]') as HTMLButtonElement
  await act(async () => send.click())
  await flush()
  await act(async () => { await new Promise((resolve) => setTimeout(resolve, 1)) })
  expect(prompt).toHaveBeenCalledTimes(1)
  expect(host.ownerDocument.activeElement).toBe(textarea())
})