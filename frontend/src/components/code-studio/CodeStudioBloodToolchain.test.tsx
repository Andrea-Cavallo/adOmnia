// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { VisibleInstall } from './codeStudioVisibleInstall'

const api = vi.hoisted(() => ({
  getBloodToolchains: vi.fn(), previewBloodToolchainInstall: vi.fn(), installBloodToolchain: vi.fn(), pinBloodToolchain: vi.fn(),
  runVisibleInstall: vi.fn(), restart: vi.fn(), toolInstalled: vi.fn(),
  servers: {} as Record<string, Record<string, { state: string }>>,
}))
vi.mock('@/lib/code-studio-api', () => api)
vi.mock('./codeStudioVisibleInstall', () => ({ runVisibleInstall: api.runVisibleInstall }))
vi.mock('@/stores/ideLanguageServers', () => ({
  useIdeLanguageServersStore: { getState: () => ({ servers: api.servers, restart: api.restart, toolInstalled: api.toolInstalled }) },
  serverEntry: (state: { servers: typeof api.servers }, session: string, language: string) => state.servers[session]?.[language] ?? { state: 'stopped' },
}))

const { CodeStudioBloodToolchain, openBloodToolchainDialog } = await import('./CodeStudioBloodToolchain')

const shop = { module: 'apps/shop', manifest: '/work/apps/shop/package.blood', pinned: '0.0.29' }
const report = {
  installed: true,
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

  it('explains an empty list instead of hiding it', async () => {
    api.getBloodToolchains.mockResolvedValue({ ...report, toolchains: [] })
    await open()
    expect(text()).toContain('No version installed')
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
    expect(api.getBloodToolchains).toHaveBeenCalledTimes(2)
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
    await click('Use Blood 0.0.30 in this project')
    const use = lastInstall()
    const plan = await use.preview()
    expect(plan.command).toBe('blood toolchain use 0.0.30')
    expect(plan.note).toContain(shop.manifest)
    expect(api.pinBloodToolchain).not.toHaveBeenCalled()
    await use.install()
    expect(api.pinBloodToolchain).toHaveBeenCalledWith('s1', 'apps/shop', '0.0.30', true)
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
    await click('Use Blood 0.0.29 in this project')
    await lastInstall().install()
    expect(api.pinBloodToolchain).toHaveBeenCalledWith('s1', '', '0.0.29', true)
  })
})
