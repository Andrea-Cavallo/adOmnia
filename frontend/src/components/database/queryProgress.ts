import type { DbResult } from './dbShared'

export async function readQueryStream(body: ReadableStream<Uint8Array>, update: (result: DbResult) => void): Promise<DbResult> {
  const reader = body.pipeThrough(new TextDecoderStream() as unknown as ReadableWritablePair<string, Uint8Array>).getReader()
  const rows: DbResult['rows'] = []
  let buffered = ''
  let last = -Infinity
  try {
    while (true) {
      // Each chunk may end in the middle of a UTF-8 character or JSON record.
      const chunk = await reader.read()
      if (chunk.done) throw new Error('Query stream ended before completion')
      buffered += chunk.value
      let end: number
      while ((end = buffered.indexOf('\n')) >= 0) {
        const line = buffered.slice(0, end)
        buffered = buffered.slice(end + 1)
        if (!line.trim()) continue
        const frame = JSON.parse(line) as DbResult & { error?: string; done?: DbResult }
        if (frame.error) throw new Error(frame.error)
        const result = frame.done ?? frame
        for (const row of result.rows) rows.push(row)
        if (frame.done) return { ...result, rows }
        if (performance.now() - last >= 80) {
          last = performance.now()
          update({ ...result, rows: rows.slice() })
        }
      }
    }
  } finally {
    await reader.cancel().catch(() => undefined)
  }
}
