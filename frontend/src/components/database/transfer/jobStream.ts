/**
 * Long Database Studio jobs (export, import, script) answer with NDJSON frames:
 * {"progress":…} while running, then {"done":…} or {"error":"…"}. A plain
 * (non-stream) error response is the HTTP body text.
 */
export async function readJob<P, D>(res: Response, onProgress: (p: P) => void): Promise<D> {
  if (!res.ok) throw new JobError((await res.text()).trim() || res.statusText, res.status)
  if (!res.body) throw new JobError('Empty response from the backend', 0)
  const reader = res.body.pipeThrough(new TextDecoderStream()).getReader()
  let buffer = ''
  for (;;) {
    const { value, done } = await reader.read()
    if (value) buffer += value
    const lines = buffer.split('\n')
    buffer = done ? '' : lines.pop() ?? ''
    for (const line of lines) {
      if (!line.trim()) continue
      const frame = JSON.parse(line) as { progress?: P; done?: D; error?: string }
      if (frame.error !== undefined) throw new JobError(frame.error, 200)
      if (frame.done !== undefined) return frame.done
      if (frame.progress !== undefined) onProgress(frame.progress)
    }
    if (done) throw new JobError('The job ended without a result', 0)
  }
}

export class JobError extends Error {
  constructor(message: string, readonly status: number) { super(message) }
  /** Safe Mode asks for an explicit confirmation before writing (HTTP 409). */
  get needsConfirm() { return this.status === 409 }
}

export function formatBytes(n: number): string {
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}
