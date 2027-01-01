import { describe, expect, it } from 'vitest'
import {
  buildPluginBridgeSource,
  buildPluginSrcdoc,
  isPluginBridgeCall,
  PLUGIN_BRIDGE_CHANNEL,
} from './pluginWebViewBridge'

describe('plugin web view bridge', () => {
  it('recognizes only well-shaped call messages', () => {
    expect(isPluginBridgeCall(null)).toBe(false)
    expect(isPluginBridgeCall('x')).toBe(false)
    expect(isPluginBridgeCall({ channel: PLUGIN_BRIDGE_CHANNEL, direction: 'result', requestId: 1, method: 'asset' })).toBe(false)
    expect(isPluginBridgeCall({ channel: 'other', direction: 'call', requestId: 1, method: 'asset' })).toBe(false)
    expect(isPluginBridgeCall({ channel: PLUGIN_BRIDGE_CHANNEL, direction: 'call', requestId: '1', method: 'asset' })).toBe(false)
    expect(isPluginBridgeCall({ channel: PLUGIN_BRIDGE_CHANNEL, direction: 'call', requestId: 1, method: 'asset' })).toBe(true)
  })

  it('embeds the plugin and view ids as JSON in the bridge source', () => {
    const source = buildPluginBridgeSource('acme"quoted', 'dash')
    expect(source).toContain('"acme\\"quoted"')
    expect(source).toContain('"dash"')
    expect(source).toContain('window.adomnia')
    expect(source).not.toContain('</script>')
  })

  it('exposes the full bridge API surface', () => {
    const source = buildPluginBridgeSource('acme', 'dash')
    for (const method of ['asset', 'call', 'notify', 'storage', 'ui', 'project', 'editor']) {
      expect(source).toContain(method)
    }
    for (const call of ['ui.pick', 'ui.confirm', 'ui.input', 'project.list', 'project.readFile', 'editor.document', 'editor.replaceText', 'storage.get', 'storage.set', 'storage.delete']) {
      expect(source).toContain(`"${call}"`)
    }
  })

  it('injects CSP and bridge right after <head> so they precede plugin scripts', () => {
    const html = '<!DOCTYPE html><html><head><title>t</title><script>evil()</script></head><body></body></html>'
    const srcdoc = buildPluginSrcdoc(html, 'BRIDGE')
    const headAt = srcdoc.indexOf('<head>')
    expect(srcdoc.indexOf('Content-Security-Policy')).toBeGreaterThan(headAt)
    expect(srcdoc.indexOf('BRIDGE')).toBeGreaterThan(headAt)
    expect(srcdoc.indexOf('BRIDGE')).toBeLessThan(srcdoc.indexOf('evil()'))
    expect(srcdoc).toContain("connect-src 'none'")
  })

  it('synthesizes a head when the page has none', () => {
    const withHtmlTag = buildPluginSrcdoc('<html><body>hi</body></html>', 'BRIDGE')
    expect(withHtmlTag).toContain('<head>')
    expect(withHtmlTag.indexOf('BRIDGE')).toBeLessThan(withHtmlTag.indexOf('hi'))
    const fragment = buildPluginSrcdoc('<p>hi</p>', 'BRIDGE')
    expect(fragment).toContain('<!DOCTYPE html>')
    expect(fragment.indexOf('BRIDGE')).toBeLessThan(fragment.indexOf('<p>hi</p>'))
  })
})
