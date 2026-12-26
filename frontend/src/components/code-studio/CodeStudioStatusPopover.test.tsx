// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { CodeStudioChromeDisclosure } from './CodeStudioChromeDisclosure'
import { CodeStudioStatusPopover } from './CodeStudioStatusPopover'

;(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true

it('filters tools, runs a unique match and restores focus on Escape', () => {
  const host = document.body.appendChild(document.createElement('div'))
  const root = createRoot(host)
  const run = vi.fn()
  try {
    act(() => root.render(
      <CodeStudioChromeDisclosure className="code-studio-status-details" label="Tools" icon="Tools">
        <CodeStudioStatusPopover>
          <section className="code-studio-status-section">
            <div data-status-item data-search="quality"><button type="button" onClick={run}>SonarQube</button></div>
            <div data-status-item><button type="button">Git</button></div>
          </section>
        </CodeStudioStatusPopover>
      </CodeStudioChromeDisclosure>
    ))
    const details = host.querySelector('details')!
    const input = host.querySelector('input')!
    act(() => { details.open = true; details.dispatchEvent(new Event('toggle')) })
    expect(document.activeElement).toBe(input)
    act(() => {
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, 'quality')
      input.dispatchEvent(new Event('input', { bubbles: true }))
    })
    expect(host.querySelectorAll('[data-status-item]:not([hidden])')).toHaveLength(1)
    act(() => { input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true })) })
    expect(run).toHaveBeenCalledOnce()
    act(() => { input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })) })
    expect(details.open).toBe(false)
    expect(document.activeElement).toBe(host.querySelector('summary'))
  } finally {
    act(() => root.unmount())
    host.remove()
  }
})
