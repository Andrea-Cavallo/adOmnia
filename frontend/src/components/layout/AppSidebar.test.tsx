// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, describe, expect, it } from 'vitest'
import { useAppStore } from '@/stores/app'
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

  it('keeps Code Studio, API Core, Database and Messaging up front, the rest under Tools', () => {
    const root = mount()
    const labels = heads().map((button) => button.querySelector('span')?.textContent?.trim())
    expect(labels).toEqual(['Hub', 'Code Studio', 'API Core', 'Database', 'Messaging', 'Tools'])
    const tools = container.querySelectorAll('.hub-tree-section')[5]
    const items = [...tools.querySelectorAll('.hub-tree-item')].map((item) => item.textContent ?? '')
    expect(items.some((item) => item.includes('Agents'))).toBe(true)
    expect(items.some((item) => item.includes('Database Studio') || item.includes('gRPC'))).toBe(false)
    act(() => root.unmount())
  })
})
