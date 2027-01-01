export interface PlacementInput {
  contentWidth: number
  viewportHeight: number
  longestLinePx: number
  functionTop: number
  caretTop: number
  lineHeight: number
  cardWidth: number
  cardHeight: number
  /** L'utente ha chiesto la card: si mostra anche se copre del codice. */
  forced: boolean
}

/** maxHeight c'è solo quando la card intera non sta nell'editor, o né sopra né sotto il cursore. */
export type Placement = { mode: 'icon' | 'card'; top: number; maxHeight?: number }

const SIDE_GAP = 24
const GAP = 8

/** Card accanto alla funzione se c'è spazio libero a destra del codice, altrimenti icona. */
export function placeExplainCard(input: PlacementInput): Placement {
  const { contentWidth, viewportHeight, longestLinePx, functionTop, caretTop, lineHeight, cardWidth, cardHeight, forced } = input
  const lowest = viewportHeight - cardHeight - GAP
  const fits = contentWidth - longestLinePx >= cardWidth + SIDE_GAP
  // Se la riga del cursore è fuori vista non si può coprire: vale la posizione normale.
  const caretVisible = caretTop + lineHeight > 0 && caretTop < viewportHeight
  if (!fits && forced && caretVisible) return besideCaretLine(input)
  const placement: Placement = { mode: fits || forced ? 'card' : 'icon', top: Math.max(GAP, Math.min(functionTop, lowest)) }
  return lowest < GAP ? { ...placement, maxHeight: Math.max(0, viewportHeight - 2 * GAP) } : placement
}

/** La card copre del codice: almeno la riga del cursore deve restare leggibile. */
function besideCaretLine({ viewportHeight, caretTop, lineHeight, cardHeight }: PlacementInput): Placement {
  const below = caretTop + lineHeight + GAP
  const above = caretTop - cardHeight - GAP
  const roomBelow = viewportHeight - GAP - below
  const roomAbove = caretTop - 2 * GAP
  if (cardHeight <= roomBelow) return { mode: 'card', top: below }
  if (above >= GAP) return { mode: 'card', top: above }
  return roomBelow >= roomAbove
    ? { mode: 'card', top: below, maxHeight: Math.max(0, roomBelow) }
    : { mode: 'card', top: GAP, maxHeight: Math.max(0, roomAbove) }
}
