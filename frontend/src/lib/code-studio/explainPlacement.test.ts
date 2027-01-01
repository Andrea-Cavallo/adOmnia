import { describe, expect, it } from 'vitest'
import { placeExplainCard } from './explainPlacement'

const base = { contentWidth: 1000, viewportHeight: 600, longestLinePx: 500, functionTop: 100, caretTop: 140, lineHeight: 20, cardWidth: 320, cardHeight: 200, forced: false }

describe('placeExplainCard', () => {
  it('shows the card in free space', () => expect(placeExplainCard(base)).toEqual({ mode: 'card', top: 100 }))
  it('falls back to the icon', () => expect(placeExplainCard({ ...base, longestLinePx: 700 }).mode).toBe('icon'))
  it('stays visible when the function starts above the viewport', () => expect(placeExplainCard({ ...base, functionTop: -300 }).top).toBe(8))
  it('stays visible at the bottom', () => expect(placeExplainCard({ ...base, functionTop: 550 }).top).toBe(392))
  it('forced over code, goes below the caret line', () => expect(placeExplainCard({ ...base, longestLinePx: 900, forced: true })).toEqual({ mode: 'card', top: 168 }))
  it('forced with no room below, goes above', () => expect(placeExplainCard({ ...base, longestLinePx: 900, forced: true, functionTop: 400, caretTop: 500 })).toEqual({ mode: 'card', top: 292 }))
})
