import { describe, expect, it } from 'vitest'
import { createTerminalOutbox } from './terminalOutbox'

function slowTransport() {
  const calls: string[] = []
  const pending: Array<{ resolve: () => void; reject: (error: Error) => void }> = []
  const call = (label: string) => new Promise<void>((resolve, reject) => { calls.push(label); pending.push({ resolve, reject }) })
  const outbox = createTerminalOutbox({ write: (id, data) => call(`${id}:${data}`), resize: (id, columns, rows) => call(`${id}:${columns}x${rows}`) })
  const settle = async (error?: Error) => { const next = pending.shift(); if (error) next?.reject(error); else next?.resolve(); await new Promise((done) => setTimeout(done, 0)) }
  return { calls, outbox, settle }
}

describe('terminal outbox', () => {
  it('keeps keystrokes in order with one call in flight, and only the latest size', async () => {
    const { calls, outbox, settle } = slowTransport()
    void outbox.write('t', 'l')
    void outbox.write('t', 's')
    void outbox.resize('t', 100, 30)
    void outbox.resize('t', 120, 40)
    void outbox.write('t', '\r')
    void outbox.write('other', 'x')
    expect(calls).toEqual(['t:l', 'other:x'])
    await settle()
    await settle()
    expect(calls).toEqual(['t:l', 'other:x', 't:120x40'])
    await settle()
    expect(calls[calls.length - 1]).toBe('t:s\r')
  })

  it('reports a failed write once and does not replay what was queued', async () => {
    const { calls, outbox, settle } = slowTransport()
    const first = outbox.write('t', 'a')
    const second = outbox.write('t', 'b')
    const failed = expect(first).rejects.toThrow('gone')
    await settle(new Error('gone'))
    await failed
    await expect(second).resolves.toBeUndefined()
    expect(calls).toEqual(['t:a'])
    void outbox.write('t', 'c')
    expect(calls[calls.length - 1]).toBe('t:c')
  })
})
