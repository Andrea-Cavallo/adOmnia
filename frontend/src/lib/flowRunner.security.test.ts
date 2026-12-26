import { describe, expect, it } from 'vitest'
import { DEFAULT_FLOW_SETTINGS, type FlowGraphDefinition } from './flowStorage'
import { runApiFlow } from './flowRunner'
import { blankRequest, type ResponseData } from './types'

function response(status: number, body: string): ResponseData {
  return { status, statusText: String(status), headers: {}, body, contentType: 'application/json', ms: 1, size: body.length }
}

async function extract(path: string) {
  const request = { ...blankRequest('GET', 'login'), name: 'login', url: 'https://api.local/login' }
  const graph: FlowGraphDefinition = {
    settings: DEFAULT_FLOW_SETTINGS,
    nodes: [{
      id: 'a',
      type: 'request',
      label: 'Login',
      x: 0,
      y: 0,
      config: { request, extractions: [{ id: 'token', name: 'token', source: 'body', path }] },
    }],
    edges: [],
  }
  const result = await runApiFlow(graph, {
    initialVars: {},
    execute: async (_request, vars) => ({
      response: response(200, '{"access_token":"abc"}'),
      vars,
      mutations: {},
      scriptRuns: [],
    }),
  })
  return result.vars
}

describe('flow runner path security regressions', () => {
  it('reads a valid quoted key and ignores a malformed quoted key without throwing', async () => {
    await expect(extract('["access_token"]')).resolves.toMatchObject({ token: 'abc' })
    await expect(extract('["\\x"]')).resolves.not.toHaveProperty('token')
  })
})
