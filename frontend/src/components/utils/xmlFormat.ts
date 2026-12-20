export function xmlFormat(xml: string): string {
  try {
    const parser = new DOMParser()
    // In-memory XML parse only: the document is never mounted, and the formatted text is rendered by React.
    // codeql[js/xss-through-dom]
    const doc = parser.parseFromString(xml, 'text/xml')
    const error = doc.querySelector('parsererror')
    if (error || !doc.documentElement || doc.documentElement.tagName === 'parsererror') return `XML Error: ${error?.textContent || 'Invalid XML'}`
    const serializer = new XMLSerializer()
    let result = serializer.serializeToString(doc)
    // Basic indent
    const tabs = (n: number) => '  '.repeat(n)
    let indent = 0
    result = result.replace(/(<\/?[^<>]+>)/g, (m) => {
      if (m.startsWith('</')) indent = Math.max(0, indent - 1)
      const out = tabs(indent) + m
      if (!m.startsWith('</') && !m.endsWith('/>') && !m.startsWith('<?')) indent++
      return out + '\n'
    })
    return result.trim()
  } catch {
    return 'Failed to format XML'
  }
}

export function xmlValidate(xml: string): string {
  try {
    const parser = new DOMParser()
    // In-memory XML parse only: the document is never mounted, and the status text is rendered by React.
    // codeql[js/xss-through-dom]
    const doc = parser.parseFromString(xml, 'text/xml')
    const error = doc.querySelector('parsererror')
    if (error || !doc.documentElement || doc.documentElement.tagName === 'parsererror') return `Invalid XML: ${error?.textContent || 'Invalid XML'}`
    return 'Valid XML'
  } catch {
    return 'Failed to parse XML'
  }
}
