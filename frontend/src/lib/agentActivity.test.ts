import { expect, it, vi } from 'vitest'
import type { Activity } from '@/lib/agent-space-api'

const route = vi.hoisted(() => ({ routeToModule: vi.fn(), showModule: vi.fn() }))
vi.mock('@/lib/moduleRouting', () => route)
import { describeActivity, isDisconnected, mergeActivity } from './agentActivity'

const activity = (tool: string, args: object, result: object | string = '', phase = 'finished'): Activity => ({
  id: tool, sessionId: 's', projectId: 'p', agentId: 'a', agentName: 'Kafka', workspace: 'C:\\pay', tool, phase, arguments: args as Record<string, unknown>,
  result: typeof result === 'string' ? result : JSON.stringify(result), startedAt: '2026-12-28T10:00:00Z', receivedAt: '2026-12-28T10:00:01Z', durationMs: 5,
})

it('opens the exact file and line of a change', () => {
  const detail = describeActivity(activity('workspace_write_file', { path: 'main.go' }, { path: 'main.go', changes: '--- on disk\n+++ your version\n@@ line 7 @@\n-a\n+b\n' }))
  expect(detail.text).toContain('+b')
  detail.open?.()
  expect(route.routeToModule).toHaveBeenLastCalledWith('codestudio', { kind: 'open-location', file: 'C:\\pay/main.go', line: 7 })
})

it('shows a sent request without sending it again, always in the same tab', () => {
  const detail = describeActivity(activity('collection_run', {}, { results: [{ name: 'Pay', method: 'POST', url: 'http://x/payments', status: 504, durationMs: 30 }] }))
  expect(detail.title).toBe('POST http://x/payments')
  expect(detail.facts.map((fact) => fact.value)).toEqual(['POST', 'http://x/payments', '504', '30 ms'])
  detail.open?.()
  expect(route.routeToModule.mock.lastCall?.[1]).toMatchObject({ kind: 'open-request', request: { id: 'agent-POST-http://x/payments', url: 'http://x/payments' } })
})

it('names cluster, topic, partition and offset, and limits database rows', () => {
  expect(describeActivity(activity('kafka_browse', { brokers: ['k:9092'], topic: 'payments' }, { messages: [{ partition: 2, offset: 41, key: 'c1', value: 'v' }] })).facts.map((fact) => fact.value)).toEqual(['k:9092', 'payments', '2', '41', 'c1'])
  const rows = Array.from({ length: 80 }, (_, id) => ({ id }))
  const detail = describeActivity(activity('ide_database_query', { connectionId: 'db1', query: 'SELECT id FROM payments' }, { columns: ['id'], rows }))
  expect([detail.table?.rows.length, detail.table?.total]).toEqual([50, 80])
})

it('updates an operation in place and tells when the server is gone', () => {
  const started = activity('kafka_browse', {}, '', 'started')
  const list = mergeActivity([started], { ...started, phase: 'finished' })
  expect(list).toHaveLength(1)
  expect(isDisconnected([...list, { ...activity('', {}, '', 'disconnected'), id: 'end' }])).toBe(true)
})

it('does not reopen a finished operation when its start arrives late', () => {
  const operation = (phase: string) => ({ id: 'a-1', tool: 'x', phase }) as unknown as Activity
  expect(mergeActivity([operation('finished')], operation('started'))[0].phase).toBe('finished')
  expect(mergeActivity([operation('started')], operation('finished'))[0].phase).toBe('finished')
})
