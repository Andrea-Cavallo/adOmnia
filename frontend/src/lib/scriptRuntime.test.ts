import { describe, expect, it, vi } from 'vitest'

vi.mock('@/stores/environments', () => ({
  useEnvironmentsStore: {
    getState: () => ({
      activeEnvId: 'e1',
      environments: [{
        id: 'e1',
        name: 'Local',
        variables: [
          { id: 'v1', key: 'baseUrl', value: 'https://api.example.test', enabled: true },
          { id: 'v2', key: 'apiToken', value: 'secret-token-value', enabled: true, type: 'secret' },
          { id: 'v3', key: 'disabledSecret', value: 'x', enabled: false, type: 'secret' },
        ],
      }],
    }),
  },
}))

import { activeSecretVarKeys, workerSource } from './scriptRuntime'

const BLOCKED_GLOBALS = ['fetch', 'WebSocket', 'importScripts', 'XMLHttpRequest', 'EventSource']

interface WorkerResult {
  phase: string
  passed: boolean
  tests: { name: string; passed: boolean; error?: string }[]
  logs: string[]
  mutations: Record<string, string | null>
  error?: string
}

/** Runs the worker source against a fake `self`, restoring any global it overrides. */
async function runInWorker(data: Record<string, unknown>): Promise<WorkerResult> {
  const saved = new Map(BLOCKED_GLOBALS.map((name) => [name, Object.getOwnPropertyDescriptor(globalThis, name)]))
  const messages: unknown[] = []
  const self = { postMessage: (message: unknown) => messages.push(message) }
  try {
    new Function('self', workerSource())(self)
    await (self as unknown as { onmessage: (event: { data: unknown }) => Promise<void> }).onmessage({ data })
  } finally {
    for (const [name, descriptor] of saved) {
      if (descriptor) Object.defineProperty(globalThis, name, descriptor)
      else delete (globalThis as Record<string, unknown>)[name]
    }
  }
  return messages[0] as WorkerResult
}

const baseData = {
  phase: 'pre',
  vars: { baseUrl: 'https://api.example.test', apiToken: 'secret-token-value' },
  secretKeys: ['apiToken'],
  request: { id: 'r1', name: 'Req', method: 'GET', url: 'https://api.example.test', headers: {}, body: '' },
}

describe('activeSecretVarKeys', () => {
  it('lists only the enabled secret-typed variables of the active environment', () => {
    expect(activeSecretVarKeys()).toEqual(['apiToken'])
  })
})

describe('script sandbox', () => {
  it('keeps secret-typed variables out of pm.environment', async () => {
    const result = await runInWorker({
      ...baseData,
      code: [
        "pm.test('secret hidden', () => {",
        "  pm.expect(pm.environment.get('apiToken')).to.equal(undefined)",
        "  pm.expect(pm.environment.get('baseUrl')).to.equal('https://api.example.test')",
        '})',
        'console.log(JSON.stringify(pm.environment.toObject()))',
      ].join('\n'),
    })
    expect(result.passed).toBe(true)
    expect(JSON.stringify(result)).not.toContain('secret-token-value')
  })

  it('exposes no network or dynamic-import globals to the script', async () => {
    const result = await runInWorker({
      ...baseData,
      code: [
        "pm.test('no network globals', () => {",
        "  pm.expect(typeof fetch).to.equal('undefined')",
        "  pm.expect(typeof WebSocket).to.equal('undefined')",
        "  pm.expect(typeof importScripts).to.equal('undefined')",
        "  pm.expect(typeof XMLHttpRequest).to.equal('undefined')",
        '})',
      ].join('\n'),
    })
    expect(result.passed).toBe(true)

    const escaped = await runInWorker({ ...baseData, code: "await fetch('https://evil.example')" })
    expect(escaped.passed).toBe(false)
    expect(escaped.error).toBeTruthy()
  })
})
