// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useStudioToastStore } from '@/stores/toasts'
import { useErrorToast } from './useErrorToast'

function Probe({ error, clear }: { error: string | null; clear?: () => void }) {
  useErrorToast(error, clear)
  return null
}

describe('useErrorToast', () => {
  let container: HTMLDivElement
  let root: Root
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    useStudioToastStore.setState({ toasts: [] })
    container = document.createElement('div')
    document.body.appendChild(container)
    root = createRoot(container)
  })
  afterEach(() => {
    act(() => root.unmount())
    container.remove()
    useStudioToastStore.setState({ toasts: [] })
  })

  const messages = () => useStudioToastStore.getState().toasts.map((toast) => toast.message)

  it('shows the error as a toast and calls clear when the user closes it', () => {
    const clear = vi.fn()
    act(() => { root.render(<Probe error="boom" clear={clear} />) })
    expect(messages()).toEqual(['boom'])
    const id = useStudioToastStore.getState().toasts[0].id
    act(() => useStudioToastStore.getState().dismiss(id))
    expect(clear).toHaveBeenCalledOnce()
    expect(messages()).toEqual([])
  })

  it('removes the toast when the error clears and shows a new one when the message changes', () => {
    act(() => { root.render(<Probe error="boom" />) })
    expect(messages()).toEqual(['boom'])
    act(() => { root.render(<Probe error={null} />) })
    expect(messages()).toEqual([])
    act(() => { root.render(<Probe error="bam" />) })
    expect(messages()).toEqual(['bam'])
  })

  it('shares one toast between two panels reporting the same message', () => {
    const clearA = vi.fn()
    const clearB = vi.fn()
    act(() => {
      root.render(<><Probe error="same" clear={clearA} /><Probe error="same" clear={clearB} /></>)
    })
    expect(messages()).toEqual(['same'])
    const id = useStudioToastStore.getState().toasts[0].id
    act(() => useStudioToastStore.getState().dismiss(id))
    expect(clearA).toHaveBeenCalledOnce()
    expect(clearB).toHaveBeenCalledOnce()
  })

  it('keeps the toast while at least one panel still reports the error', () => {
    const clearA = vi.fn()
    act(() => {
      root.render(<><Probe error="same" clear={clearA} /><Probe error="same" /></>)
    })
    const id = useStudioToastStore.getState().toasts[0].id
    // Il primo pannello risolve il suo errore: il toast resta perché il secondo lo segnala ancora.
    act(() => { root.render(<><Probe error={null} clear={clearA} /><Probe error="same" /></>) })
    expect(messages()).toEqual(['same'])
    expect(useStudioToastStore.getState().toasts[0].id).toBe(id)
  })

  it('dismisses the toast on unmount without calling clear', () => {
    const clear = vi.fn()
    act(() => { root.render(<Probe error="boom" clear={clear} />) })
    act(() => { root.render(<></>) })
    expect(messages()).toEqual([])
    expect(clear).not.toHaveBeenCalled()
  })
})
