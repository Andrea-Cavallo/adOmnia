import { beforeEach, describe, expect, it, vi } from 'vitest'

const api = vi.hoisted(() => ({ ConsumeLaunchTarget: vi.fn() }))
const app = vi.hoisted(() => ({ setActiveRail: vi.fn() }))
const studio = vi.hoisted(() => ({ initialized: true, initialize: vi.fn(), openProject: vi.fn(), openDocument: vi.fn(), error: null as string | null }))
const events = vi.hoisted(() => ({ On: vi.fn() }))
const panelWindows = vi.hoisted(() => ({ detachedPanelOfThisWindow: vi.fn((): string | null => null) }))

vi.mock('../../bindings/github.com/Andrea-Cavallo/adOmnia/app', () => api)
vi.mock('@/stores/app', () => ({ useAppStore: { getState: () => app } }))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: { getState: () => studio } }))
vi.mock('@wailsio/runtime', () => ({ Events: events }))
vi.mock('@/lib/panel-windows-api', () => panelWindows)

import { consumeLaunchFolder, listenForLaunchFolder, openLaunchFolder, OPEN_FOLDER_EVENT } from './launchFolder'

describe('adomnia <folder> opens the project', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    studio.initialized = true
    studio.error = null
    panelWindows.detachedPanelOfThisWindow.mockReturnValue(null)
    api.ConsumeLaunchTarget.mockResolvedValue({ folder: '', file: '' })
  })

  it('switches to Code Studio and opens the folder as a project', async () => {
    await openLaunchFolder('C:\\work\\api')
    expect(studio.initialize).not.toHaveBeenCalled()
    expect(app.setActiveRail).toHaveBeenCalledWith('codestudio')
    expect(studio.openProject).toHaveBeenCalledWith('C:\\work\\api')
  })

  it('opens the file in its project, unless the project did not open', async () => {
    api.ConsumeLaunchTarget.mockResolvedValue({ folder: 'C:\\work\\api', file: 'cmd/main.go' })
    await consumeLaunchFolder()
    expect(studio.openProject).toHaveBeenCalledWith('C:\\work\\api')
    expect(studio.openDocument).toHaveBeenCalledWith('cmd/main.go')

    studio.openDocument.mockClear()
    studio.openProject.mockImplementationOnce(async () => { studio.error = 'not readable' })
    await consumeLaunchFolder()
    expect(studio.openDocument).not.toHaveBeenCalled()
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
    api.ConsumeLaunchTarget.mockResolvedValue({ folder: '\\\\wsl.localhost\\Ubuntu\\home\\me\\api', file: '' })
    await consumeLaunchFolder()
    expect(api.ConsumeLaunchTarget).toHaveBeenCalledOnce()
    expect(studio.openProject).toHaveBeenCalledWith('\\\\wsl.localhost\\Ubuntu\\home\\me\\api')
  })

  it('does not steal the launch folder from a detached module window', async () => {
    panelWindows.detachedPanelOfThisWindow.mockReturnValue('collections')
    await consumeLaunchFolder()
    expect(api.ConsumeLaunchTarget).not.toHaveBeenCalled()
    expect(studio.openProject).not.toHaveBeenCalled()
  })

  it('takes the folder of a later launch from the backend', async () => {
    const dispose = vi.fn()
    events.On.mockReturnValue(dispose)
    expect(listenForLaunchFolder()).toBe(dispose)
    const [name, listener] = events.On.mock.calls[0] as [string, () => void]
    expect(name).toBe(OPEN_FOLDER_EVENT)
    api.ConsumeLaunchTarget.mockResolvedValue({ folder: 'D:\\other', file: '' })
    listener()
    await vi.waitFor(() => expect(studio.openProject).toHaveBeenCalledWith('D:\\other'))
    expect(api.ConsumeLaunchTarget).toHaveBeenCalledOnce()
  })
})
