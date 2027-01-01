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

export type Placement = { mode: 'icon' | 'card'; top: number }

const SIDE_GAP = 24
const GAP = 8

/** Card accanto alla funzione se c'è spazio libero a destra del codice, altrimenti icona. */
export function placeExplainCard(input: PlacementInput): Placement {
  const { contentWidth, viewportHeight, longestLinePx, functionTop, caretTop, lineHeight, cardWidth, cardHeight, forced } = input
  const lowest = viewportHeight - cardHeight - GAP
  const fits = contentWidth - longestLinePx >= cardWidth + SIDE_GAP
  if (!fits && forced) {
    // Copre del codice: almeno la riga del cursore deve restare leggibile.
    const below = caretTop + lineHeight + GAP
    return { mode: 'card', top: below <= lowest ? below : Math.max(GAP, caretTop - cardHeight - GAP) }
  }
  return { mode: fits ? 'card' : 'icon', top: Math.max(GAP, Math.min(functionTop, lowest)) }
}
