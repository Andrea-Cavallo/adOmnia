// @vitest-environment happy-dom
import { expect, it } from 'vitest'
import { Terminal } from '@xterm/xterm'
import { terminalPlatform } from './terminalAppearance'

const line = (n: number) => `line ${String(n).padStart(3, '0')}`
const write = (terminal: Terminal, text: string) => new Promise<void>((resolve) => { terminal.write(text, resolve) })

/** What ConPTY sends after 13 rows become 47: its last rows from the top, then blank ones. */
async function growAsConpty(options: ReturnType<typeof terminalPlatform>): Promise<number[]> {
  const terminal = new Terminal({ cols: 40, rows: 13, scrollback: 1000, allowProposedApi: true, ...options })
  for (let n = 1; n <= 100; n++) await write(terminal, `${line(n)}\r\n`)
  terminal.resize(40, 47)
  const screen = Array.from({ length: 12 }, (_, index) => `${line(89 + index)}\x1b[K`)
  await write(terminal, `\x1b[H${screen.join('\r\n')}\r\n${'\x1b[K\r\n'.repeat(34)}\x1b[K\x1b[13;1H`)
  const buffer = terminal.buffer.active
  const text = Array.from({ length: buffer.length }, (_, index) => buffer.getLine(index)?.translateToString(true) ?? '').join('\n')
  terminal.dispose()
  return Array.from({ length: 100 }, (_, index) => index + 1).filter((n) => !text.includes(line(n)))
}

it('a taller Windows terminal loses no output', async () => {
  expect(await growAsConpty(terminalPlatform('Win32'))).toEqual([])
  expect(await growAsConpty(terminalPlatform('Linux x86_64'))).not.toEqual([])
})
