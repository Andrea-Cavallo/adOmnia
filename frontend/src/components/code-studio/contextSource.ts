// Use adjacent comments only. Never attribute a previous declaration's notes to a new one.
export function sourceNotes(lines: string[], line: number): string {
  const notes: string[] = []
  let block = false
  for (let n = line - 2; n >= 0 && n >= line - 81; n--) {
    const text = lines[n].trim()
    // Annotazioni Java e decorator Python tra il commento e la dichiarazione (@Component, @app.get(...)).
    // ponytail: solo annotazioni su una riga; una @RequestMapping( su più righe interrompe ancora la ricerca.
    if (!notes.length && !block && text.startsWith('@')) continue
    if (!notes.length && text.endsWith('*/')) block = true
    if (!block && !/^(?:\/\/|#)/.test(text)) break
    notes.unshift(text.replace(/\*\/$/, '').replace(/^(?:\/\*+|\*|\/{2,3}|#) ?/, ''))
    if (block && text.startsWith('/*')) break
    if (block && !text.startsWith('*') && /\*\/$/.test(text)) return ''
  }
  return javadocInline(notes.join('\n').trim())
}

/** Tag inline di Javadoc in Markdown: {@code x} e {@literal x} come codice, {@link A#b label} come label o `A#b`. */
export function javadocInline(text: string): string {
  return text
    .replace(/\{@(?:code|literal)\s+([^{}]*)\}/g, (_, body: string) => `\`${body.trim()}\``)
    .replace(/\{@link(?:plain)?\s+(\S+?)(?:\s+([^{}]+))?\}/g, (_, target: string, label?: string) => label ? label.trim() : `\`${target}\``)
}

export function fileSummary(lines: string[]): string {
  const declaration = lines.slice(0, 40).findIndex(text => /^\s*package\s+\w+/.test(text))
  return declaration > 0 ? sourceNotes(lines, declaration + 1) : ''
}
