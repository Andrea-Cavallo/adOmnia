// @vitest-environment happy-dom
/**
 * An imported diagram file is untrusted: the image URLs it carries must never make the app fetch
 * an attacker-chosen address, and a legend color must never break out of the exported label HTML.
 */
import { describe, expect, it, vi } from 'vitest'
import { fromDrawio, toDrawio } from './drawio'
import { inlineImages } from './export'
import { createNode } from './graphOps'
import { DIAGRAM_ICON_BASE, emptyDiagram, isAllowedImageSource } from './model'
import { parseDiagram, serializeDiagram } from './serialization'

vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/app', () => ({ SaveBinaryFileBase64: vi.fn() }))

const decodeXml = (s: string) =>
  s.replace(/&quot;/g, '"').replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&#xa;/g, '\n').replace(/&amp;/g, '&')

const labelHtmlOf = (xml: string) => {
  const match = /value="([^"]*)"/.exec(xml)
  return match ? decodeXml(match[1]) : ''
}

describe('isAllowedImageSource', () => {
  it('accepts data image URLs and the app icon base, rejects everything else', () => {
    expect(isAllowedImageSource('data:image/png;base64,iVBOR=')).toBe(true)
    expect(isAllowedImageSource(`${DIAGRAM_ICON_BASE}tech/go.svg`)).toBe(true)
    expect(isAllowedImageSource('https://attacker.example/beacon.gif')).toBe(false)
    expect(isAllowedImageSource('http://127.0.0.1:8080/probe')).toBe(false)
    expect(isAllowedImageSource('file:///etc/passwd')).toBe(false)
    expect(isAllowedImageSource('data:text/html;base64,PHNjcmlwdD4=')).toBe(false)
  })
})

describe('diagram JSON import', () => {
  const fileWithImage = (image: string) => JSON.stringify({
    format: 'adomnia-diagram',
    version: 2,
    id: 'd',
    name: 'x',
    activePageId: 'p1',
    pages: [{
      id: 'p1',
      name: 'P',
      viewport: { x: 0, y: 0, zoom: 1 },
      nodes: [{ id: 'n1', type: 'shape', position: { x: 0, y: 0 }, data: { shape: 'image', label: '', image, style: {} } }],
      edges: [],
    }],
  })

  it('drops an image URL that points outside the app', () => {
    const doc = parseDiagram(fileWithImage('https://attacker.example/beacon.gif'))
    expect(doc.pages[0].nodes[0].data.image).toBeUndefined()
  })

  it('keeps a data URL and an app icon URL', () => {
    expect(parseDiagram(fileWithImage('data:image/png;base64,iVBOR=')).pages[0].nodes[0].data.image).toBe('data:image/png;base64,iVBOR=')
    expect(parseDiagram(fileWithImage(`${DIAGRAM_ICON_BASE}tech/go.svg`)).pages[0].nodes[0].data.image).toBe(`${DIAGRAM_ICON_BASE}tech/go.svg`)
  })

  it('round-trips a legitimate image through serialize/parse', () => {
    const doc = { ...emptyDiagram('x'), nodes: [{ ...createNode('image', { x: 0, y: 0 }, { image: 'data:image/png;base64,iVBOR=' }), id: 'n1' }] }
    const back = parseDiagram(serializeDiagram(doc))
    expect(back.nodes[0].data.image).toBe('data:image/png;base64,iVBOR=')
  })
})

describe('draw.io import', () => {
  it('drops image styles that point outside the app and keeps data URLs', async () => {
    const xml = `<mxfile><diagram name="P"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` +
      `<mxCell id="n1" value="pic" style="shape=image;image=https://attacker.example/beacon.gif;" vertex="1" parent="1"><mxGeometry width="64" height="64" as="geometry"/></mxCell>` +
      `<mxCell id="n2" value="pic" style="shape=image;image=data:image/png,iVBOR=;" vertex="1" parent="1"><mxGeometry width="64" height="64" as="geometry"/></mxCell>` +
      `</root></mxGraphModel></diagram></mxfile>`
    const doc = await fromDrawio(xml, 'P')
    const foreign = doc.pages[0].nodes.find((node) => node.id === 'n1')!
    const dataUrl = doc.pages[0].nodes.find((node) => node.id === 'n2')!
    expect(foreign.data.image).toBeUndefined()
    expect(dataUrl.data.image).toBe('data:image/png;base64,iVBOR=')
  })
})

describe('inlineImages', () => {
  it('never fetches a URL outside the allowlist', async () => {
    const fetchMock = vi.fn().mockRejectedValue(new Error('no network in tests'))
    vi.stubGlobal('fetch', fetchMock)
    try {
      const icon = { ...createNode('image', { x: 0, y: 0 }, { image: `${DIAGRAM_ICON_BASE}tech/go.svg` }), id: 'a' }
      const foreign = { ...createNode('image', { x: 0, y: 0 }, { image: 'https://attacker.example/beacon.gif' }), id: 'b' }
      const doc = { ...emptyDiagram('x'), nodes: [icon, foreign] }
      const map = await inlineImages(doc)
      const fetched = fetchMock.mock.calls.map((call) => String(call[0]))
      expect(fetched).toEqual([`${DIAGRAM_ICON_BASE}tech/go.svg`])
      expect(map.has('https://attacker.example/beacon.gif')).toBe(false)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})

describe('toDrawio legend colors', () => {
  it('does not let a legend color break out of the label HTML attribute', () => {
    const evil = { ...createNode('legend', { x: 0, y: 0 }, { label: 'L', legend: [{ color: 'red" onload="alert(1)', label: 'x' }] }), id: 'lg' }
    expect(labelHtmlOf(toDrawio({ ...emptyDiagram('x'), nodes: [evil] }))).not.toContain('onload')
  })

  it('keeps a plain CSS color working', () => {
    const ok = { ...createNode('legend', { x: 0, y: 0 }, { label: 'L', legend: [{ color: '#82b366', label: 'x' }] }), id: 'lg' }
    expect(labelHtmlOf(toDrawio({ ...emptyDiagram('x'), nodes: [ok] }))).toContain('color="#82b366"')
  })
})
