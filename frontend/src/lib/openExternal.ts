/** The URL as an http(s) href, or null when it is not a web URL. Remote data (advisory references) is untrusted. */
export function webUrlOrNull(url: string): string | null {
  let target: URL
  try { target = new URL(url) } catch { return null }
  if (target.protocol !== 'http:' && target.protocol !== 'https:') return null
  return target.href
}

// Open a URL in the user's real browser (Wails), falling back to window.open.
export function openExternal(url: string): void {
  // Only web URLs may leave the app for an OS protocol handler.
  const href = webUrlOrNull(url)
  if (!href) return
  import('@/wailsjs/runtime/runtime')
    .then(({ BrowserOpenURL }) => BrowserOpenURL(href))
    .catch(() => window.open(href, '_blank', 'noopener,noreferrer'))
}
