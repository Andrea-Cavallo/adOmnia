import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const invoke = vi.hoisted(() => vi.fn(async () => ({ routed: true })))
const local = vi.hoisted(() => ({ OpenDocument: vi.fn(async () => ({ local: true })), StartRun: vi.fn(async () => ({ local: true })) }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => ({ Invoke: invoke }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/goide', () => local)

import { routeGoIDE, sessionOfCall } from './goideRemoteRouting'
// @ts-expect-error -- plain .mjs build script without type declarations
import { goideFunctionNames, renderProxy } from '../../../scripts/generate-goide-remote-proxy.mjs'

describe('GoIDE remote routing', () => {
  beforeEach(() => { invoke.mockClear(); local.OpenDocument.mockClear(); local.StartRun.mockClear() })

  it('keeps local sessions on the unchanged binding', async () => {
    await expect(routeGoIDE('OpenDocument', local.OpenDocument, ['session-abc', 'main.go'] as never)).resolves.toEqual({ local: true })
    expect(local.OpenDocument).toHaveBeenCalledWith('session-abc', 'main.go')
    expect(invoke).not.toHaveBeenCalled()
  })

  it('sends ssh~ sessions to RemoteSSH.Invoke, by first argument or sessionId field', async () => {
    await routeGoIDE('OpenDocument', local.OpenDocument, ['ssh~c1~x', 'main.go'] as never)
    await routeGoIDE('StartRun', local.StartRun, [{ sessionId: 'ssh~c1~x', target: './cmd' }] as never)
    expect(invoke).toHaveBeenNthCalledWith(1, 'OpenDocument', ['ssh~c1~x', 'main.go'])
    expect(invoke).toHaveBeenNthCalledWith(2, 'StartRun', [{ sessionId: 'ssh~c1~x', target: './cmd' }])
    expect(local.OpenDocument).not.toHaveBeenCalled()
    expect(local.StartRun).not.toHaveBeenCalled()
  })

  it('reads the session of a call', () => {
    expect(sessionOfCall([])).toBeNull()
    expect(sessionOfCall([{ path: '/x' }])).toBeNull()
    expect(sessionOfCall([{ sessionId: 'ssh~a~b' }])).toBe('ssh~a~b')
  })

  it('generated proxy is in sync with the GoIDE bindings', () => {
    const root = resolve(import.meta.dirname, '../../..')
    const names = goideFunctionNames(readFileSync(resolve(root, 'bindings/github.com/Andrea-Cavallo/adOmnia/goide.ts'), 'utf8'))
    const generated = readFileSync(resolve(root, 'src/lib/code-studio/goideRemoteProxy.generated.ts'), 'utf8').split('\r\n').join('\n')
    expect(names.length).toBeGreaterThan(400)
    expect(generated).toBe(renderProxy(names))
  })
})
