import type { Terminal } from '@xterm/xterm'

/** How ConPTY starts to redraw its screen after a resize, at times with a scroll first; it hides the
 *  cursor only if the program shows it.
 *  ponytail: a sequence split between two chunks is missed and the resize waits REDRAW_WAIT_MS. */
// eslint-disable-next-line no-control-regex
const REDRAW = /(\x1b\[\?25l)?(?:\x1b\[\d+;\d+H(\n+))?\x1b\[H/
const REDRAW_WAIT_MS = 400

type View = Pick<Terminal, 'write' | 'resize' | 'cols' | 'rows' | 'buffer'>
interface Size { cols: number; rows: number }
interface TerminalFlow { write: (data: string) => void; resize: (cols: number, rows: number) => void; dispose: () => void }

const plain = (row: string) => row
  // eslint-disable-next-line no-control-regex
  .replace(/\x1b\[(\d*)C/g, (_, count: string) => ' '.repeat(Number(count) || 1)).replace(/\x1b\[[\d;?]*[A-Za-z]/g, '').trimEnd()

/** Lines the shell scrolled away between the resize and its redraw: the view still shows them on top, and
 *  the redraw would overwrite them. ponytail: identical lines cannot be told apart, the fewest are kept. */
function scrolledAway(terminal: View, redraw: string): number {
  const buffer = terminal.buffer.active
  if (buffer.type === 'alternate') return 0
  const announced = REDRAW.exec(redraw)?.[2]?.length ?? 0
  const shown = Array.from({ length: terminal.rows }, (_, row) => buffer.getLine(buffer.baseY + row)?.translateToString(true, 0, terminal.cols).trimEnd() ?? '')
  while (shown.length && !shown[shown.length - 1]) shown.pop()
  const drawn = redraw.replace(REDRAW, '').split('\r\n').map((row) => plain(row))
  // The last line shown may still have been growing.
  const matches = (from: number) => shown.slice(from).every((row, index, rest) => (index === rest.length - 1 ? drawn[index]?.startsWith(row) : drawn[index] === row))
  const found = shown.findIndex((_, from) => matches(from))
  return Math.max(found, announced)
}

/** Resizes the view exactly where the shell did in its output. ConPTY redraws from its first row, so a view
 *  resized a moment before or after overwrites the lines printed meanwhile. Elsewhere it resizes at once. */
export function terminalFlow(terminal: View, resizeShell: (cols: number, rows: number) => void, conpty: boolean): TerminalFlow {
  let pending: Size | null = null
  let next: Size | null = null
  let held: string | null = null // output that came while the view was being resized
  let sent: Size | null = null
  let timer: ReturnType<typeof setTimeout> | undefined
  const send = (size: Size) => {
    // ConPTY redraws even for the size it already has: that redraw would be taken for the next one.
    if (sent?.cols === size.cols && sent.rows === size.rows) return
    sent = size
    if (conpty) {
      pending = size
      timer = setTimeout(() => settle(''), REDRAW_WAIT_MS) // the shell ended or had nothing to redraw
    } else terminal.resize(size.cols, size.rows)
    resizeShell(size.cols, size.rows)
  }
  const settle = (redraw: string) => {
    clearTimeout(timer)
    const size = pending
    if (!size || held !== null) return
    held = redraw
    // Through write: the output already queued is drawn at the old size first.
    terminal.write('', () => {
      terminal.resize(size.cols, size.rows)
      const lost = redraw ? scrolledAway(terminal, redraw) : 0
      if (lost) terminal.write(`\x1b[${size.rows};1H${'\n'.repeat(lost)}`)
      if (held) terminal.write(held.replace(REDRAW, '$1\x1b[H')) // its scroll is counted in lost
      held = null
      pending = null
      const following = next
      next = null
      if (following) send(following)
    })
  }
  return {
    write: (data) => {
      if (held !== null) { held += data; return }
      const start = pending ? REDRAW.exec(data) : null
      if (!start) { terminal.write(data); return }
      if (start.index) terminal.write(data.slice(0, start.index))
      settle(data.slice(start.index))
    },
    // One at a time: with two in flight, a redraw could not be matched to its size.
    resize: (cols, rows) => { if (pending) next = { cols, rows }; else send({ cols, rows }) },
    dispose: () => { clearTimeout(timer); next = null },
  }
}
