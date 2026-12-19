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
  it('counts running Run/Debug executions once per unit, against the project units', () => {
    const result = hubServices(units, [
      run({}),
      run({ kind: 'debug' }), // same unit debugged: still one service
      run({ workingDirectory: 'c:/work/shop/tracking-service/target', command: 'java -jar app.jar' }),
      run({ workingDirectory: 'C:\\work\\shop\\ops-analytics', kind: 'debug', command: 'python main.py' }),
    ], 's1')
    expect(result).toEqual({ running: ['shipment-legacy', 'tracking-service', 'ops-analytics'], total: 4 })
  })

  it('ignores builds, tests, finished runs and other sessions', () => {
    const result = hubServices(units, [
      run({ kind: 'build' }),
      run({ kind: 'test' }),
      run({ status: 'exited' }),
      run({ sessionId: 's2' }),
    ], 's1')
    expect(result).toEqual({ running: [], total: 4 })
  })

  it('names a service outside every unit by its command', () => {
    const result = hubServices([], [run({ workingDirectory: 'D:\\elsewhere', command: 'uvicorn main:app' })], 's1')
    expect(result).toEqual({ running: ['uvicorn'], total: 1 })
  })
})
