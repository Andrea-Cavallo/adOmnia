// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { afterEach, expect, it, vi } from 'vitest'
import { ConfirmDialog } from './confirm-dialog'

afterEach(() => { document.body.replaceChildren(); vi.unstubAllGlobals() })

it.each([['default', 'Install'], ['danger', 'Cancel']] as const)('a %s confirmation opens with the focus on %s', async (variant, label) => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const root = createRoot(document.body.appendChild(document.createElement('div')))
  await act(async () => {
    root.render(<ConfirmDialog open title="Go on?" message="" confirmLabel="Install" variant={variant} onConfirm={vi.fn()} onCancel={vi.fn()} />)
    await new Promise((resolve) => setTimeout(resolve, 40))
  })
  expect(document.activeElement?.textContent).toBe(label)
  act(() => root.unmount())
})
