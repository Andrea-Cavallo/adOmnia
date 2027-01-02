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
    const command = 'cargo clippy --message-format=json --keep-going --all-targets'
    expect(await mayRun([{ folder: 'app', command }])).toBe(false)
    const options = mocks.confirm.mock.calls[0][0]
    expect(options.details).toEqual([{ label: 'Command', value: command, mono: true }])
    expect(options.message).toMatch(/Cargo\.lock and the target folder can change before you accept/)
    expect(options.message).toMatch(/build\.rs files and procedural macros run/)
    expect(options.message).toMatch(/breaks the build shows up in Problems/)
  })

  it('names the folder of each command when there are several projects', async () => {
    runRustCommand('rust.fixClippy', 's1')
    await mocks.previewLintFix.mock.calls[0][2]([{ folder: '.', command: 'cargo a' }, { folder: 'tools', command: 'cargo b' }])
    expect(mocks.confirm.mock.calls[0][0].details).toEqual([{ label: '.', value: 'cargo a', mono: true }, { label: 'tools', value: 'cargo b', mono: true }])
  })

  it('needs a project and its trust', () => {
    runRustCommand('rust.fixClippy', null)
    expect(mocks.previewLintFix).not.toHaveBeenCalled()
    const context = { hasSession: true, authorized: false } as never
    expect(commandAvailability('rust.fixClippy', context)).toMatch(/[Tt]rust/)
  })
})
