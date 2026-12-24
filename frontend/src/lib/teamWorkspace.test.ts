import { describe, expect, it } from 'vitest'
import type { Collection, Environment } from '@/lib/types'
import type { DbConnection } from '@/components/database/dbShared'
import type { BrokerConnectionProfile } from '@/lib/brokerConnections'
import { buildTeamWorkspace, mergeTeamConnections, parseTeamWorkspace } from './teamWorkspace'

const collection = { id: 'c1', name: 'Shipments API', children: [] } as unknown as Collection
const environments = [
  { id: 'e1', name: 'Staging', variables: [
    { id: 'v1', key: 'baseUrl', value: 'https://staging.example.test', enabled: true },
    { id: 'v2', key: 'apiKey', value: 'super-secret-value', enabled: true, type: 'secret' },
    { id: 'v3', key: 'token', value: 'vault:abc', enabled: true },
  ] },
  { id: 'e2', name: 'Mine', private: true, variables: [] },
] as unknown as Environment[]
const postgres = { id: 'd1', name: 'TMS Postgres', driver: 'postgres', host: 'localhost', port: 5432, database: 'tms', user: 'tms', password: 'sealed:xyz', dsn: 'sealed:dsn', ssh: { host: 'bastion', password: 'p', passphrase: 'q' }, savedInVault: true, autoConnect: true } as unknown as DbConnection
const blank = { id: 'd0', name: '', driver: 'postgres', host: '', database: '', sqlitePath: '', dsn: '' } as unknown as DbConnection
const kafka = { id: 'k1', name: 'Local Kafka', protocol: 'kafka', config: { brokers: 'localhost:29092', sasl: { username: 'u', password: 'vault:pw' } }, updatedAt: '' } as BrokerConnectionProfile

describe('team workspace', () => {
  const exported = buildTeamWorkspace({ collections: [collection], environments, databaseConnections: [postgres, blank], brokerConnections: [kafka] }, new Date('2026-12-22T00:00:00Z'))
  const file = JSON.stringify(exported)

  it('carries APIs, shareable environments and every saved connection', () => {
    expect(exported.format).toBe('adomnia-workspace')
    expect(exported.collections.map((item) => item.name)).toEqual(['Shipments API'])
    expect(exported.environments.map((item) => item.name)).toEqual(['Staging'])
    expect(exported.databaseConnections.map((item) => [item.name, item.host, item.port, item.database, item.user])).toEqual([['TMS Postgres', 'localhost', 5432, 'tms', 'tms']])
    expect(exported.brokerConnections[0].config).toMatchObject({ brokers: 'localhost:29092', sasl: { username: 'u' } })
  })

  it('never lets a credential leave the machine', () => {
    for (const leaked of ['super-secret-value', 'vault:', 'sealed:', '"p"', '"q"']) expect(file).not.toContain(leaked)
    expect(exported.environments[0].variables.find((variable) => variable.key === 'baseUrl')?.value).toBe('https://staging.example.test')
    expect(exported.databaseConnections[0]).toMatchObject({ password: '', dsn: '', savedInVault: false, autoConnect: false })
  })

  it('imports into a colleague without overwriting what they already have', () => {
    const incoming = parseTeamWorkspace(file)
    let id = 0
    const colleague = mergeTeamConnections({ databaseConnections: [], brokerConnections: [] }, incoming, () => `n${++id}`)
    expect(colleague.added).toEqual({ databases: 1, brokers: 1 })
    expect(colleague.databaseConnections[0]).toMatchObject({ id: 'n1', name: 'TMS Postgres', host: 'localhost' })
    const again = mergeTeamConnections(colleague, incoming)
    expect(again.added).toEqual({ databases: 0, brokers: 0 })
    expect(again.databaseConnections).toHaveLength(1)
  })

  it('reads older workspace files and rejects other JSON', () => {
    expect(parseTeamWorkspace(JSON.stringify({ format: 'adomnia-workspace', version: '1.0', collections: [collection] })).databaseConnections).toEqual([])
    expect(() => parseTeamWorkspace('{"info":{}}')).toThrow('Not an adOmnia workspace file')
  })

  it('blanks free-text bodies and GraphQL variables that contain secrets, keeping clean ones', () => {
    const request = (id: string, raw: string, graphqlVariables?: string) => ({
      id, type: 'request', name: id, method: 'POST', url: 'https://api.example.test/login',
      headers: [], params: [], scripts: {},
      bodies: [{ id: `${id}-b`, name: 'Body', type: 'raw', raw, lang: 'json', form: [], graphqlVariables }],
    })
    const withSecrets = {
      id: 'c2', name: 'Auth API', children: [
        request('r1', '{"password": "hunter2hunter2"}', '{"token": "ghp_abcdefghijklmnopqrstuvwxyz0123456789AB"}'),
      ],
    } as unknown as Collection
    const clean = {
      id: 'c3', name: 'Public API', children: [
        request('r2', '{"username": "mio"}', '{"limit": 10}'),
      ],
    } as unknown as Collection

    const exported = buildTeamWorkspace({ collections: [withSecrets, clean], environments: [], databaseConnections: [], brokerConnections: [] })
    const file = JSON.stringify(exported)
    expect(file).not.toContain('hunter2hunter2')
    expect(file).not.toContain('ghp_abcdefghijklmnopqrstuvwxyz0123456789AB')
    expect(file).toContain('mio')
    expect(file).toContain('limit')
  })
})
