import { expect, it } from 'vitest'
import type { GoIDEProfileReport } from '@/lib/code-studio-api'
import type { LiveSession } from '@/lib/devsession-api'
import { cpuSummary, probePprof, sameDestination, targetSession } from './LoadProfile'

const session = { id: 'a', goSessionId: 'project', state: 'running', port: 8080 } as LiveSession
const url = 'http://localhost:8080/orders'

it('requires a single running local session and rechecks the prepared destination', () => {
  expect(targetSession(url, [session])).toBe(session)
  expect(targetSession(url, [session, session])).toBeUndefined()
  expect(targetSession(url, [{ ...session, state: 'stopped' }])).toBeUndefined()
  for (const final of ['http://localhost:8081', 'http://localhost.example:8080', 'http://localhost:8080@remote:8080']) {
    expect(sameDestination(session, targetSession(final, [session]), final, [])).toBe(false)
  }
  expect(sameDestination(session, session, url, [{ host: 'localhost', enabled: true, ip: '192.0.2.1' }])).toBe(false)
})

it('ranks project lines by self CPU and keeps library samples in the denominator', () => {
  const report = {
    sampleTypes: [{ name: 'samples' }, { name: 'cpu' }], totals: [10, 100],
    topFlat: [{ function: { name: 'encoding/json.Marshal' }, flat: [5, 50] }],
    lines: [{ value: [5, 50] }, { relative: 'a.go', line: 2, value: [4, 20] }, { relative: 'b.go', line: 3, value: [1, 30] }],
  } as GoIDEProfileReport
  const summary = cpuSummary(report)!
  expect(summary.lines.map(l => l.relative)).toEqual(['b.go', 'a.go'])
  expect(summary.percent(summary.lines[0].value)).toBe('30.0%')
  expect(summary.hint).toContain('JSON')
  expect(cpuSummary({ ...report, totals: [0, 0] })).toBeUndefined()
})

it('offers the CPU profile only when the service answers /debug/pprof/', async () => {
  const seen: string[] = []
  expect(await probePprof(9101, async (u: string) => { seen.push(u); return 404 })).toBe(false)
  expect(await probePprof(9101, async () => 200)).toBe(true) // a "no" is not cached
  expect(await probePprof(9101, async () => 404)).toBe(true) // a "yes" is
  expect(await probePprof(9102, async () => { throw new Error('refused') })).toBe(false)
  expect(seen).toEqual(['http://127.0.0.1:9101/debug/pprof/'])
})
