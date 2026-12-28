import { describe, expect, it, vi } from 'vitest'

vi.mock('@wailsio/runtime', () => ({ Events: { On: vi.fn(() => () => {}) } }))
vi.mock('@/lib/brokerConnections', () => ({ saveLastBrokerConnection: vi.fn(), upsertBrokerConnectionProfile: vi.fn() }))

import { Events } from '@wailsio/runtime'
import { startAgentAppSync, mergeByIdOrName } from './agentAppSync'

describe('mergeByIdOrName', () => {
  const a = { id: 'a', name: 'Alpha', v: 1 }
  const b = { id: 'b', name: 'Beta', v: 1 }

  it('replaces by id or by name and keeps the others in place', () => {
    const merged = mergeByIdOrName([a, b], [{ id: 'x', name: 'Beta', v: 2 }, { id: 'a', name: 'Renamed', v: 2 }])
    expect(merged).toEqual([{ id: 'a', name: 'Renamed', v: 2 }, { id: 'x', name: 'Beta', v: 2 }])
  })

  it('appends what is new and uses each incoming item once', () => {
    const fresh = { id: 'c', name: 'Gamma', v: 1 }
    expect(mergeByIdOrName([a], [fresh])).toEqual([a, fresh])
    expect(mergeByIdOrName([a, { id: 'a2', name: 'Alpha', v: 0 }], [{ id: 'n', name: 'Alpha', v: 9 }]))
      .toEqual([{ id: 'n', name: 'Alpha', v: 9 }, { id: 'a2', name: 'Alpha', v: 0 }])
  })
})

describe('startAgentAppSync', () => {
  it('a detached window follows only the events of its own module', () => {
    vi.mocked(Events.On).mockClear()
    startAgentAppSync('broker')
    expect(vi.mocked(Events.On).mock.calls.map(([name]) => name)).toEqual(['broker:agent-draft'])
  })
})
