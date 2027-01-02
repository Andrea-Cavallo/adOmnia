/** Una riga visibile: tutte le misure sono in pixel dall'angolo in alto a sinistra dell'area del testo. */
export interface VisibleLine { top: number; bottom: number; right: number }

export interface PlacementInput {
  contentWidth: number
  viewportHeight: number
  /** Altezza delle intestazioni fissate in alto, che la scheda non copre mai. */
  inset: number
  lines: VisibleLine[]
  functionTop: number
  functionBottom: number
  caretTop: number
  lineHeight: number
  cardWidth: number
  cardHeight: number
  /** L'utente ha chiesto la card: si mostra anche se copre del codice. */
  forced: boolean
  /** La misura precedente per la stessa funzione: la scheda si sposta solo se deve. */
  previous?: { placement: Placement; functionTop: number; caretTop: number } | null
}

/** hidden: nessuna riga della funzione è in vista. maxHeight c'è solo quando la card intera non sta nello spazio. */
export type Placement = { mode: 'hidden' | 'icon' | 'card'; top: number; maxHeight?: number }

const SIDE_GAP = 24
const GAP = 8
const ICON_SIZE = 28

/** La scheda sta accanto alla sua funzione dove il codice lascia posto a destra, altrimenti è un'icona. */
export function placeExplainCard(input: PlacementInput): Placement {
  const { viewportHeight, inset, functionTop, functionBottom, cardHeight, forced } = input
  if (functionBottom <= inset || functionTop >= viewportHeight) return { mode: 'hidden', top: 0 }
  const highest = inset + GAP
  const lowest = viewportHeight - cardHeight - GAP
  const start = Math.max(highest, Math.min(functionTop, lowest))
  const tooTall = lowest < highest
  const height = tooTall ? Math.max(0, viewportHeight - GAP - highest) : cardHeight

  if (!tooTall) {
    const kept = keptTop(input, highest, lowest)
    if (kept !== null) return { mode: 'card', top: kept }
  }
  const end = Math.max(start, Math.min(Math.max(functionBottom, functionTop + cardHeight), lowest))
  const free = freeTop(input, start, end, height)
  if (free !== null) return tooTall ? { mode: 'card', top: free, maxHeight: height } : { mode: 'card', top: free }
  if (!forced) return { mode: 'icon', top: Math.max(highest, Math.min(functionTop, viewportHeight - ICON_SIZE - GAP)) }
  if (caretVisible(input)) return besideCaretLine(input)
  return tooTall ? { mode: 'card', top: start, maxHeight: height } : { mode: 'card', top: start }
}

const blocks = ({ contentWidth, cardWidth }: PlacementInput, line: VisibleLine) => contentWidth - line.right < cardWidth + SIDE_GAP
const overlaps = (line: { top: number; bottom: number }, top: number, height: number) => line.bottom > top && line.top < top + height
// Se la riga del cursore è fuori vista non si può coprire.
const caretVisible = ({ caretTop, lineHeight, inset, viewportHeight }: PlacementInput) => caretTop + lineHeight > inset && caretTop < viewportHeight

/** Il primo punto da start a end in cui nessuna riga arriva sotto la scheda. */
function freeTop(input: PlacementInput, start: number, end: number, height: number): number | null {
  let top = start
  for (const line of input.lines) {
    if (overlaps(line, top, height) && blocks(input, line)) top = line.bottom
  }
  return top <= end ? top : null
}

/** La posizione di prima, se va ancora bene: la scheda non salta mentre il cursore si muove nella funzione. */
function keptTop(input: PlacementInput, highest: number, lowest: number): number | null {
  const { previous, functionTop, functionBottom, inset, cardHeight, forced, lines, caretTop, lineHeight } = input
  if (previous?.placement.mode !== 'card' || previous.placement.maxHeight !== undefined) return null
  // Scorre col codice finché si vede l'inizio della funzione, poi resta ferma in alto.
  const top = functionTop >= inset ? previous.placement.top + functionTop - previous.functionTop : previous.placement.top
  const last = Math.max(functionBottom, functionTop + cardHeight, highest)
  if (top < inset || top > lowest) return null
  // Aperta a forza può stare anche fuori dalle righe della funzione, accanto a quella del cursore.
  if (!forced && (top > last || top < Math.min(functionTop, lowest))) return null
  if (!lines.some((line) => overlaps(line, top, cardHeight) && blocks(input, line))) return top
  const coversCaret = caretVisible(input) && overlaps({ top: caretTop, bottom: caretTop + lineHeight }, top, cardHeight)
  return forced && !coversCaret ? top : null
}

/** La card copre del codice: almeno la riga del cursore deve restare leggibile. */
function besideCaretLine({ viewportHeight, inset, caretTop, lineHeight, cardHeight, previous }: PlacementInput): Placement {
  const below = caretTop + lineHeight + GAP
  const above = caretTop - cardHeight - GAP
  const roomBelow = viewportHeight - GAP - below
  const roomAbove = caretTop - GAP - inset - GAP
  const fitsBelow = cardHeight <= roomBelow
  const fitsAbove = cardHeight <= roomAbove
  // Resta dal lato in cui era, finché ci sta.
  const wasAbove = previous?.placement.mode === 'card' && previous.placement.top < previous.caretTop
  if (fitsAbove && (wasAbove || !fitsBelow)) return { mode: 'card', top: above }
  if (fitsBelow) return { mode: 'card', top: below }
  return roomBelow >= roomAbove
    ? { mode: 'card', top: below, maxHeight: Math.max(0, roomBelow) }
    : { mode: 'card', top: inset + GAP, maxHeight: Math.max(0, roomAbove) }
}
