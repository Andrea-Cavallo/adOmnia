import { describe, expect, it, vi } from 'vitest'

vi.mock('@wailsio/runtime', async (original) => ({ ...(await original<object>()), Browser: { OpenURL: vi.fn() } }))
vi.mock('./CodeStudioRustToolchain', () => ({ openRustToolchainDialog: vi.fn() }))
vi.mock('@/lib/code-studio-api', () => ({ installRust: vi.fn(), previewRustInstall: vi.fn() }))

const { errorActions } = await import('./codeStudioErrorGuidance')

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
