import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@wailsio/runtime', async (original) => ({ ...(await original<object>()), Browser: { OpenURL: vi.fn() } }))
vi.mock('./CodeStudioRustToolchain', () => ({ openRustToolchainDialog: vi.fn() }))
vi.mock('@/lib/code-studio-api', async (original) => ({ ...(await original<object>()), installRust: vi.fn(), previewRustInstall: vi.fn() }))
const runVisibleInstall = vi.fn()
vi.mock('./codeStudioVisibleInstall', () => ({ runVisibleInstall }))

const { errorActions, missingTool, offerMissingTool } = await import('./codeStudioErrorGuidance')
const { useCodeStudioStore } = await import('@/stores/codeStudio')

describe('errorActions', () => {
  it('guides a missing Rust toolchain to install, choose and the download page', () => {
    const message = 'no Rust toolchain was found: install Rust from https://rustup.rs (Windows: winget install Rustlang.Rustup) or select a cargo executable for this project'
    expect(errorActions(message, 's').map((action) => action.label)).toEqual(['Install Rust…', 'Choose cargo…', 'Open rustup.rs'])
  })
  it('offers only the links when there is no project or no rule', () => {
    expect(errorActions('Install the current LTS from https://nodejs.org.', null).map((action) => action.label)).toEqual(['Open nodejs.org'])
    expect(errorActions('something failed', 's')).toEqual([])
  })
})

describe('missing system tools', () => {
  const message = 'clang++ is not on PATH: install a C/C++ compiler to build and run this file'
  beforeEach(() => runVisibleInstall.mockClear())

  it('reads the tool from the messages of the backend', () => {
    expect(missingTool(message)).toBe('clang++')
    expect(missingTool('could not start: php is not on PATH: install PHP')).toBe('php')
    expect(missingTool('no Python interpreter was found: select one')).toBe('python')
    expect(missingTool('exit status 1')).toBeNull()
    expect(errorActions(message, 's').map((action) => action.label)).toEqual(['Install clang++…'])
  })

  it('offers the install once after a failed Play, then runs it again', () => {
    const retry = vi.fn().mockResolvedValue(undefined)
    useCodeStudioStore.setState({ activeSessionId: 's', error: message, failedRun: { message, retry } })
    offerMissingTool('s', message)
    offerMissingTool('s', message)
    expect(runVisibleInstall).toHaveBeenCalledTimes(1)
    runVisibleInstall.mock.calls[0][1].onDone()
    expect(retry).toHaveBeenCalledTimes(1)
    expect(useCodeStudioStore.getState().error).toBeNull()
  })

  it('opens nothing for an error that is not a failed Play', () => {
    useCodeStudioStore.setState({ activeSessionId: 't', error: message, failedRun: null })
    offerMissingTool('t', message)
    expect(runVisibleInstall).not.toHaveBeenCalled()
  })
})
