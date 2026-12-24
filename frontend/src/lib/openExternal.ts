// Open a URL in the user's real browser (Wails), falling back to window.open.
export function openExternal(url: string): void {
  // Only web URLs may leave the app for an OS protocol handler.
  let target: URL
  try { target = new URL(url) } catch { return }
  if (target.protocol !== 'http:' && target.protocol !== 'https:') return
  const href = target.href
  import('@/wailsjs/runtime/runtime')
    .then(({ BrowserOpenURL }) => BrowserOpenURL(href))
    .catch(() => window.open(href, '_blank', 'noopener,noreferrer'))
}
