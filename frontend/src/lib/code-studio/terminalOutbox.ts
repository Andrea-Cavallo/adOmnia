interface Transport {
  write: (terminalId: string, data: string) => Promise<void>
  resize: (terminalId: string, columns: number, rows: number) => Promise<void>
}

interface Outbox {
  input: string
  size: [columns: number, rows: number] | null
  busy: boolean
}

/**
 * One call in flight per terminal: concurrent calls may overtake each other, which swaps keystrokes
 * and leaves the PTY at an old size. What is typed meanwhile travels together in the next call.
 */
export function createTerminalOutbox(transport: Transport) {
  const boxes = new Map<string, Outbox>()

  const flush = async (terminalId: string, box: Outbox): Promise<void> => {
    if (box.busy) return
    box.busy = true
    try {
      while (box.size || box.input) {
        if (box.size) {
          const [columns, rows] = box.size
          box.size = null
          // oxlint-disable-next-line eslint/no-await-in-loop -- order is the point of this queue
          await transport.resize(terminalId, columns, rows).catch(() => undefined) // the next fit sends it again
          continue
        }
        const input = box.input
        box.input = ''
        // oxlint-disable-next-line eslint/no-await-in-loop -- order is the point of this queue
        await transport.write(terminalId, input)
      }
    } finally {
      boxes.delete(terminalId) // on a failed write what was queued behind it is dropped, never sent late
    }
  }

  const boxOf = (terminalId: string): Outbox => {
    const box = boxes.get(terminalId) ?? { input: '', size: null, busy: false }
    boxes.set(terminalId, box)
    return box
  }

  return {
    /** Rejects only for the caller that started the failed call, so an error is shown once. */
    write: (terminalId: string, data: string): Promise<void> => {
      const box = boxOf(terminalId)
      box.input += data
      return flush(terminalId, box)
    },
    resize: (terminalId: string, columns: number, rows: number): Promise<void> => {
      const box = boxOf(terminalId)
      box.size = [columns, rows]
      return flush(terminalId, box)
    },
  }
}
