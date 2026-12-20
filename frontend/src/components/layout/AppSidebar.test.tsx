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
})
