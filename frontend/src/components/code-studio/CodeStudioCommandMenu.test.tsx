// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { CodeStudioCommandId } from './codeStudioCommands'
import { CodeStudioCommandMenu, type CodeStudioCommandState } from './CodeStudioCommandMenu'
import type { MenuLanguageContext } from './codeStudioMenuModel'

let host: HTMLDivElement
let root: Root
const onCommand = vi.fn<(id: CodeStudioCommandId) => void>()
const onClose = vi.fn<(restoreFocus: boolean) => void>()

function render(context: MenuLanguageContext = { units: [] }, availability: CodeStudioCommandState['availability'] = () => true): void {
  act(() => {
    root.render(<CodeStudioCommandMenu anchor={{ x: 10, y: 40 }} state={{ availability, checked: () => false }} context={context} recentProjects={[]} openProjectPaths={[]} onCommand={onCommand} onOpenRecent={vi.fn()} onClose={onClose} />)
  })
}

const input = () => document.querySelector<HTMLInputElement>('.csm-search input')!
const press = (key: string, init: KeyboardEventInit = {}) => act(() => { input().dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, ...init })) })
const activeLabel = () => document.querySelector('.csm-row.is-active .csm-label, .csm-header-action.is-active')?.textContent
const selectedCategory = () => document.querySelector('.csm-nav-item.is-selected .csm-label')?.textContent
const type = (value: string) => act(() => {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!
  setter.call(input(), value)
  input().dispatchEvent(new Event('input', { bubbles: true }))
})

describe('Code Studio main menu', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    localStorage.clear()
    onCommand.mockReset()
    onClose.mockReset()
    host = document.body.appendChild(document.createElement('div'))
    root = createRoot(host)
  })
  afterEach(() => { act(() => root.unmount()); host.remove(); vi.unstubAllGlobals() })

  it('opens on File without an active language and runs the highlighted command with Enter', () => {
    render()
    expect(selectedCategory()).toBe('File')
    expect(document.activeElement).toBe(input())
    press('ArrowDown')
    expect(activeLabel()).toBe('New Project…')
    press('Enter')
    expect(onCommand).toHaveBeenCalledWith('file.newProject')
    expect(onClose).toHaveBeenCalledWith(false)
  })

  it('opens on the page of the active editor language', () => {
    render({ units: [{ language: 'java', manifest: '/p/pom.xml' }], activeLanguageId: 'java' })
    expect(selectedCategory()).toBe('Java')
    expect(document.querySelector('.csm-header h2')?.textContent).toBe('Java')
    expect(document.querySelector('.csm-header-action')?.textContent).toContain('Select JDK')
  })

  it('switches panels with Tab and changes category with the arrows', () => {
    render()
    press('Tab')
    press('ArrowDown')
    expect(selectedCategory()).toBe('Edit')
    press('ArrowRight')
    expect(activeLabel()).toBe('Undo')
  })

  it('never runs an unavailable command', () => {
    render({ units: [] }, (id) => id === 'file.openProject' ? 'Open a project first' : true)
    press('Enter')
    expect(onCommand).not.toHaveBeenCalled()
    expect(document.querySelector('.csm-row.is-active')?.getAttribute('aria-disabled')).toBe('true')
  })

  it('opens a subgroup in place and goes back with Escape', () => {
    render({ units: [], activeLanguageId: 'java' })
    const rows = [...document.querySelectorAll<HTMLElement>('.csm-row')]
    const osgi = rows.find((row) => row.textContent?.includes('OSGi Bundles'))!
    act(() => { osgi.click() })
    expect(document.querySelector('.csm-crumbs')?.textContent).toContain('OSGi Bundles')
    expect(document.body.textContent).toContain('Export OSGi Bundles…')
    press('Escape')
    expect(document.querySelector('.csm-crumbs')).toBeNull()
    expect(onClose).not.toHaveBeenCalled()
  })

  it('searches every command and language, then clears and closes with Escape', () => {
    render()
    type('osgi export')
    expect(activeLabel()).toBe('Export OSGi Bundles…')
    expect(document.querySelector('.csm-row.is-active .csm-where')?.textContent).toBe('Java')
    expect(document.querySelector('.csm-row.is-active mark')?.textContent).toBe('Export')
    press('Escape')
    expect(input().value).toBe('')
    press('Escape')
    expect(onClose).toHaveBeenCalledWith(true)
  })

  it('opens a language page from the search results', () => {
    render()
    type('kotlin')
    press('Enter')
    expect(document.querySelector('.csm-header h2')?.textContent).toBe('Kotlin')
  })

  it('pins a command and shows it in the strip across openings', () => {
    render()
    const pin = document.querySelector<HTMLButtonElement>('.csm-row .csm-pin')!
    act(() => { pin.click() })
    expect(JSON.parse(localStorage.getItem('adomnia.codestudio.pinnedCommands') ?? '[]')).toEqual(['file.openProject'])
    act(() => root.unmount())
    root = createRoot(host)
    render()
    expect(document.querySelector('.csm-strip')?.textContent).toContain('Open Project…')
  })

  it('shows the recent commands and skips the ones that no longer exist', () => {
    localStorage.setItem('adomnia.codestudio.recentCommands', JSON.stringify(['edit.find', 'removed.command', 'view.quickOpen']))
    render()
    const strip = document.querySelector('.csm-strip')?.textContent ?? ''
    expect(strip).toContain('Find')
    expect(strip).toContain('Go to File…')
    expect(strip).not.toContain('removed')
  })
})
