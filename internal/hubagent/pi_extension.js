// Pi has no MCP client: this extension starts the adOmnia server above and offers its tools to Pi.
import { spawn } from 'node:child_process'
import { createInterface } from 'node:readline'

const MAX_TEXT = 50_000
const STARTUP_MS = 20_000

function connect() {
  const child = spawn(server[0], server.slice(1), { stdio: ['pipe', 'pipe', 'ignore'], windowsHide: true })
  const pending = new Map()
  let nextId = 0
  let closed = null
  const close = (reason) => {
    closed ??= reason
    for (const { reject } of pending.values()) reject(closed)
    pending.clear()
  }
  child.on('error', close)
  child.on('exit', () => close(new Error('the adOmnia MCP server stopped')))
  child.stdin.on('error', close)
  createInterface({ input: child.stdout }).on('line', (line) => {
    let message
    try { message = JSON.parse(line) } catch { return }
    const waiting = pending.get(message.id)
    if (!waiting) return
    pending.delete(message.id)
    if (message.error) waiting.reject(new Error(message.error.message))
    else waiting.resolve(message.result)
  })
  const send = (message) => child.stdin.write(`${JSON.stringify({ jsonrpc: '2.0', ...message })}\n`)
  const request = (method, params, signal) => new Promise((resolve, reject) => {
    if (closed) { reject(closed); return }
    const id = ++nextId
    const abort = () => {
      if (!pending.delete(id)) return
      send({ method: 'notifications/cancelled', params: { requestId: id } })
      reject(new Error('cancelled'))
    }
    const settle = (done) => (value) => { signal?.removeEventListener('abort', abort); done(value) }
    pending.set(id, { resolve: settle(resolve), reject: settle(reject) })
    if (signal?.aborted) { abort(); return }
    signal?.addEventListener('abort', abort, { once: true })
    send({ id, method, params })
  })
  return { request, send, stop: () => { child.stdin.end(); child.kill() } }
}

function content(item) {
  if (item.type === 'image') return item
  const text = item.text ?? JSON.stringify(item)
  if (text.length <= MAX_TEXT) return { type: 'text', text }
  return { type: 'text', text: `${text.slice(0, MAX_TEXT)}\n[cut: ${text.length - MAX_TEXT} more characters; ask for a smaller result]` }
}

export default function adomnia(pi) {
  let client = null
  pi.on('session_start', async (_event, ctx) => {
    client?.stop()
    client = connect()
    const startup = AbortSignal.timeout(STARTUP_MS)
    try {
      await client.request('initialize', { protocolVersion: '2025-06-18', capabilities: {}, clientInfo: { name: 'pi', version: '1' } }, startup)
      client.send({ method: 'notifications/initialized' })
      const { tools } = await client.request('tools/list', {}, startup)
      for (const tool of tools) {
        pi.registerTool({
          name: `adomnia_${tool.name}`,
          label: tool.title ?? tool.name,
          description: tool.description ?? tool.name,
          parameters: tool.inputSchema,
          async execute(_id, params, signal) {
            const result = await client.request('tools/call', { name: tool.name, arguments: params }, signal)
            const items = (result.content ?? []).map((item) => content(item))
            if (result.isError) throw new Error(items.map((item) => item.text ?? '').join('\n') || 'the tool failed')
            return { content: items, details: undefined }
          },
        })
      }
      if (ctx.hasUI) ctx.ui.setStatus('adomnia', `adOmnia: ${tools.length} tools`)
    } catch (error) {
      client.stop()
      if (ctx.hasUI) ctx.ui.notify(`adOmnia is not connected: ${error.message}`, 'error')
    }
  })
  pi.on('session_shutdown', () => { client?.stop(); client = null })
}
