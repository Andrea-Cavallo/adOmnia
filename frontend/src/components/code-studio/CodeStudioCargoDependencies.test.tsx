// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { VisibleInstall } from './codeStudioVisibleInstall'

const api = vi.hoisted(() => ({
  getRustDependencies: vi.fn(), previewRustDependencyAdd: vi.fn(), addRustDependency: vi.fn(),
  previewRustDependencyRemove: vi.fn(), removeRustDependency: vi.fn(),
  previewRustDependencyUpdate: vi.fn(), updateRustDependencies: vi.fn(),
  previewRustDoc: vi.fn(), runRustDoc: vi.fn(), getRustDocPage: vi.fn(),
  runVisibleInstall: vi.fn(), openExternal: vi.fn(), saveAllDocuments: vi.fn(),
}))
vi.mock('@/lib/code-studio-api', async (original) => ({ ...await original<typeof import('@/lib/code-studio-api')>(), ...api }))
vi.mock('@/lib/openExternal', () => ({ openExternal: api.openExternal }))
vi.mock('./codeStudioVisibleInstall', () => ({ runVisibleInstall: api.runVisibleInstall }))

const { useCodeStudioStore } = await import('@/stores/codeStudio')
const { useCodeStudioTasksStore } = await import('@/stores/codeStudioTasks')
const { CodeStudioCargoDependencies, openCargoDialog } = await import('./CodeStudioCargoDependencies')

const crates = [
  { module: '', package: '', dependencies: [] },
  { module: 'app', package: 'app', dependencies: [{ crate: 'serde', version: '1', kind: 'normal' }, { crate: 'shared', source: 'path', kind: 'dev' }] },
  { module: 'crates/lib', package: 'lib', dependencies: [] },
]
const openDocument = (relativePath: string, dirty: boolean) => ({
  document: { id: relativePath, sessionId: 's1', name: relativePath.split('/').pop(), relativePath }, dirty,
}) as never

let root: Root
const text = () => document.body.textContent ?? ''
const button = (label: string) => [...document.querySelectorAll('button')].find((item) => (item.getAttribute('aria-label') ?? item.textContent ?? '').trim() === label)
const click = (label: string) => act(async () => button(label)!.click())
const open = (action: Parameters<typeof openCargoDialog>[1]) => act(async () => openCargoDialog('s1', action))
const control = <T extends HTMLElement>(label: string) => document.querySelector<T>(`[aria-label="${label}"]`)!
const type = (label: string, value: string) => act(async () => {
  const input = control<HTMLInputElement>(label)
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value)
  input.dispatchEvent(new Event('input', { bubbles: true }))
})
const choose = (label: string, value: string) => act(async () => {
  const select = control<HTMLSelectElement>(label)
  select.value = value
  select.dispatchEvent(new Event('change', { bubbles: true }))
})
const last = () => api.runVisibleInstall.mock.lastCall![1] as VisibleInstall

describe('CodeStudioCargoDependencies', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.clearAllMocks()
    useCodeStudioTasksStore.setState({ tasks: {} })
    useCodeStudioStore.setState({ documents: [], activeDocumentBySession: {}, consoleByRun: {}, saveAllDocuments: api.saveAllDocuments })
    api.getRustDependencies.mockResolvedValue(crates)
    root = createRoot(document.createElement('div'))
    act(() => root.render(<CodeStudioCargoDependencies />))
  })
  afterEach(() => { act(() => root.unmount()); vi.unstubAllGlobals() })

  it('adds a crate to the package of the open file, after the confirmation', async () => {
    useCodeStudioStore.setState({ documents: [openDocument('crates/lib/src/lib.rs', false)], activeDocumentBySession: { s1: 'crates/lib/src/lib.rs' } })
    await open('add')
    expect([...control<HTMLSelectElement>('Cargo package').options].map((item) => item.textContent)).toEqual(['app', 'lib'])
    expect(button('Add…')!.disabled).toBe(true)
    await type('Crate', ' serde ')
    await type('Version', '1.0')
    await type('Features', 'derive, rc')
    await choose('Kind', 'build')
    await act(async () => control<HTMLInputElement>('Optional').click())
    await click('Add…')
    const change = { package: 'lib', crate: 'serde', version: '1.0', features: ['derive', 'rc'], kind: 'build', optional: true }
    expect(last().initialFocus).toBe('confirm')
    await last().preview()
    expect(api.previewRustDependencyAdd).toHaveBeenCalledWith('s1', 'crates/lib', change)
    expect(api.addRustDependency).not.toHaveBeenCalled()
    await last().install()
    expect(api.addRustDependency).toHaveBeenCalledWith('s1', 'crates/lib', change, true)
    expect(text()).toContain('network')
  })

  it('refuses a crate name that is not one, and an optional development dependency', async () => {
    await open('add')
    for (const name of ['--config', 'a b', 'x;y', '']) {
      await type('Crate', name)
      expect(button('Add…')!.disabled, name).toBe(true)
    }
    await type('Crate', 'insta')
    await act(async () => control<HTMLInputElement>('Optional').click())
    await choose('Kind', 'dev')
    expect(control<HTMLInputElement>('Optional').disabled).toBe(true)
    await click('Add…')
    await last().preview()
    expect(api.previewRustDependencyAdd.mock.lastCall![2]).toMatchObject({ kind: 'dev', optional: false })
  })

  it('shows why a command was refused, and the text of Cargo when it fails', async () => {
    await open('add')
    await type('Crate', 'nope')
    await click('Add…')
    act(() => last().onRefused?.('enter a valid version requirement'))
    expect(document.querySelector('[role="alert"]')!.textContent).toContain('enter a valid version requirement')
    await click('Add…')
    expect(document.querySelector('[role="alert"]')).toBeNull()
    act(() => {
      useCodeStudioStore.setState({ consoleByRun: { r1: [{ sequence: 1, stream: 'stderr', text: '    Updating crates.io index\n\x1b[31merror\x1b[0m: the crate `nope` could not be found\n' }] } })
      last().onFailed?.('r1')
    })
    expect(document.querySelector('[role="alert"]')!.textContent).toContain('error: the crate `nope` could not be found')
  })

  it('sends to the Run console when a failed command has no error text of Cargo', async () => {
    await open('add')
    await type('Crate', 'nope')
    await click('Add…')
    const console = (own: string) => useCodeStudioStore.setState({ consoleByRun: { r1: [{ sequence: 1, stream: 'stderr', text: own }, { sequence: 2, stream: 'system', text: '\nProcess finished with exit code 101\n' }] } })
    act(() => { console('    Updating crates.io index\n'); last().onFailed?.('r1') })
    const alert = () => document.querySelector('[role="alert"]')!.textContent
    expect(alert()).toBe('Cargo did not complete. The output is in the Run console.')
    act(() => console('error: no such crate\n'))
    expect(alert()).toBe('error: no such crate')
  })

  it('starts in the crate field, and Enter checks for updates', async () => {
    await open('add')
    expect(document.activeElement).toBe(control('Crate'))
    await open('update')
    api.previewRustDependencyUpdate.mockReturnValue(Object.assign(Promise.resolve({ plan: {}, changes: [] }), { cancel: vi.fn() }))
    await act(async () => control<HTMLInputElement>('Crates').form!.requestSubmit())
    expect(api.previewRustDependencyUpdate).toHaveBeenCalledTimes(1)
    expect(text()).toContain('Everything is up to date.')
  })

  it('shows a problem only in the project, action and package it belongs to', async () => {
    await open('add')
    await type('Crate', 'nope')
    await click('Add…')
    const { onFailed, onRefused } = last()
    await act(async () => openCargoDialog('s2', 'add'))
    act(() => {
      useCodeStudioStore.setState({ consoleByRun: { r1: [{ sequence: 1, stream: 'stderr', text: 'error: not in the registry\n' }] } })
      onFailed?.('r1')
    })
    expect(text()).not.toContain('not in the registry')
    await open('remove')
    expect(text()).not.toContain('not in the registry')
    await open('add')
    expect(text()).toContain('not in the registry')
    await choose('Cargo package', 'crates/lib')
    expect(text()).not.toContain('not in the registry')
    act(() => onRefused?.('refused for app'))
    expect(text()).not.toContain('refused for app')
  })

  it('keeps a name typed while the previous crate is added', async () => {
    await open('add')
    await type('Crate', 'serde')
    await click('Add…')
    await type('Crate', 'tokio')
    act(() => last().onDone?.())
    expect(control<HTMLInputElement>('Crate').value).toBe('tokio')
    await click('Add…')
    act(() => last().onDone?.())
    expect(control<HTMLInputElement>('Crate').value).toBe('')
  })

  it('shows why Cargo cannot read a package instead of an empty list', async () => {
    api.getRustDependencies.mockResolvedValue([{ module: 'app', package: '', problem: 'error: unclosed array', dependencies: [] }, crates[2]])
    await open('remove')
    expect(text()).toContain('lib declares no dependencies')
    await choose('Cargo package', 'app')
    expect(document.querySelector('[role="alert"]')!.textContent).toContain('unclosed array')
    expect(text()).not.toContain('declares no dependencies')
    await click('Try again')
    expect(api.getRustDependencies).toHaveBeenCalledTimes(2)
  })

  it('asks to save Cargo.toml and Rust files first, and does nothing', async () => {
    useCodeStudioStore.setState({ documents: [openDocument('README.md', true), openDocument('app/Cargo.toml', true), openDocument('app/src/main.rs', true)] })
    await open('remove')
    expect(text()).toContain('Save these files first')
    expect(text()).toContain('Cargo.toml')
    expect(text()).not.toContain('README.md')
    expect(button('Remove serde')!.disabled).toBe(true)
    await click('Save All')
    expect(api.saveAllDocuments).toHaveBeenCalledWith('s1')
    act(() => useCodeStudioStore.setState({ documents: [] }))
    expect(button('Remove serde')!.disabled).toBe(false)
  })

  it('removes a dependency from its own table, and reloads the list at the end', async () => {
    await open('remove')
    expect(text()).toContain('path')
    await click('Remove shared')
    expect(last()).toMatchObject({ variant: 'danger' })
    expect(last().initialFocus).toBeUndefined()
    await last().install()
    expect(api.removeRustDependency).toHaveBeenCalledWith('s1', 'app', { package: 'app', crate: 'shared', version: '', features: [], kind: 'dev', optional: false }, true)
    act(() => useCodeStudioTasksStore.getState().begin('s1', { id: 'cargo-remove-dependency', label: 'Removing shared' }))
    expect(text()).toContain('Removing shared')
    expect(button('Remove serde')!.disabled).toBe(true)
    await act(async () => useCodeStudioTasksStore.getState().finish('s1', 'cargo-remove-dependency', 'completed'))
    expect(api.getRustDependencies).toHaveBeenCalledTimes(2)
    await choose('Cargo package', 'crates/lib')
    expect(text()).toContain('lib declares no dependencies')
  })

  it('shows what an update changes before it runs', async () => {
    const plan = { title: 'Update?', command: 'cargo update itoa', note: '', task: 'cargo-update-dependencies', label: 'Updating' }
    api.previewRustDependencyUpdate.mockReturnValue(Object.assign(Promise.resolve({ plan, changes: [{ crate: 'itoa', from: '1.0.1', to: '1.0.19', action: 'update' }] }), { cancel: vi.fn() }))
    await open('update')
    expect(api.previewRustDependencyUpdate).not.toHaveBeenCalled()
    await type('Crates', 'itoa')
    await click('Check for Updates')
    expect(api.previewRustDependencyUpdate).toHaveBeenCalledWith('s1', '', ['itoa'])
    expect(text()).toContain('1.0.1 → 1.0.19')
    await click('Update 1 Crate…')
    expect(await last().preview()).toBe(plan)
    await last().install()
    expect(api.updateRustDependencies).toHaveBeenCalledWith('s1', '', ['itoa'], true)
    await type('Crates', '')
    expect(text()).not.toContain('1.0.19')
  })

  it('says that everything is up to date, and shows an error of the check', async () => {
    api.previewRustDependencyUpdate.mockReturnValueOnce(Object.assign(Promise.resolve({ plan: {}, changes: [] }), { cancel: vi.fn() }))
    await open('update')
    await click('Check for Updates')
    expect(text()).toContain('Everything is up to date')
    api.previewRustDependencyUpdate.mockReturnValueOnce(Object.assign(Promise.reject(new Error('error: failed to download')), { cancel: vi.fn() }))
    await click('Check for Updates')
    expect(document.querySelector('[role="alert"]')!.textContent).toContain('failed to download')
    expect(text()).not.toContain('Everything is up to date')
  })

  it('stops a check when the dialog closes', async () => {
    const cancel = vi.fn()
    api.previewRustDependencyUpdate.mockReturnValue(Object.assign(new Promise(() => undefined), { cancel }))
    await open('update')
    await click('Check for Updates')
    expect(text()).toContain('Checking for updates')
    await click('Close')
    expect(cancel).toHaveBeenCalled()
  })

  it('warns that the documentation runs project code, then opens it in the browser', async () => {
    api.getRustDocPage.mockResolvedValue('http://127.0.0.1:4000/app/index.html')
    await open('doc')
    expect(text()).toContain('build.rs')
    expect(button('Open in Browser')).toBeUndefined()
    await choose('Cargo package', 'app')
    await act(async () => control<HTMLInputElement>('Include the dependencies').click())
    await click('Build…')
    await last().install()
    expect(api.runRustDoc).toHaveBeenCalledWith('s1', 'app', true, true)
    act(() => last().onDone?.())
    await click('Close')
    await open('doc')
    expect(button('Open in Browser')).toBeUndefined()
    await choose('Cargo package', 'app')
    await click('Open in Browser')
    expect(api.openExternal).toHaveBeenCalledWith('http://127.0.0.1:4000/app/index.html')
    expect(api.getRustDocPage).toHaveBeenCalledWith('s1', 'app')
    await choose('Cargo package', 'crates/lib')
    expect(button('Open in Browser')).toBeUndefined()
  })

  it('shows loading, a read error with a retry, and a project without packages', async () => {
    let fail: (reason: Error) => void = () => undefined
    api.getRustDependencies.mockReturnValueOnce(new Promise((_, reject) => { fail = reject }))
    await open('remove')
    expect(text()).toContain('Reading Cargo.toml')
    await act(async () => fail(new Error('could not read the manifest')))
    expect(text()).toContain('could not read the manifest')
    api.getRustDependencies.mockResolvedValueOnce([crates[0]])
    await click('Try again')
    expect(text()).toContain('No Cargo package')
  })
})
