/**
 * Wraps the Archify workbench HTML for the in-app sandboxed panel: the CSP meta goes
 * right after the document's own <head>, so the workbench keeps its structure instead of
 * being nested inside a foreign body. Network stays blocked until the user allows it,
 * the same policy Code Studio's HTML preview uses.
 */

const NETWORK_OFF =
  "default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' data: blob:; style-src 'unsafe-inline' data: blob:; img-src data: blob:; font-src data: blob:; media-src data: blob:; connect-src 'none'; frame-src 'none'"
const NETWORK_ON =
  "default-src 'self' data: blob: http: https:; script-src 'unsafe-inline' 'unsafe-eval' data: blob: http: https:; style-src 'unsafe-inline' data: blob: http: https:; connect-src http: https: ws: wss:; frame-src http: https:"

/** Injects the CSP meta as the first child of <head>; falls back to prepending it. */
export function archifyPreviewDocument(html: string, network: boolean): string {
  const policy = network ? NETWORK_ON : NETWORK_OFF
  const meta = `<meta http-equiv="Content-Security-Policy" content="${policy}">`
  const head = /<head[^>]*>/i.exec(html)
  if (head && head.index !== undefined) {
    const at = head.index + head[0].length
    return html.slice(0, at) + meta + html.slice(at)
  }
  return meta + html
}
