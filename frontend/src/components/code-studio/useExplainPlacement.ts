import { useLayoutEffect, useRef, useState, type RefObject } from 'react'
import type { monaco } from '@/lib/monacoSetup'
import { placeExplainCard, type Placement, type VisibleLine } from '@/lib/code-studio/explainPlacement'
import type { ExplainTarget } from '@/lib/code-studio/explainTarget'

export const EXPLAIN_CARD_WIDTH = 300

type CodeEditor = monaco.editor.IStandaloneCodeEditor

/** Le righe in vista con il bordo destro del codice. Le larghezze sono già in cache in Monaco: una lettura per riga. */
function visibleLines(editor: CodeEditor, contentWidth: number): VisibleLine[] {
  const model = editor.getModel()
  if (!model) return []
  const scrollTop = editor.getScrollTop()
  const scrollLeft = editor.getScrollLeft()
  const lines: VisibleLine[] = []
  for (const { startLineNumber, endLineNumber } of editor.getVisibleRanges()) {
    // Una riga in più per lato: getVisibleRanges salta quelle visibili solo in parte.
    for (let line = Math.max(1, startLineNumber - 1); line <= Math.min(model.getLineCount(), endLineNumber + 1); line++) {
      const top = editor.getTopForLineNumber(line)
      // Una riga a capo automatico occupa già tutta la larghezza.
      const wrapped = editor.getTopForPosition(line, model.getLineMaxColumn(line)) > editor.getTopForPosition(line, 1)
      // Larghezza disegnata davvero: tab, caratteri larghi, inlay hint e diagnostiche in linea compresi.
      const right = wrapped ? contentWidth : editor.getWidthOfLine(line) - scrollLeft
      lines.push({ top: top - scrollTop, bottom: editor.getBottomForLineNumber(line) - scrollTop, right })
    }
  }
  return lines
}

/** Le intestazioni fissate in alto (sticky scroll). Monaco non ne espone l'altezza: senza il widget vale 0. */
function pinnedHeaders(editor: CodeEditor): HTMLElement | null {
  return editor.getDomNode()?.querySelector<HTMLElement>('.sticky-widget') ?? null
}

/** Altezza della scheda intera, anche mentre maxHeight la limita e il testo scorre: altrimenti il limite oscillerebbe. */
function naturalHeight(slot: HTMLElement): number {
  const text = slot.querySelector('.cs-card-text')
  return slot.offsetHeight + slot.scrollHeight - slot.clientHeight + (text ? text.scrollHeight - text.clientHeight : 0)
}

// Sotto questa altezza la scheda non mostra più nemmeno nome, dati e pulsanti.
const MIN_CARD_HEIGHT = 120

interface Measure { placement: Placement; functionTop: number; caretTop: number }

function measure(editor: CodeEditor, slot: HTMLElement, target: ExplainTarget, forced: boolean, previous: Measure | null): Measure | null {
  const position = editor.getPosition()
  const caret = position && editor.getScrolledVisiblePosition(position)
  if (!caret) return null
  const layout = editor.getLayoutInfo()
  const scrollTop = editor.getScrollTop()
  const contentWidth = layout.contentWidth - layout.verticalScrollbarWidth
  const functionTop = editor.getTopForLineNumber(target.startLine) - scrollTop
  const input = {
    contentWidth,
    viewportHeight: layout.height - layout.horizontalScrollbarHeight,
    inset: pinnedHeaders(editor)?.offsetHeight ?? 0,
    lines: visibleLines(editor, contentWidth),
    functionTop,
    functionBottom: editor.getBottomForLineNumber(target.endLine) - scrollTop,
    cardWidth: EXPLAIN_CARD_WIDTH,
    cardHeight: naturalHeight(slot),
    forced,
    previous,
  }
  // La riga attiva intera, anche quando va a capo su più righe visive.
  const lineTop = editor.getTopForLineNumber(position.lineNumber)
  const lineHeight = editor.getBottomForLineNumber(position.lineNumber) - lineTop
  const caretTop = lineTop - scrollTop
  const placement = placeExplainCard({ ...input, caretTop, lineHeight })
  // Una riga che riempie l'editor non lascia posto: almeno la riga visiva del cursore resta leggibile.
  const cramped = placement.maxHeight !== undefined && placement.maxHeight < MIN_CARD_HEIGHT && caret.height < lineHeight
  return { placement: cramped ? placeExplainCard({ ...input, caretTop: caret.top, lineHeight: caret.height }) : placement, functionTop, caretTop }
}

interface Placed extends Measure { target: ExplainTarget }

/** Posizione della scheda, aggiornata al massimo una volta per frame; null finché non è misurata. */
export function useExplainPlacement(editor: CodeEditor, slotRef: RefObject<HTMLElement | null>, target: ExplainTarget | null, forced: boolean): Placement | null {
  const [placed, setPlaced] = useState<Pick<Placed, 'target' | 'placement'> | null>(null)
  const last = useRef<Placed | null>(null)
  useLayoutEffect(() => {
    const slot = slotRef.current
    if (!target || !slot) return
    let frame = 0
    const update = () => {
      frame = 0
      const measured = measure(editor, slot, target, forced, last.current?.target === target ? last.current : null)
      if (!measured) return
      last.current = { ...measured, target }
      const { placement } = measured
      setPlaced((previous) => {
        const same = previous?.target === target && previous.placement.mode === placement.mode
          && previous.placement.top === placement.top && previous.placement.maxHeight === placement.maxHeight
        return same ? previous : { target, placement }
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
  return placed?.target === target ? placed.placement : null
}
