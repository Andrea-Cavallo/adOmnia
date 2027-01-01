// Bridge protocol between a plugin web view (a sandboxed iframe with an opaque
// origin) and the host. The page calls window.adomnia.*; every call travels as
// a postMessage with a requestId that the host answers with a result message.
// The host only answers messages whose event.source is its own iframe, and every
// method is executed by the backend, which re-checks the plugin's permissions.

export const PLUGIN_BRIDGE_CHANNEL = 'adomnia-plugin'

export interface PluginBridgeCall {
  channel: typeof PLUGIN_BRIDGE_CHANNEL
  direction: 'call'
  requestId: number
  method: string
  params?: Record<string, unknown>
}

export function isPluginBridgeCall(data: unknown): data is PluginBridgeCall {
  if (typeof data !== 'object' || data === null) return false
  const msg = data as Record<string, unknown>
  return (
    msg.channel === PLUGIN_BRIDGE_CHANNEL &&
    msg.direction === 'call' &&
    typeof msg.requestId === 'number' &&
    typeof msg.method === 'string'
  )
}

// The page has no network (connect-src 'none') and no same-origin access:
// scripts and styles are inline, images and fonts travel as data: URLs built
// from adomnia.asset() responses.
const PLUGIN_CSP =
  "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; media-src data:; connect-src 'none'"

/** The window.adomnia script injected into the page before any plugin script. */
export function buildPluginBridgeSource(pluginId: string, viewId: string): string {
  return [
    '(() => {',
    '  let seq = 0',
    '  const pending = new Map()',
    '  window.addEventListener("message", (event) => {',
    '    const msg = event.data',
    '    if (!msg || msg.channel !== "adomnia-plugin" || msg.direction !== "result") return',
    '    const entry = pending.get(msg.requestId)',
    '    if (!entry) return',
    '    pending.delete(msg.requestId)',
    '    clearTimeout(entry.timer)',
    '    if (msg.ok) entry.resolve(msg.result)',
    '    else entry.reject(new Error(msg.error || "plugin call failed"))',
    '  })',
    '  const call = (method, params) => new Promise((resolve, reject) => {',
    '    const requestId = ++seq',
    '    const timer = setTimeout(() => {',
    '      pending.delete(requestId)',
    '      reject(new Error("plugin call timed out: " + method))',
    '    }, 30000)',
    '    pending.set(requestId, { resolve, reject, timer })',
    '    window.parent.postMessage({ channel: "adomnia-plugin", direction: "call", requestId, method, params }, "*")',
    '  })',
    '  window.adomnia = {',
    '    pluginId: ' + JSON.stringify(pluginId) + ',',
    '    viewId: ' + JSON.stringify(viewId) + ',',
    '    asset: (path) => call("asset", { path }),',
    '    call: (action, args) => call("action", { action, args }),',
    '    notify: (title, message, kind) => call("notify", { title, message, kind }),',
    '    storage: {',
    '      get: (key) => call("storage.get", { key }),',
    '      set: (key, value) => call("storage.set", { key, value }),',
    '      delete: (key) => call("storage.delete", { key })',
    '    },',
    '    ui: {',
    '      pick: (title, items) => call("ui.pick", { title, items }),',
    '      confirm: (title, body) => call("ui.confirm", { title, body }),',
    '      input: (prompt, value) => call("ui.input", { prompt, value })',
    '    },',
    '    project: {',
    '      list: () => call("project.list", {}),',
    '      readFile: (path, sessionId) => call("project.readFile", { path, sessionId })',
    '    },',
    '    editor: {',
    '      document: () => call("editor.document", {}),',
    '      replaceText: (text) => call("editor.replaceText", { text })',
    '    }',
    '  }',
    '})()',
  ].join('\n')
}

/**
 * Assembles the iframe srcdoc: the CSP meta and the bridge script are injected
 * right after <head> (or synthesized when the page has none) so they are in
 * place before any plugin script runs.
 */
export function buildPluginSrcdoc(html: string, bridgeSource: string): string {
  const injection =
    '<meta http-equiv="Content-Security-Policy" content="' + PLUGIN_CSP + '">' +
    '<script>' + bridgeSource + '</script>'
  const head = /<head[^>]*>/i.exec(html)
  if (head) {
    const at = head.index + head[0].length
    return html.slice(0, at) + injection + html.slice(at)
  }
  const htmlTag = /<html[^>]*>/i.exec(html)
  if (htmlTag) {
    const at = htmlTag.index + htmlTag[0].length
    return html.slice(0, at) + '<head>' + injection + '</head>' + html.slice(at)
  }
  return '<!DOCTYPE html><html><head>' + injection + '</head><body>' + html + '</body></html>'
}
