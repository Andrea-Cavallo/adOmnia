import { useCallback, useLayoutEffect, useRef, useState, type RefObject } from 'react'

/** Righe montate oltre il bordo visibile: le frecce e lo scorrimento trovano sempre la riga successiva. */
export const ROW_OVERSCAN = 12
const FALLBACK_VIEWPORT_PX = 800
const FALLBACK_ROW_PX = 28

interface VirtualRows {
  listRef: RefObject<HTMLDivElement | null>
  rowHeight: number
  start: number
  end: number
  /** Porta la riga nella porzione visibile, se non c'è già. */
  scrollToRow: (index: number) => void
}

/** Finestra di righe di altezza uguale dentro un contenitore che scorre anche altro (radice, librerie). */
export function useVirtualRows(scrollRef: RefObject<HTMLElement | null>, count: number): VirtualRows {
  const listRef = useRef<HTMLDivElement>(null)
  const [view, setView] = useState({ first: 0, visible: Math.ceil(FALLBACK_VIEWPORT_PX / FALLBACK_ROW_PX), rowHeight: FALLBACK_ROW_PX })
  const measure = useCallback(() => {
    const scroller = scrollRef.current
    const list = listRef.current
    if (!scroller || !list) return
    // L'altezza la decide il tema.
    const rowHeight = list.querySelector<HTMLElement>('.code-studio-tree-row')?.offsetHeight || FALLBACK_ROW_PX
    const hidden = scroller.getBoundingClientRect().top - list.getBoundingClientRect().top
    const first = Math.max(0, Math.floor(hidden / rowHeight))
    const visible = Math.ceil((scroller.clientHeight || FALLBACK_VIEWPORT_PX) / rowHeight) + 1
    setView((current) => current.first === first && current.visible === visible && current.rowHeight === rowHeight ? current : { first, visible, rowHeight })
  }, [scrollRef])

  useLayoutEffect(() => {
    const scroller = scrollRef.current
    if (!scroller) return
    measure()
    scroller.addEventListener('scroll', measure, { passive: true })
    const observer = typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    observer?.observe(scroller)
    return () => { scroller.removeEventListener('scroll', measure); observer?.disconnect() }
  }, [measure, scrollRef])
  // Un ramo chiuso o il primo elenco cambiano ciò che si vede senza un evento di scorrimento.
  useLayoutEffect(measure, [count, measure])

  const scrollToRow = useCallback((index: number) => {
    const scroller = scrollRef.current
    const list = listRef.current
    if (!scroller || !list || index < 0) return
    const top = list.getBoundingClientRect().top - scroller.getBoundingClientRect().top + index * view.rowHeight
    if (top < 0) scroller.scrollTop += top
    else if (top + view.rowHeight > scroller.clientHeight) scroller.scrollTop += top + view.rowHeight - scroller.clientHeight
    measure()
  }, [measure, scrollRef, view.rowHeight])

  const start = Math.max(0, Math.min(view.first, count) - ROW_OVERSCAN)
  return { listRef, rowHeight: view.rowHeight, start, end: Math.min(count, view.first + view.visible + ROW_OVERSCAN), scrollToRow }
}
