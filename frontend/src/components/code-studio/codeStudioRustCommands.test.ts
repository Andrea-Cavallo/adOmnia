import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ confirm: vi.fn(), previewLintFix: vi.fn() }))
vi.mock('@/lib/confirmDialog', () => ({ confirm: mocks.confirm }))
vi.mock('./codeStudioLanguageLint', () => ({ previewLintFix: mocks.previewLintFix }))
vi.mock('./CodeStudioRustEnvironment', () => ({ openRustEnvironmentDialog: vi.fn() }))
vi.mock('./CodeStudioRustToolchain', () => ({ openRustToolchainDialog: vi.fn() }))
vi.mock('./CodeStudioRustTree', () => ({ openRustDependencyTree: vi.fn() }))

const { runRustCommand } = await import('./codeStudioRustCommands')
const { commandAvailability } = await import('./codeStudioCommands')

beforeEach(() => vi.clearAllMocks())

describe('rust.fixClippy', () => {
  it('shows the command and says that code of the project runs', async () => {
    expect(runRustCommand('rust.fixClippy', 's1')).toBe(true)
    const [session, language, mayRun] = mocks.previewLintFix.mock.calls[0]
    expect([session, language]).toEqual(['s1', 'rust'])
    expect(mocks.confirm).not.toHaveBeenCalled()

    mocks.confirm.mockResolvedValueOnce(false)
    expect(await mayRun()).toBe(false)
    const options = mocks.confirm.mock.calls[0][0]
    expect(options.details[0].value).toBe('cargo clippy --message-format=json --keep-going --workspace --all-targets')
    expect(options.message).toMatch(/build\.rs files and procedural macros run/)
    expect(options.message).toMatch(/breaks the build shows up in Problems/)
  })

  it('needs a project and its trust', () => {
    runRustCommand('rust.fixClippy', null)
    expect(mocks.previewLintFix).not.toHaveBeenCalled()
    const context = { hasSession: true, authorized: false } as never
    expect(commandAvailability('rust.fixClippy', context)).toMatch(/[Tt]rust/)
  })
})
