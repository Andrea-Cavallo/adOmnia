// @vitest-environment happy-dom
import { Terminal } from '@xterm/xterm'
import { expect, it, vi } from 'vitest'
import { terminalFlow } from './terminalResize'

const REDRAW = '\x1b[?25l\x1b[H'
const lines = (from: number, to: number, eol = '\r\n') => Array.from({ length: to - from + 1 }, (_, index) => `line ${from + index}${eol}`).join('')
const view = (rows: number) => new Terminal({ cols: 80, rows, scrollback: 1000, allowProposedApi: true, windowsPty: { backend: 'conpty', buildNumber: 21376 } })
const drawn = (terminal: Terminal) => new Promise<void>((done) => { terminal.write('', done) })
function numbers(terminal: Terminal): number[] {
  const buffer = terminal.buffer.active
  return Array.from({ length: buffer.length }, (_, row) => /line (\d+)/.exec(buffer.getLine(row)?.translateToString(true) ?? '')?.[1]).filter(Boolean).map(Number)
}
const oneTo = (last: number) => Array.from({ length: last }, (_, index) => index + 1)

it.each([
  ['grows', 10, 20, lines(1, 30), REDRAW + lines(22, 30, '\x1b[K\r\n')],
  ['shrinks', 20, 10, lines(1, 30), REDRAW + lines(22, 30, '\x1b[K\r\n')],
  ['scrolls before the redraw', 20, 10, lines(1, 30), REDRAW + lines(27, 35, '\x1b[K\r\n')],
  ['announces its scroll', 20, 10, lines(1, 29) + 'line 30\r', '\x1b[?25l\x1b[10;1H\n\x1b[H' + lines(22, 30, '\x1b[K\r\n')],
])('keeps every line when the shell %s', async (_, from, to, before, after) => {
  const terminal = view(from)
  const flow = terminalFlow(terminal, vi.fn(), true)
  flow.write(before)
  flow.resize(80, to)
  flow.write(after)
  flow.write('line 36\r\n')
  await drawn(terminal); await drawn(terminal)
  expect(terminal.rows).toBe(to)
  const shown = numbers(terminal)
  expect(shown.slice(0, -1)).toEqual(oneTo(shown.length - 1))
  expect(shown[shown.length - 1]).toBe(36)
})

it('resizes the view after a while when the shell does not redraw', async () => {
  const terminal = view(10)
  terminalFlow(terminal, vi.fn(), true).resize(80, 20)
  expect(terminal.rows).toBe(10)
  await vi.waitFor(() => expect(terminal.rows).toBe(20))
})

it('recognises the redraw of a program that hides the cursor', async () => {
  const terminal = view(10)
  const flow = terminalFlow(terminal, vi.fn(), true)
  flow.resize(80, 20)
  flow.write('\x1b[Hfull screen')
  await drawn(terminal)
  expect(terminal.rows).toBe(20)
})

it('sends one resize at a time, only the last one waiting, and never the same size twice', async () => {
  const terminal = view(10)
  const shell = vi.fn()
  const flow = terminalFlow(terminal, shell, true)
  flow.resize(80, 47); flow.resize(80, 30); flow.resize(90, 20)
  expect(shell.mock.calls).toEqual([[80, 47]])
  flow.write(REDRAW)
  await drawn(terminal)
  expect(shell.mock.calls).toEqual([[80, 47], [90, 20]])
  flow.write(REDRAW)
  await drawn(terminal)
  flow.resize(90, 20)
  expect(shell).toHaveBeenCalledTimes(2)
  expect([terminal.cols, terminal.rows]).toEqual([90, 20])
})

it('resizes at once without ConPTY', () => {
  const terminal = view(10)
  terminalFlow(terminal, vi.fn(), false).resize(80, 47)
  expect(terminal.rows).toBe(47)
})
