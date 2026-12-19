// Use adjacent comments only. Never attribute a previous declaration's notes to a new one.
export function sourceNotes(lines: string[], line: number): string {
  const notes: string[] = []
  let block = false
  for (let n = line - 2; n >= 0 && n >= line - 81; n--) {
    const text = lines[n].trim()
    if (!notes.length && text.endsWith('*/')) block = true
    if (!block && !/^(?:\/\/|#)/.test(text)) break
    notes.unshift(text.replace(/\*\/$/, '').replace(/^(?:\/\*+|\*|\/{2,3}|#) ?/, ''))
    if (block && text.startsWith('/*')) break
    if (block && !text.startsWith('*') && /\*\/$/.test(text)) return ''
  }
  return notes.join('\n').trim()
}

export function fileSummary(lines: string[]): string {
  const declaration = lines.slice(0, 40).findIndex(text => /^\s*package\s+\w+/.test(text))
  return declaration > 0 ? sourceNotes(lines, declaration + 1) : ''
}
