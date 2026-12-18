import { describe, expect, it, vi } from 'vitest'

vi.mock('@wailsio/runtime', () => ({ Call: { ByName: vi.fn() } }))
const { droppedOutsideWindow } = await import('./dragOutExport')

const end = (clientX: number, clientY: number, dropEffect = 'none') => ({ clientX, clientY, dataTransfer: { dropEffect } })

describe('drag a collection out of the window', () => {
  it('exports when released past any edge of the window', () => {
    expect(droppedOutsideWindow(end(-40, 300), 1200, 800)).toBe(true)
    expect(droppedOutsideWindow(end(500, 900), 1200, 800)).toBe(true)
    expect(droppedOutsideWindow(end(1300, 200), 1200, 800)).toBe(true)
    expect(droppedOutsideWindow(end(0, 0), 1200, 800)).toBe(true)
  })

  it('does nothing for a drop inside the window or one something accepted', () => {
    expect(droppedOutsideWindow(end(400, 300), 1200, 800)).toBe(false)
    expect(droppedOutsideWindow(end(-40, 300, 'move'), 1200, 800)).toBe(false)
  })
})
