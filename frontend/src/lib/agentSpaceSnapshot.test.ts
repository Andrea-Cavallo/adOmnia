import { describe, expect, it } from 'vitest'
import { refillSecrets } from './agentSpaceSnapshot'
import { agentStatus } from '@/components/agents/agentStatus'

describe('agent workspace session', () => {
  it('takes masked values only from the same field of the same request', () => {
    const saved = { url: 'http://a', headers: [{ key: 'Authorization', value: '***REDACTED***' }, { key: 'X-Key', value: '***REDACTED***' }] }
    const live = { url: 'http://b', headers: [{ key: 'Authorization', value: 'Bearer 1' }, { key: 'Other', value: 'nope' }] }
    expect(refillSecrets(saved, live)).toEqual({ url: 'http://a', headers: [{ key: 'Authorization', value: 'Bearer 1' }, { key: 'X-Key', value: '' }] })
  })

  it('tells the agent states apart', () => {
    const base = { live: true, exitCode: null, stopped: false, quietMs: 0, screen: '' }
    expect(agentStatus({ ...base, live: false })).toBe('ready')
    expect(agentStatus({ ...base, live: false, stopped: true })).toBe('interrupted')
    expect(agentStatus({ ...base, exitCode: 0 })).toBe('completed')
    expect(agentStatus({ ...base, exitCode: 2 })).toBe('error')
    expect(agentStatus(base)).toBe('running')
    expect(agentStatus({ ...base, quietMs: 9000 })).toBe('ready')
    expect(agentStatus({ ...base, quietMs: 9000, screen: 'Do you want to proceed?\n 1. Yes\n 2. No' })).toBe('waiting')
  })
})
