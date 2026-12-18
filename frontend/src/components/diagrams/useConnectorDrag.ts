import { useEffect, useRef, type PointerEvent as ReactPointerEvent } from 'react'

/** One preview per frame. Only pointerup commits, so a cancelled drag never enters history. */
export function useConnectorDrag() {
  const cleanup = useRef<(() => void) | null>(null)
  useEffect(() => () => cleanup.current?.(), [])
  return (event: ReactPointerEvent, preview: (event: PointerEvent) => void, finish: (event: PointerEvent | null) => void) => {
    if (event.button !== 0 || !event.isPrimary || cleanup.current) return
    event.preventDefault()
    event.stopPropagation()
    const { pointerId, clientX, clientY } = event
    let frame = 0
    let latest: PointerEvent | undefined
    const move = (next: PointerEvent) => {
      if (next.pointerId !== pointerId) return
      latest = next
      if (!frame) frame = requestAnimationFrame(() => {
        frame = 0
        if (latest) preview(latest)
      })
    }
    const stop = () => {
      cancelAnimationFrame(frame)
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      window.removeEventListener('pointercancel', cancel)
      window.removeEventListener('blur', cancel)
      window.removeEventListener('keydown', escape, true)
      cleanup.current = null
    }
    const up = (next: PointerEvent) => {
      if (next.pointerId !== pointerId) return
      stop()
      finish(Math.hypot(next.clientX - clientX, next.clientY - clientY) < 3 ? null : next)
    }
    const cancel = () => { stop(); finish(null) }
    const escape = (key: KeyboardEvent) => {
      if (key.key === 'Escape') { key.stopPropagation(); cancel() }
    }
    cleanup.current = stop
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
    window.addEventListener('pointercancel', cancel)
    window.addEventListener('blur', cancel)
    window.addEventListener('keydown', escape, true)
  }
}
