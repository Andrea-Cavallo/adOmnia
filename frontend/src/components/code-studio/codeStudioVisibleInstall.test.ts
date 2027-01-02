import { beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({
  listener: null as ((event: unknown) => void) | null,
  stop: vi.fn(), begin: vi.fn(), end: vi.fn(), toast: vi.fn(), confirm: vi.fn(),
}))
vi.mock('@/lib/code-studio-api', () => ({ subscribeGoIDEEvents: (listener: (event: unknown) => void) => { mocks.listener = listener; return mocks.stop } }))
vi.mock('@/lib/confirmDialog', () => ({ confirm: mocks.confirm }))
vi.mock('@/stores/codeStudioToolInstall', () => ({ beginToolInstall: mocks.begin, endToolInstall: mocks.end }))
vi.mock('@/stores/codeStudioToast', () => ({ studioToast: mocks.toast }))

const { runVisibleInstall } = await import('./codeStudioVisibleInstall')

const finished = (id: string, exitCode: number) => mocks.listener?.({ type: 'run.finished', payload: { id, exitCode, status: exitCode ? 'failed' : 'exited' } })
const plan = { title: 'Install?', command: 'tool', note: '', task: 'task', label: 'Installing' }

describe('runVisibleInstall', () => {
  beforeEach(() => { vi.clearAllMocks(); mocks.listener = null; mocks.confirm.mockResolvedValue(true) })

  it('closes the task of a command that ends before its start is reported', async () => {
    const onDone = vi.fn()
    await runVisibleInstall('s1', {
      preview: async () => plan, confirmLabel: 'Install', done: 'Ready', onDone,
      install: async () => { finished('other', 0); finished('r1', 0); return { id: 'r1' } },
    })
    expect(mocks.end).toHaveBeenCalledWith('s1', 'task', true)
    expect(onDone).toHaveBeenCalledTimes(1)
    expect(mocks.stop).toHaveBeenCalledTimes(1)
  })

  it('starts on Cancel unless the caller says otherwise', async () => {
    const target = { preview: async () => plan, install: async () => ({ id: 'r1' }), confirmLabel: 'Go', done: 'Ready' }
    await runVisibleInstall('s1', target)
    expect(mocks.confirm.mock.lastCall![0]).toMatchObject({ initialFocus: undefined, variant: undefined })
    await runVisibleInstall('s1', { ...target, initialFocus: 'confirm', variant: 'danger' })
    expect(mocks.confirm.mock.lastCall![0]).toMatchObject({ initialFocus: 'confirm', variant: 'danger' })
  })

  it('waits for the end of a slower command, and reports a failure', async () => {
    const onDone = vi.fn()
    await runVisibleInstall('s1', { preview: async () => plan, install: async () => ({ id: 'r1' }), confirmLabel: 'Install', done: 'Ready', onDone })
    expect(mocks.end).not.toHaveBeenCalled()
    finished('other', 0)
    expect(mocks.end).not.toHaveBeenCalled()
    finished('r1', 1)
    expect(mocks.end).toHaveBeenCalledWith('s1', 'task', false)
    expect(onDone).not.toHaveBeenCalled()
  })

  it('leaves no listener behind when the start is refused', async () => {
    await runVisibleInstall('s1', { preview: async () => plan, install: () => Promise.reject(new Error('another install is running')), confirmLabel: 'Install', done: 'Ready' })
    expect(mocks.stop).toHaveBeenCalledTimes(1)
    expect(mocks.begin).not.toHaveBeenCalled()
    expect(mocks.toast).toHaveBeenCalledWith('another install is running', 'info')
  })

  it('hands a refusal and a failed run to a dialog that shows them itself', async () => {
    const onRefused = vi.fn()
    const onFailed = vi.fn()
    const target = { preview: async () => plan, confirmLabel: 'Install', done: 'Ready', onRefused, onFailed }
    await runVisibleInstall('s1', { ...target, install: () => Promise.reject(new Error('not valid')) })
    expect(onRefused).toHaveBeenCalledWith('not valid')
    expect(mocks.toast).not.toHaveBeenCalled()
    await runVisibleInstall('s1', { ...target, install: async () => ({ id: 'r1' }) })
    finished('r1', 101)
    expect(onFailed).toHaveBeenCalledWith('r1')
  })
})
