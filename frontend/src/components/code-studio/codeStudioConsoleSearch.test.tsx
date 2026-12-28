import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { parseConsoleLines } from './codeStudioConsoleLines'
import { consoleMatches, markConsoleText, searchConsoleLines } from './codeStudioConsoleSearch'

const marked = (text: string, offset: number, query: string, line = text) =>
  renderToStaticMarkup(<>{markConsoleText(text, offset, consoleMatches(line, query))}</>).replace(/ class="[^"]*"/g, '')

describe('Run console search', () => {
  it('finds text regardless of case, colours and regex characters', () => {
    const lines = parseConsoleLines([{ stream: 'stdout', sequence: 1, text: 'start \x1b[31mLeg\x1b[0macy [x] (1)\nother\n' }])
    expect(searchConsoleLines(lines, 'LEGACY', false).map((line) => line.text)).toEqual(['start Legacy [x] (1)'])
    expect(searchConsoleLines(lines, '[x] (1)', false)).toHaveLength(1)
    expect(searchConsoleLines(lines, 'missing', false)).toHaveLength(0)
    expect(searchConsoleLines(lines, '', false)).toHaveLength(2)
  })
  it('highlights every occurrence', () => {
    expect(marked('legacy and LEGACY!', 0, 'legacy')).toBe('<mark>legacy</mark> and <mark>LEGACY</mark>!')
    expect(marked('plain', 0, 'legacy')).toBe('plain')
  })
  it('highlights a match that spans two coloured segments', () => {
    expect(marked('INFO', 0, 'info ready', 'INFO ready')).toBe('<mark>INFO</mark>')
    expect(marked(' ready', 4, 'info ready', 'INFO ready')).toBe('<mark> ready</mark>')
  })
})
