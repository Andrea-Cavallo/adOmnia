import { describe, expect, it } from 'vitest'
import { placeExplainCard } from './explainPlacement'

const base = { contentWidth: 1000, viewportHeight: 600, longestLinePx: 500, functionTop: 100, caretTop: 140, lineHeight: 20, cardWidth: 320, cardHeight: 200, forced: false }

describe('placeExplainCard', () => {
  it('shows the card in free space', () => expect(placeExplainCard(base)).toEqual({ mode: 'card', top: 100 }))
  it('falls back to the icon', () => expect(placeExplainCard({ ...base, longestLinePx: 700 }).mode).toBe('icon'))
  it('stays visible when the function starts above the viewport', () => expect(placeExplainCard({ ...base, functionTop: -300 }).top).toBe(8))
  it('stays visible at the bottom', () => expect(placeExplainCard({ ...base, functionTop: 550 }).top).toBe(392))
  it('taller than the editor, is limited to its height', () => {
    expect(placeExplainCard({ ...base, cardHeight: 900 })).toEqual({ mode: 'card', top: 8, maxHeight: 584 })
    expect(placeExplainCard({ ...base, cardHeight: 900, longestLinePx: 900, forced: true, caretTop: -300 })).toEqual({ mode: 'card', top: 8, maxHeight: 584 })
  })
  it('forced over code, goes below the caret line', () => expect(placeExplainCard({ ...base, longestLinePx: 900, forced: true })).toEqual({ mode: 'card', top: 168 }))
  it('forced with no room below, goes above', () => expect(placeExplainCard({ ...base, longestLinePx: 900, forced: true, functionTop: 400, caretTop: 500 })).toEqual({ mode: 'card', top: 292 }))
  const covering = { ...base, viewportHeight: 300, longestLinePx: 900, forced: true }
  it('forced with no side big enough, shrinks into the room below', () => expect(placeExplainCard({ ...covering, caretTop: 100 })).toEqual({ mode: 'card', top: 128, maxHeight: 164 }))
  it('forced with no side big enough, shrinks into the room above', () => expect(placeExplainCard({ ...covering, caretTop: 180 })).toEqual({ mode: 'card', top: 8, maxHeight: 164 }))
  it('forced with the caret scrolled above, follows the function', () => expect(placeExplainCard({ ...base, longestLinePx: 900, forced: true, functionTop: -340, caretTop: -300 })).toEqual({ mode: 'card', top: 8 }))
  it('forced with the caret scrolled below, follows the function', () => expect(placeExplainCard({ ...base, longestLinePx: 900, forced: true, functionTop: 860, caretTop: 900 })).toEqual({ mode: 'card', top: 392 }))
})
