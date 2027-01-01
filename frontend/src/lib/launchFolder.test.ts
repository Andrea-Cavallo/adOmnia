import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ ConsumeLaunchFolder: vi.fn() }))
const app = vi.hoisted(() => ({ setActiveRail: vi.fn() }))
const studio = vi.hoisted(() => ({ initialized: true, initialize: vi.fn(), openProject: vi.fn() }))
const events = vi.hoisted(() => ({ On: vi.fn() }))
const panelWindows = vi.hoisted(() => ({ detachedPanelOfThisWindow: vi.fn((): string | null => null) }))

vi.mock('@/wailsjs/go/main/App', () => api)
vi.mock('@/stores/app', () => ({ useAppStore: { getState: () => app } }))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: { getState: () => studio } }))
vi.mock('@wailsio/runtime', () => ({ Events: events }))
vi.mock('@/lib/panel-windows-api', () => panelWindows)

import { consumeLaunchFolder, listenForLaunchFolder, openLaunchFolder, OPEN_FOLDER_EVENT } from './launchFolder'

describe('adomnia <folder> opens the project', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    studio.initialized = true
    panelWindows.detachedPanelOfThisWindow.mockReturnValue(null)
    api.ConsumeLaunchFolder.mockResolvedValue('')
  })

  it('switches to Code Studio and opens the folder as a project', async () => {
    await openLaunchFolder('C:\\work\\api')
    expect(studio.initialize).not.toHaveBeenCalled()
    expect(app.setActiveRail).toHaveBeenCalledWith('codestudio')
    expect(studio.openProject).toHaveBeenCalledWith('C:\\work\\api')
  })

  it('initializes the studio store before opening when it is not ready', async () => {
    studio.initialized = false
    studio.initialize.mockImplementation(async () => { studio.initialized = true })
    await openLaunchFolder('/home/me/api')
    expect(studio.initialize).toHaveBeenCalledOnce()
    expect(studio.openProject).toHaveBeenCalledWith('/home/me/api')
  })

  it('does nothing for an empty path or in a detached module window', async () => {
    await openLaunchFolder('')
    panelWindows.detachedPanelOfThisWindow.mockReturnValue('collections')
    await openLaunchFolder('C:\\work\\api')
    expect(studio.openProject).not.toHaveBeenCalled()
    expect(app.setActiveRail).not.toHaveBeenCalled()
  })

  it('pulls the launch folder from the backend once at startup', async () => {
    api.ConsumeLaunchFolder.mockResolvedValue('\\\\wsl.localhost\\Ubuntu\\home\\me\\api')
    await consumeLaunchFolder()
    expect(api.ConsumeLaunchFolder).toHaveBeenCalledOnce()
    expect(studio.openProject).toHaveBeenCalledWith('\\\\wsl.localhost\\Ubuntu\\home\\me\\api')
  })

  it('does not steal the launch folder from a detached module window', async () => {
    panelWindows.detachedPanelOfThisWindow.mockReturnValue('collections')
    await consumeLaunchFolder()
    expect(api.ConsumeLaunchFolder).not.toHaveBeenCalled()
    expect(studio.openProject).not.toHaveBeenCalled()
  })

  it('switches the running window when a later launch arrives', async () => {
    let handle: ((event: { data?: unknown }) => void) | undefined
    events.On.mockImplementation((_name: string, callback: (event: { data?: unknown }) => void) => {
      handle = callback
      return () => { handle = undefined }
    })

    const off = listenForLaunchFolder()
    expect(events.On).toHaveBeenCalledWith(OPEN_FOLDER_EVENT, expect.any(Function))

    handle?.({ data: { path: 'D:\\work\\shop' } })
    await vi.waitFor(() => expect(studio.openProject).toHaveBeenCalledWith('D:\\work\\shop'))

    // The runtime sometimes wraps the payload in an array; both shapes open.
    handle?.({ data: [{ path: 'D:\\work\\blog' }] })
    await vi.waitFor(() => expect(studio.openProject).toHaveBeenCalledWith('D:\\work\\blog'))

    // A malformed payload opens nothing and the disposer stops the listener.
    handle?.({ data: { nope: 1 } })
    handle?.({ data: undefined })
    expect(studio.openProject).toHaveBeenCalledTimes(2)
    off()
    expect(handle).toBeUndefined()
  })
})
