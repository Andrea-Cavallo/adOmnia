import { expect, it, vi } from 'vitest'

vi.mock('@/lib/teamWorkspaceIO', () => ({ savedDatabaseConnections: () => Promise.resolve([]) }))
import { missingRefs, relink, type RefLists } from './projectRefs'

const none: RefLists = { collections: [], environments: [], brokers: [], databases: [] }

it('finds a lost connection and relinks it without touching the rest', () => {
  const saved = { ...none, brokers: [{ id: 'old', name: 'Kafka test' }], databases: [{ id: 'db', name: 'Payments' }] }
  const available = { ...none, brokers: [{ id: 'new', name: 'Kafka test' }], databases: [{ id: 'db', name: 'Payments' }] }
  expect(missingRefs(saved, available)).toEqual([{ kind: 'brokers', ref: { id: 'old', name: 'Kafka test' } }])
  const fixed = relink(saved, 'brokers', 'old', available.brokers[0])
  expect(missingRefs(fixed, available)).toEqual([])
  expect(fixed.databases).toEqual(saved.databases)
})
