import { describe, expect, it } from 'vitest'
import { readJob } from './jobStream'

const stream = (...chunks: string[]) => new Response(new ReadableStream({
  start(c) { for (const chunk of chunks) c.enqueue(new TextEncoder().encode(chunk)); c.close() },
}), { headers: { 'Content-Type': 'application/x-ndjson' } })

describe('readJob', () => {
  it('reports progress frames split across chunks and returns done', async () => {
    const seen: unknown[] = []
    const done = await readJob(stream('{"progress":{"rows":1}}\n{"prog', 'ress":{"rows":2}}\n{"done":{"rows":3}}\n'), (p) => seen.push(p))
    expect(seen).toEqual([{ rows: 1 }, { rows: 2 }])
    expect(done).toEqual({ rows: 3 })
  })
  it('throws the error frame and plain HTTP errors with their status', async () => {
    await expect(readJob(stream('{"error":"cancelled"}\n'), () => {})).rejects.toThrow('cancelled')
    await expect(readJob(new Response('Safe Mode', { status: 409 }), () => {})).rejects.toMatchObject({ needsConfirm: true })
  })
})
