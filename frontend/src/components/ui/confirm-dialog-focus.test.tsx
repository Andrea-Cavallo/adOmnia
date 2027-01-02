// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { trustFolderQuestion } from '@/components/code-studio/codeStudioAuthorize'
import { confirm, type ConfirmOptions } from '@/lib/confirmDialog'
import { ConfirmDialogHost } from './ConfirmDialogHost'

const question: ConfirmOptions = { title: 'Go on?', message: '', confirmLabel: 'Install' }
let root: Root

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  root = createRoot(document.body.appendChild(document.createElement('div')))
  act(() => root.render(<ConfirmDialogHost />))
})
afterEach(() => { act(() => root.unmount()); document.body.replaceChildren(); vi.unstubAllGlobals() })

const ask = (options: ConfirmOptions) => act(async () => {
  void confirm(options)
  await new Promise((resolve) => setTimeout(resolve, 40))
})

describe('first focus of a confirmation', () => {
  it.each<[string, ConfirmOptions, string]>([
    ['one that asks for nothing', question, 'Cancel'],
    ['one that asks for the confirm button', { ...question, initialFocus: 'confirm' }, 'Install'],
    ['a destructive one, whatever it asks for', { ...question, variant: 'danger', initialFocus: 'confirm' }, 'Cancel'],
    ['the trust question', trustFolderQuestion('/work/cloned'), 'Browse Only'],
  ])('%s', async (_name, options, label) => {
    await ask(options)
    expect(document.activeElement?.textContent).toBe(label)
  })

  it('does not keep the choice of the previous confirmation', async () => {
    await ask({ ...question, initialFocus: 'confirm' })
    await act(async () => [...document.querySelectorAll('button')].find((item) => item.textContent === 'Cancel')!.click())
    await ask(question)
    expect(document.activeElement?.textContent).toBe('Cancel')
  })

  it('is not answered by an Enter that is still held', async () => {
    await ask({ ...question, initialFocus: 'confirm' })
    const press = (repeat: boolean) => {
      const event = new KeyboardEvent('keydown', { key: 'Enter', repeat, bubbles: true, cancelable: true })
      act(() => { document.activeElement!.dispatchEvent(event) })
      return event.defaultPrevented
    }
    expect(press(true)).toBe(true)
    expect(press(false)).toBe(false)
  })
})
