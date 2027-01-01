import { useLayoutEffect, useState, type RefObject } from 'react'
import type { monaco } from '@/lib/monacoSetup'
import { placeExplainCard, type Placement } from '@/lib/code-studio/explainPlacement'
import type { ExplainTarget } from '@/lib/code-studio/explainTarget'

export const EXPLAIN_CARD_WIDTH = 300

type CodeEditor = monaco.editor.IStandaloneCodeEditor

/** Bordo destro del codice visibile, in pixel dall'inizio dell'area del testo. */
function longestVisibleLine(editor: CodeEditor, contentWidth: number): number {
  const model = editor.getModel()
  if (!model) return contentWidth
  let longest = 0
  for (const { startLineNumber, endLineNumber } of editor.getVisibleRanges()) {
    // Una riga in più per lato: getVisibleRanges salta quelle visibili solo in parte.
    for (let line = Math.max(1, startLineNumber - 1); line <= Math.min(model.getLineCount(), endLineNumber + 1); line++) {
      // Una riga a capo automatico occupa già tutta la larghezza.
      if (editor.getTopForPosition(line, model.getLineMaxColumn(line)) > editor.getTopForPosition(line, 1)) return contentWidth
      // Larghezza disegnata davvero: tab, caratteri larghi, inlay hint e diagnostiche in linea compresi.
      longest = Math.max(longest, editor.getWidthOfLine(line))
    }
  }
  return Math.max(0, longest - editor.getScrollLeft())
}

/** Le intestazioni fissate in alto (sticky scroll). Monaco non ne espone l'altezza: senza il widget vale 0. */
function pinnedHeaders(editor: CodeEditor): HTMLElement | null {
  return editor.getDomNode()?.querySelector<HTMLElement>('.sticky-widget') ?? null
}

// Sotto questa altezza la scheda non mostra più nemmeno nome e dati.
const MIN_CARD_HEIGHT = 80

function measure(editor: CodeEditor, slot: HTMLElement, target: ExplainTarget, forced: boolean): Placement | null {
  const position = editor.getPosition()
  const caret = position && editor.getScrolledVisiblePosition(position)
  if (!caret) return null
  const layout = editor.getLayoutInfo()
  // L'area utile comincia sotto le intestazioni: tutte le altezze sono relative a quel punto.
  const inset = pinnedHeaders(editor)?.offsetHeight ?? 0
  const scrolled = editor.getScrollTop() + inset
  const contentWidth = layout.contentWidth - layout.verticalScrollbarWidth
  const place = (caretTop: number, lineHeight: number) => placeExplainCard({
    contentWidth,
    viewportHeight: layout.height - layout.horizontalScrollbarHeight - inset,
    longestLinePx: longestVisibleLine(editor, contentWidth),
    functionTop: editor.getTopForLineNumber(target.startLine) - scrolled,
    caretTop,
    lineHeight,
    cardWidth: EXPLAIN_CARD_WIDTH,
    // Altezza del contenuto intero, anche mentre maxHeight lo limita: altrimenti il limite oscillerebbe.
    cardHeight: slot.scrollHeight + slot.offsetHeight - slot.clientHeight,
    forced,
  })
  // La riga attiva intera, anche quando va a capo su più righe visive.
  const lineTop = editor.getTopForLineNumber(position.lineNumber)
  let placement = place(lineTop - scrolled, editor.getBottomForLineNumber(position.lineNumber) - lineTop)
  // Una riga che riempie l'editor non lascia posto: almeno la riga visiva del cursore resta leggibile.
  if (placement.maxHeight !== undefined && placement.maxHeight < MIN_CARD_HEIGHT) placement = place(caret.top - inset, caret.height)
  return { ...placement, top: placement.top + inset }
}

interface Placed { target: ExplainTarget; forced: boolean; placement: Placement }

/** Posizione della scheda, aggiornata al massimo una volta per frame; null finché non è misurata. */
export function useExplainPlacement(editor: CodeEditor, slotRef: RefObject<HTMLElement | null>, target: ExplainTarget | null, forced: boolean): Placement | null {
  const [placed, setPlaced] = useState<Placed | null>(null)
  useLayoutEffect(() => {
    const slot = slotRef.current
    if (!target || !slot) return
    let frame = 0
    const update = () => {
      frame = 0
      const placement = measure(editor, slot, target, forced)
      if (!placement) return
      setPlaced((previous) => {
        const same = previous?.target === target && previous.forced === forced && previous.placement.mode === placement.mode
          && previous.placement.top === placement.top && previous.placement.maxHeight === placement.maxHeight
        return same ? previous : { target, forced, placement }
      })
    }
    const schedule = () => { frame ||= requestAnimationFrame(update) }
    schedule()
    const size = new ResizeObserver(schedule)
    size.observe(slot)
    // Le intestazioni si aggiornano dopo lo scroll, non insieme.
    const headers = pinnedHeaders(editor)
    if (headers) size.observe(headers)
    const subscriptions = [
      editor.onDidScrollChange(schedule), editor.onDidLayoutChange(schedule), editor.onDidChangeCursorPosition(schedule),
      editor.onDidChangeModelContent(schedule),
      // Folding, code lens, inlay hint e diagnostiche arrivano dopo il testo e cambiano righe e larghezze.
      editor.onDidContentSizeChange(schedule), editor.onDidChangeModelDecorations(schedule),
    ]
    return () => {
      cancelAnimationFrame(frame)
      size.disconnect()
      subscriptions.forEach((subscription) => subscription.dispose())
    }
  }, [editor, slotRef, target, forced])
  return placed?.target === target && placed?.forced === forced ? placed.placement : null
}
