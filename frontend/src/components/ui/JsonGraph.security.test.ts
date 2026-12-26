// @vitest-environment happy-dom
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { describe, expect, it, vi } from 'vitest'
import { JsonGraph, JsonGraphDiagram, JsonGraphModal } from './JsonGraph'

vi.mock('@/lib/uiI18n', () => ({ useUiTranslation: () => (key: string) => key }))

describe('JSON graph security regressions', () => {
  it('shows a size error instead of parsing an oversized response in every graph view', () => {
    const json = 'x'.repeat(8 * 1024 * 1024 + 1)
    const views = [
      createElement(JsonGraph, { json }),
      createElement(JsonGraphDiagram, { json }),
      createElement(JsonGraphModal, { title: 'Huge response', json, onClose: () => {} }),
    ]
    for (const view of views) {
      expect(renderToStaticMarkup(view)).toContain('JSON too large to render as a graph (max 8 MiB)')
    }
  })
})
