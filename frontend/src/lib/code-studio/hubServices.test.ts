import { describe, expect, it } from 'vitest'
import { hubServices, type HubServiceExecution } from './hubServices'

const units = [
  { root: 'C:\\work\\shop', name: '' },
  { root: 'C:\\work\\shop\\shipment-legacy', name: 'shipment-legacy' },
  { root: 'C:\\work\\shop\\tracking-service', name: 'tracking-service' },
  { root: 'C:\\work\\shop\\ops-analytics' },
]

const run = (patch: Partial<HubServiceExecution>): HubServiceExecution => ({
  sessionId: 's1', kind: 'run', status: 'running', workingDirectory: 'C:\\work\\shop\\shipment-legacy', command: 'go run .', ...patch,
})

describe('hubServices', () => {
  it('counts the live services once each, against the project units', () => {
    const result = hubServices(units, [], 's1', ['shipment-legacy', 'tracking-service', 'ops-analytics', 'ops-analytics'])
    expect(result).toEqual({ running: ['shipment-legacy', 'tracking-service', 'ops-analytics'], total: 4 })
  })

  it('adds Docker runs mapped to their unit', () => {
    const result = hubServices(units, [run({ kind: 'docker-compose', workingDirectory: 'C:\\work\\shop\\tracking-service' })], 's1', ['shipment-legacy'])
    expect(result).toEqual({ running: ['shipment-legacy', 'tracking-service'], total: 4 })
  })

  it('ignores non-Docker executions, finished runs and other sessions', () => {
    const result = hubServices(units, [
      run({ kind: 'build' }),
      run({ kind: 'run' }), // a live session decides this one
      run({ kind: 'docker-run', status: 'exited' }),
      run({ kind: 'docker-run', sessionId: 's2' }),
    ], 's1')
    expect(result).toEqual({ running: [], total: 4 })
  })

  it('names a service outside every unit by its command', () => {
    const result = hubServices([], [run({ kind: 'docker-run', workingDirectory: 'D:\\elsewhere', command: 'uvicorn main:app' })], 's1')
    expect(result).toEqual({ running: ['uvicorn'], total: 1 })
  })
})
