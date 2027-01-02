// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { VisibleInstall } from './codeStudioVisibleInstall'

const api = vi.hoisted(() => ({
  getBloodToolchains: vi.fn(), previewBloodToolchainInstall: vi.fn(), installBloodToolchain: vi.fn(), pinBloodToolchain: vi.fn(), previewBloodToolchainUse: vi.fn(),
  runVisibleInstall: vi.fn(), restart: vi.fn(), toolInstalled: vi.fn(),
  servers: {} as Record<string, Record<string, { state: string }>>,
}))
vi.mock('@/lib/code-studio-api', () => api)
vi.mock('./codeStudioVisibleInstall', () => ({ runVisibleInstall: api.runVisibleInstall }))
vi.mock('@/stores/ideLanguageServers', () => ({
  useIdeLanguageServersStore: { getState: () => ({ servers: api.servers, restart: api.restart, toolInstalled: api.toolInstalled }) },
  serverEntry: (state: { servers: typeof api.servers }, session: string, language: string) => state.servers[session]?.[language] ?? { state: 'stopped' },
}))

const { useCodeStudioTasksStore } = await import('@/stores/codeStudioTasks')
const { CodeStudioBloodToolchain, openBloodToolchainDialog } = await import('./CodeStudioBloodToolchain')

const shop = { module: 'apps/shop', manifest: '/work/apps/shop/package.blood', pinned: '0.0.29' }
const report = {
  installed: true, running: '0.0.30',
  toolchains: [
    { version: '0.0.29', active: false, default: false, pinned: true },
    { version: '0.0.30', active: true, default: true, pinned: false },
  ],
  projects: [shop],
}

let root: Root
const text = () => document.body.textContent ?? ''
const button = (label: string) => [...document.querySelectorAll('button')].find((item) => (item.getAttribute('aria-label') ?? item.textContent ?? '').trim() === label)
const click = (label: string) => act(async () => button(label)!.click())
const open = () => act(async () => openBloodToolchainDialog('s1'))
const type = (value: string) => act(async () => {
  const input = document.querySelector<HTMLInputElement>('input[aria-label="Blood version"]')!
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value)
  input.dispatchEvent(new Event('input', { bubbles: true }))
})
const lastInstall = () => api.runVisibleInstall.mock.lastCall![1] as VisibleInstall

describe('CodeStudioBloodToolchain', () => {
  beforeEach(() => {
    api.toolInstalled.mockImplementation(() => { api.servers = { s1: { blood: { state: 'starting' } } } })
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    vi.clearAllMocks()
    api.servers = {}
    useCodeStudioTasksStore.setState({ tasks: {} })
    api.getBloodToolchains.mockResolvedValue(report)
    root = createRoot(document.createElement('div'))
    act(() => root.render(<CodeStudioBloodToolchain />))
  })
  afterEach(() => { act(() => root.unmount()); vi.unstubAllGlobals() })

  it('lists the versions with the default, the one on PATH and the one of the project', async () => {
    await open()
    const rows = [...document.querySelectorAll('[data-testid="blood-version"]')].map((row) => row.textContent)
    expect(rows[0]).toContain('0.0.29')
    expect(rows[0]).toContain('this project')
    expect(rows[1]).toContain('on PATH')
    expect(rows[1]).toContain('default')
    expect(button('Use Blood 0.0.29 in this project')).toBeUndefined()
    expect(button('Use Blood 0.0.30 in this project')).toBeDefined()
  })

  it('installs the typed version with Enter, and explains one that is not valid', async () => {
    await open()
    const form = () => document.querySelector<HTMLInputElement>('input[aria-label="Blood version"]')!.form!
    await type('0.0.3x')
    expect(text()).toContain('Use three numbers, such as 0.0.30.')
    expect(button('Install version…')!.disabled).toBe(true)
    await type('0.0.31')
    expect(text()).not.toContain('Use three numbers')
    await act(async () => form().requestSubmit())
    await lastInstall().install()
    expect(api.installBloodToolchain).toHaveBeenCalledWith('s1', '0.0.31', true)
  })

  it('does not ask for a project folder before it has read the projects', async () => {
    api.getBloodToolchains.mockReturnValueOnce(new Promise(() => undefined))
    await open()
    expect(text()).not.toContain('Open a folder with package.blood')
  })

  it('says when it is loading, and shows an error with a retry', async () => {
    let fail: (reason: Error) => void = () => undefined
    api.getBloodToolchains.mockReturnValueOnce(new Promise((_, reject) => { fail = reject }))
    await open()
    expect(text()).toContain('Looking for Blood versions')
    await act(async () => fail(new Error('unexpected output of `blood toolchain list`')))
    expect(text()).toContain('unexpected output')
    expect(text()).not.toContain('No version installed')
    await click('Try again')
    expect(text()).toContain('0.0.30')
  })

  it('accepts a project pin equal to the version on PATH that Blood does not list', async () => {
    const only = { version: '0.0.30', active: true, default: false, pinned: true }
    api.getBloodToolchains.mockResolvedValue({ ...report, toolchains: [only], projects: [{ ...shop, pinned: '0.0.30' }] })
    await open()
    expect(document.querySelectorAll('[data-testid="blood-version"]')).toHaveLength(1)
    expect(text()).toContain('on PATH')
    expect(text()).not.toContain('not in the list')
  })

  it('keeps the versions, the project and the install field when Blood cannot list', async () => {
    api.getBloodToolchains.mockResolvedValue({ ...report, toolchains: [report.toolchains[1]], error: 'must be a directory' })
    await open()
    expect(text()).toContain('must be a directory')
    expect(text()).toContain('0.0.30')
    expect(text()).toContain(shop.manifest)
    expect(document.querySelector('input[aria-label="Blood version"]')).not.toBeNull()
    // The list is incomplete: nobody knows whether the pinned version is there.
    expect(text()).not.toContain('not in the list')
  })

  it('shows a running install, disables the actions and refreshes at the end', async () => {
    await open()
    await type('0.0.31')
    act(() => useCodeStudioTasksStore.getState().begin('s1', { id: 'install-blood-toolchain', label: 'Installing Blood 0.0.31' }))
    expect(text()).toContain('Installing Blood 0.0.31')
    expect(button('Install version…')!.disabled).toBe(true)
    expect(button('Use Blood 0.0.30 in this project')!.disabled).toBe(true)
    expect(document.querySelectorAll('[data-testid="blood-version"]')).toHaveLength(2)
    await act(async () => useCodeStudioTasksStore.getState().finish('s1', 'install-blood-toolchain', 'failed'))
    expect(api.getBloodToolchains).toHaveBeenCalledTimes(2)
    expect(button('Install version…')!.disabled).toBe(false)
  })

  it('restarts the server after an install only when the project uses that version', async () => {
    api.servers = { s1: { blood: { state: 'ready' } } }
    await open()
    await type('0.0.31')
    await click('Install version…')
    await act(async () => lastInstall().onDone?.())
    expect(api.restart).not.toHaveBeenCalled()
    api.servers = { s1: { blood: { state: 'ready' } } }
    await type('0.0.29')
    await click('Install version…')
    await act(async () => lastInstall().onDone?.())
    expect(api.restart).toHaveBeenCalledWith('s1', 'blood')
  })

  it('names the version the project asks for when it is not in the list', async () => {
    api.getBloodToolchains.mockResolvedValue({ ...report, projects: [{ ...shop, pinned: '0.0.28' }] })
    await open()
    await click('Install 0.0.28…')
    await lastInstall().preview()
    expect(api.previewBloodToolchainInstall).toHaveBeenCalledWith('s1', '0.0.28')
  })

  it('offers to install Blood when it is missing, then starts its server', async () => {
    api.getBloodToolchains.mockResolvedValue({ installed: false, toolchains: [], projects: [shop] })
    await open()
    expect(text()).toContain('Blood is not installed')
    await click('Install Blood…')
    const install = lastInstall()
    await install.preview()
    await install.install()
    expect(api.previewBloodToolchainInstall).toHaveBeenCalledWith('s1', '')
    expect(api.installBloodToolchain).toHaveBeenCalledWith('s1', '', true)
    await act(async () => install.onDone?.())
    expect(api.toolInstalled).toHaveBeenCalledWith('s1', ['blood'])
    expect(api.restart).not.toHaveBeenCalled()
  })

  it('installs only a complete version, after the visible confirmation', async () => {
    await open()
    await type('0.0.3; rm -rf x')
    expect(button('Install version…')!.disabled).toBe(true)
    await type(' 0.0.31 ')
    await click('Install version…')
    expect(api.installBloodToolchain).not.toHaveBeenCalled()
    await lastInstall().install()
    expect(api.installBloodToolchain).toHaveBeenCalledWith('s1', '0.0.31', true)
  })

  it('confirms the choice with the file Blood edits, then restarts the running server', async () => {
    api.servers = { s1: { blood: { state: 'ready' } } }
    await open()
    const plan = { title: 'Use it?', command: 'blood toolchain use 0.0.30', note: 'This edits it', task: 'use-blood-toolchain', label: 'Choosing' }
    api.previewBloodToolchainUse.mockResolvedValue({ plan, manifest: '/work/workspace.blood' })
    await click('Use Blood 0.0.30 in this project')
    const use = lastInstall()
    expect(await use.preview()).toBe(plan)
    expect(api.previewBloodToolchainUse).toHaveBeenCalledWith('s1', 'apps/shop', '0.0.30')
    expect(api.pinBloodToolchain).not.toHaveBeenCalled()
    await use.install()
    expect(api.pinBloodToolchain).toHaveBeenCalledWith('s1', 'apps/shop', '0.0.30', '/work/workspace.blood')
    await act(async () => use.onDone?.())
    expect(api.restart).toHaveBeenCalledWith('s1', 'blood')
  })

  it('lets the user pick the project when there are several', async () => {
    api.getBloodToolchains.mockResolvedValue({ ...report, projects: [shop, { module: '', manifest: '/work/workspace.blood', pinned: '' }] })
    await open()
    await act(async () => {
      const select = document.querySelector<HTMLSelectElement>('select[aria-label="Blood project"]')!
      select.value = '1'
      select.dispatchEvent(new Event('change', { bubbles: true }))
    })
    api.previewBloodToolchainUse.mockResolvedValue({ plan: {}, manifest: '/work/workspace.blood' })
    await click('Use Blood 0.0.29 in this project')
    await lastInstall().preview()
    expect(api.previewBloodToolchainUse).toHaveBeenCalledWith('s1', '', '0.0.29')
  })
})
