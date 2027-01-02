import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ calls: [] as string[], confirm: vi.fn() }))
vi.mock('@/lib/confirmDialog', () => ({ confirm: mocks.confirm }))
vi.mock('@/stores/codeStudioLsp', () => ({ useCodeStudioLspStore: { getState: () => ({ ensureStarted: async (id: string) => { mocks.calls.push(`lsp ${id}`) } }) } }))
vi.mock('@/stores/codeStudio', async () => {
  const { create } = await import('zustand')
  return { useCodeStudioStore: create(() => ({
    activeSessionId: 's',
    sessions: [{ id: 's', project: { rootPath: '/home/ada/shop' } }],
    setToolAuthorization: async (allowed: boolean) => { mocks.calls.push(`authorize ${allowed}`) },
    detectToolchain: async () => { mocks.calls.push('toolchain') },
  })) }
})

import { useCodeStudioStore } from '@/stores/codeStudio'
import { authorizeProjectTools, requestProjectTools } from './codeStudioAuthorize'

const activate = (activeSessionId: string) => useCodeStudioStore.setState({ activeSessionId })

beforeEach(() => {
  mocks.calls.length = 0
  mocks.confirm.mockReset()
  activate('s')
})

describe('authorizeProjectTools', () => {
  it.each([
    ['allow: finds the toolchain and starts the language server', 's', true, ['authorize true', 'toolchain', 'lsp s']],
    ['revoke: starts nothing', 's', false, ['authorize false']],
    ['remote folder: its tools are found elsewhere', 'ssh~host~1', true, ['authorize true']],
  ])('%s', async (_name, session, allowed, calls) => {
    activate(session)
    await authorizeProjectTools(allowed)
    expect(mocks.calls).toEqual(calls)
  })
})

describe('requestProjectTools', () => {
  it('says what it allows, for which folder and for how long, and grants nothing when refused', async () => {
    mocks.confirm.mockResolvedValue(false)
    await requestProjectTools('s')
    const { message } = mocks.confirm.mock.calls[0][0]
    for (const text of ['/home/ada/shop', 'build tools, tests, debuggers and terminals', 'whole folder', 'remembered']) expect(message).toContain(text)
    expect(mocks.calls).toEqual([])
  })

  it('grants only the project that was named', async () => {
    mocks.confirm.mockResolvedValue(true)
    await requestProjectTools('s')
    expect(mocks.calls[0]).toBe('authorize true')
    mocks.calls.length = 0
    mocks.confirm.mockImplementation(async () => { activate('other'); return true })
    await requestProjectTools('s')
    expect(mocks.calls).toEqual([])
  })
})
