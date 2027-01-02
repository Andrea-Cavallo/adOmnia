import { describe, expect, it } from 'vitest'
import { placeExplainCard, type PlacementInput, type VisibleLine } from './explainPlacement'

/** Trenta righe da 20 px: quelle indicate arrivano fino a dove la scheda non ci sta. */
const lines = (...long: number[]): VisibleLine[] => Array.from({ length: 30 }, (_, index) => ({ top: index * 20, bottom: index * 20 + 20, right: long.includes(index) ? 700 : 300 }))
const ALL = Array.from({ length: 30 }, (_, index) => index)
const base: PlacementInput = {
  contentWidth: 1000, viewportHeight: 600, inset: 0, lines: lines(), functionTop: 100, functionBottom: 300,
  caretTop: 140, lineHeight: 20, cardWidth: 320, cardHeight: 200, forced: false,
}
/** Le misure successive, ognuna con quella di prima come punto di partenza. */
function sequence(...inputs: PlacementInput[]) {
  let previous: PlacementInput['previous'] = null
  return inputs.map((input) => {
    const placement = placeExplainCard({ ...input, previous })
    previous = { placement, functionTop: input.functionTop, caretTop: input.caretTop }
    return placement
  })
}

describe('placeExplainCard', () => {
  it('shows the card in free space', () => expect(placeExplainCard(base)).toEqual({ mode: 'card', top: 100 }))

  it('ignores long lines the card would not overlap', () => {
    expect(placeExplainCard({ ...base, lines: lines(0, 4, 15, 25) })).toEqual({ mode: 'card', top: 100 })
    expect(placeExplainCard({ ...base, functionBottom: 600, lines: lines(5, 16) })).toEqual({ mode: 'card', top: 120 })
  })

  it('takes the free place nearest to the start of the function', () =>
    expect(placeExplainCard({ ...base, functionBottom: 600, lines: lines(6, 8, 19) })).toEqual({ mode: 'card', top: 180 }))

  it('looks up to one card below the start of a short function', () => {
    expect(placeExplainCard({ ...base, functionBottom: 140, lines: lines(5, 6, 7) })).toEqual({ mode: 'card', top: 160 })
    expect(placeExplainCard({ ...base, functionBottom: 140, lines: lines(5, 14, 15) }).mode).toBe('icon')
  })

  it('falls back to the icon beside the start of the function', () => {
    expect(placeExplainCard({ ...base, lines: lines(...ALL) })).toEqual({ mode: 'icon', top: 100 })
    expect(placeExplainCard({ ...base, lines: lines(...ALL), functionTop: 500, functionBottom: 700 })).toEqual({ mode: 'icon', top: 500 })
  })

  it('stays visible when the function starts above the viewport or near its bottom', () => {
    expect(placeExplainCard({ ...base, functionTop: -300 }).top).toBe(8)
    expect(placeExplainCard({ ...base, functionTop: -300, inset: 46 }).top).toBe(54)
    expect(placeExplainCard({ ...base, functionTop: 550, functionBottom: 700 }).top).toBe(392)
  })

  it.each([false, true])('is hidden while no line of the function is visible (forced: %s)', (forced) => {
    expect(placeExplainCard({ ...base, forced, functionTop: -300, functionBottom: 0 }).mode).toBe('hidden')
    expect(placeExplainCard({ ...base, forced, functionTop: -300, functionBottom: 40, inset: 46 }).mode).toBe('hidden')
    expect(placeExplainCard({ ...base, forced, functionTop: 600, functionBottom: 800 }).mode).toBe('hidden')
  })

  it('taller than the editor, is limited to its height', () => {
    expect(placeExplainCard({ ...base, cardHeight: 900 })).toEqual({ mode: 'card', top: 8, maxHeight: 584 })
    expect(placeExplainCard({ ...base, cardHeight: 900, lines: lines(20) }).mode).toBe('icon')
    expect(placeExplainCard({ ...base, cardHeight: 900, lines: lines(20), forced: true, caretTop: -300 })).toEqual({ mode: 'card', top: 8, maxHeight: 584 })
  })

  it('keeps its place while it is still free', () => {
    const blocked = { ...base, functionBottom: 600, lines: lines(6) }
    const free = { ...blocked, lines: lines() }
    expect(sequence(blocked, { ...free, caretTop: 500 }).map(({ top }) => top)).toEqual([140, 140])
    expect(sequence(blocked, { ...free, lines: lines(8) }).map(({ top }) => top)).toEqual([140, 180])
  })

  it('moves with the code while the start of the function is visible', () =>
    expect(sequence(base, { ...base, functionTop: 60, functionBottom: 260 }).map(({ top }) => top)).toEqual([100, 60]))

  it('does not move when pinned headers come and go, unless they reach it', () => {
    const scrolled = { ...base, functionTop: -50, functionBottom: 500 }
    expect(sequence(scrolled, { ...scrolled, inset: 23 }, scrolled, { ...scrolled, inset: 46 }, { ...scrolled, inset: 23 }).map(({ top }) => top)).toEqual([8, 31, 31, 54, 54])
  })

  const forced = { ...base, lines: lines(...ALL), forced: true }
  it('forced over code, goes below the caret line, or above when there is no room', () => {
    expect(placeExplainCard(forced)).toEqual({ mode: 'card', top: 168 })
    expect(placeExplainCard({ ...forced, functionTop: 400, functionBottom: 560, caretTop: 500 })).toEqual({ mode: 'card', top: 292 })
    expect(placeExplainCard({ ...forced, lines: lines() })).toEqual({ mode: 'card', top: 100 })
  })

  it('forced, stays still until the caret reaches it, then keeps its side', () => {
    const at = (caretTop: number) => ({ ...forced, functionBottom: 600, caretTop })
    // Sotto il cursore: le frecce in giù la spingono, non la fanno saltare sopra.
    expect(sequence(at(140), at(160), at(220), at(140)).map(({ top }) => top)).toEqual([168, 188, 248, 248])
    // Sopra il cursore: in giù resta ferma, in su torna sopra la riga.
    expect(sequence(at(400), at(420), at(380), at(300)).map(({ top }) => top)).toEqual([192, 192, 172, 92])
    // Da un lato non c'è più posto: passa dall'altro.
    expect(sequence(at(340), at(380)).map(({ top }) => top)).toEqual([368, 172])
  })

  const short = { ...forced, viewportHeight: 300 }
  it('forced with no side big enough, shrinks into the larger room', () => {
    expect(placeExplainCard({ ...short, caretTop: 100 })).toEqual({ mode: 'card', top: 128, maxHeight: 164 })
    expect(placeExplainCard({ ...short, caretTop: 180 })).toEqual({ mode: 'card', top: 8, maxHeight: 164 })
  })

  it('forced with the caret out of view, follows the function', () => {
    expect(placeExplainCard({ ...forced, functionTop: -340, functionBottom: 200, caretTop: -300 })).toEqual({ mode: 'card', top: 8 })
    expect(placeExplainCard({ ...forced, functionTop: 560, functionBottom: 1000, caretTop: 900 })).toEqual({ mode: 'card', top: 392 })
  })
})
