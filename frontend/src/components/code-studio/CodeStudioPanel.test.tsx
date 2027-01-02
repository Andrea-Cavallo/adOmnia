// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

const applyLook = vi.hoisted(() => vi.fn())
const openSettingsSection = vi.hoisted(() => vi.fn())
vi.mock('@/components/themes/useQuickLook', () => ({ useQuickLook: () => ({ mode: 'dark', look: 'dark', applyMode: vi.fn(), applyLook }) }))
vi.mock('@/lib/moduleRouting', async (load) => ({ ...(await load<typeof import('@/lib/moduleRouting')>()), openSettingsSection }))

import { CodeStudioPanel } from './CodeStudioPanel'

let root: Root
beforeEach(async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  root = createRoot(document.body.appendChild(document.createElement('div')))
  await act(async () => root.render(<CodeStudioPanel />))
})
afterEach(() => { act(() => root.unmount()); document.body.replaceChildren(); vi.unstubAllGlobals(); vi.clearAllMocks() })

const command = (id: string) => act(() => { document.dispatchEvent(new CustomEvent('adomnia:code-studio-command', { detail: id })) })

it('applies the looks of the Theme menu, with no project open', () => {
  for (const id of ['view.themeDark', 'view.themeAnthracite', 'view.themeWhite']) command(id)
  expect(applyLook.mock.calls).toEqual([['dark'], ['anthracite'], ['light']])
  expect(openSettingsSection).not.toHaveBeenCalled()
})

it('opens the appearance settings from More Themes', () => {
  command('view.themeMore')
  expect(openSettingsSection).toHaveBeenCalledWith('appearance')
  expect(applyLook).not.toHaveBeenCalled()
})
