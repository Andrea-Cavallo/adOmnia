import { beforeEach, describe, expect, it, vi } from 'vitest'

const studio = vi.hoisted(() => ({
  state: { activeSessionId: null as string | null, error: null as string | null, openProject: vi.fn(), openDemoProject: vi.fn() },
}))
const lsp = vi.hoisted(() => ({ showToolWindow: vi.fn() }))
const app = vi.hoisted(() => ({ setActiveRail: vi.fn() }))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: { getState: () => studio.state } }))
vi.mock('@/stores/codeStudioLsp', () => ({ useCodeStudioLspStore: { getState: () => lsp } }))
vi.mock('@/stores/app', () => ({ useAppStore: { getState: () => app } }))

import { openDemoWithRoutes, openFolderWithRoutes } from './hubStart'

beforeEach(() => {
  vi.clearAllMocks()
  Object.assign(studio.state, { activeSessionId: null, error: null })
})

describe('Hub first run', () => {
  it('opens the demo in Code Studio and shows its routes', async () => {
    studio.state.openDemoProject.mockImplementation(async () => { studio.state.activeSessionId = 'demo'; return true })
    await openDemoWithRoutes()
    expect(app.setActiveRail).toHaveBeenCalledWith('codestudio')
    expect(lsp.showToolWindow).toHaveBeenCalledWith('routes')
  })

  it('shows the routes of a folder the user picked', async () => {
    studio.state.openProject.mockImplementation(async () => { studio.state.activeSessionId = 'picked' })
    await openFolderWithRoutes()
    expect(lsp.showToolWindow).toHaveBeenCalledWith('routes')
  })

  it('changes nothing when the folder picker is cancelled', async () => {
    studio.state.activeSessionId = 'already-open'
    studio.state.openProject.mockResolvedValue(undefined)
    await openFolderWithRoutes()
    expect(lsp.showToolWindow).not.toHaveBeenCalled()
  })

  it('does not open the routes when the demo could not be created', async () => {
    studio.state.openDemoProject.mockImplementation(async () => { studio.state.error = 'go not found'; return false })
    await openDemoWithRoutes()
    expect(lsp.showToolWindow).not.toHaveBeenCalled()
  })
})
