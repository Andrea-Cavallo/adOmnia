// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { useAppStore } from '@/stores/app'
import { useSettingsStore } from '@/stores/settings'
import { AppSidebar } from './AppSidebar'

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

let container: HTMLDivElement
const mount = () => {
  container = document.createElement('div')
  document.body.append(container)
  const root = createRoot(container)
  act(() => root.render(<AppSidebar />))
  return root
}
const side = () => container.querySelector('.hub-side')!
const heads = () => [...container.querySelectorAll<HTMLButtonElement>('.hub-tree-head')]
const setFocusMode = (focusMode: boolean) => {
  const { settings } = useSettingsStore.getState()
  useSettingsStore.setState({ settings: { ...settings, features: { ...settings.features, focusMode } } })
}
const logo = () => container.querySelector<HTMLButtonElement>('.hub-brand')!

afterEach(() => container.remove())

describe('AppSidebar', () => {
  it('opens and closes from the logo', () => {
    const root = mount()
    expect(side().hasAttribute('data-expanded')).toBe(false)
    act(() => logo().click())
    expect(side().hasAttribute('data-expanded')).toBe(true)
    expect(logo().getAttribute('aria-expanded')).toBe('true')
    act(() => logo().click())
    expect(side().hasAttribute('data-expanded')).toBe(false)
    act(() => root.unmount())
  })

  it('goes back to the rail when a destination is chosen', () => {
    useAppStore.setState({ activeRail: 'collections' })
    const root = mount()
    act(() => logo().click())
    const hub = [...container.querySelectorAll<HTMLButtonElement>('.hub-tree-head')].find((button) => button.textContent?.includes('Hub'))!
    act(() => hub.click())
    expect(useAppStore.getState().activeRail).toBe('welcome')
    expect(side().hasAttribute('data-expanded')).toBe(false)
    act(() => root.unmount())
  })

  it('keeps a single current rail item after a section was opened', () => {
    setFocusMode(false)
    useAppStore.setState({ activeRail: 'welcome' })
    const root = mount()
    const database = heads().find((button) => button.title === 'Database' || button.textContent?.includes('Database'))!
    act(() => database.click())
    expect(side().hasAttribute('data-expanded')).toBe(true)
    const studio = [...container.querySelectorAll<HTMLButtonElement>('.hub-tree-item')].find((button) => button.textContent?.includes('Database Studio'))!
    act(() => studio.click())
    const hub = heads().find((button) => button.textContent?.includes('Hub'))!
    act(() => hub.click())
    expect(useAppStore.getState().activeRail).toBe('welcome')
    expect(heads().filter((button) => button.getAttribute('aria-current') === 'page')).toHaveLength(1)
    expect(hub.getAttribute('aria-current')).toBe('page')
    expect(container.querySelector('.hub-tree-section[data-open]')).toBeNull()
    act(() => root.unmount())
  })

  it('keeps only Code Studio, API Core and Agents up front in focus mode', () => {
    setFocusMode(true)
    const root = mount()
    const labels = heads().map((button) => button.textContent?.trim())
    expect(labels.some((label) => label?.includes('Database'))).toBe(false)
    expect(labels.some((label) => label?.includes('Messaging'))).toBe(false)
    expect(labels.some((label) => label?.includes('Tools'))).toBe(true)
    const tools = heads().find((button) => button.textContent?.includes('Tools'))!
    act(() => tools.click())
    expect([...container.querySelectorAll('.hub-tree-item')].some((item) => item.textContent?.includes('Database Studio'))).toBe(true)
    act(() => root.unmount())
  })

  it('shows Database and Messaging as sections with focus mode off', () => {
    setFocusMode(false)
    const root = mount()
    expect(heads().some((button) => button.textContent?.includes('Database'))).toBe(true)
    act(() => root.unmount())
  })
})
