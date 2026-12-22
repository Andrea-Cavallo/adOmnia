import { beforeEach, describe, expect, it, vi } from 'vitest'

// Storage bbolt in memoria: "il mio" adOmnia e poi quello del collega.
const disk = new Map<string, string>()
vi.mock('@/wailsjs/go/main/App', () => ({
  StorageGet: async (bucket: string, key: string) => disk.get(`${bucket}/${key}`) ?? '',
  StoragePut: async (bucket: string, key: string, value: string) => { disk.set(`${bucket}/${key}`, value) },
  StorageDelete: async (bucket: string, key: string) => { disk.delete(`${bucket}/${key}`) },
}))
vi.mock('@/lib/wailsStorage', () => ({
  safeStorageGet: async (bucket: string, key: string) => disk.get(`${bucket}/${key}`) ?? '',
  safeStoragePut: async (bucket: string, key: string, value: string) => { disk.set(`${bucket}/${key}`, value) },
}))

const { useCollectionsStore } = await import('@/stores/collections')
const { useEnvironmentsStore } = await import('@/stores/environments')
const { exportTeamWorkspaceText, importTeamWorkspaceText } = await import('./teamWorkspaceIO')
const { listAllBrokerConnectionProfiles, upsertBrokerConnectionProfile } = await import('./brokerConnections')

describe('team workspace export → import', () => {
  beforeEach(() => disk.clear())

  it('moves APIs, environments, database and Kafka connections to a colleague, without passwords', async () => {
    useCollectionsStore.getState().importCollection({ id: 'c-team', name: 'Team API', children: [] } as never)
    useEnvironmentsStore.setState({ environments: [{ id: 'e-team', name: 'Team Staging', variables: [{ id: 'v', key: 'baseUrl', value: 'http://localhost:8081', enabled: true }] }] as never, activeEnvId: null, loaded: true })
    disk.set('database/connections', JSON.stringify([{ id: 'd1', name: 'TMS Postgres', driver: 'postgres', host: 'localhost', port: 5432, database: 'tms', user: 'tms', password: 'vault:secret', dsn: '' }]))
    await upsertBrokerConnectionProfile('kafka', 'Local Kafka', { brokers: 'localhost:29092' })

    const file = await exportTeamWorkspaceText()
    expect(file).not.toContain('vault:secret')

    // Il collega: adOmnia vuoto.
    disk.clear()
    useCollectionsStore.setState({ collections: [] })
    useEnvironmentsStore.setState({ environments: [], activeEnvId: null })

    const summary = await importTeamWorkspaceText(file)
    expect(summary).toMatchObject({ databases: 1, brokers: 1 })
    expect(useCollectionsStore.getState().collections.map((item) => item.name)).toContain('Team API')
    expect(useEnvironmentsStore.getState().environments.map((item) => item.name)).toContain('Team Staging')
    expect(JSON.parse(disk.get('database/connections') ?? '[]')).toEqual([expect.objectContaining({ name: 'TMS Postgres', host: 'localhost', password: '' })])
    expect((await listAllBrokerConnectionProfiles()).map((profile) => [profile.protocol, profile.name])).toEqual([['kafka', 'Local Kafka']])
  })
})
