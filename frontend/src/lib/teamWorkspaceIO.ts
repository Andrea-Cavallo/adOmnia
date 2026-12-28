import { CONNECTIONS_KEY, STORAGE_BUCKET, type DbConnection } from '@/components/database/dbShared'
import { listAllBrokerConnectionProfiles, upsertBrokerConnectionProfile } from '@/lib/brokerConnections'
import { safeStorageGet, safeStoragePut } from '@/lib/wailsStorage'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'
import { buildTeamWorkspace, mergeTeamConnections, parseTeamWorkspace } from '@/lib/teamWorkspace'

export async function savedDatabaseConnections(): Promise<DbConnection[]> {
  const raw = await safeStorageGet(STORAGE_BUCKET, CONNECTIONS_KEY)
  if (!raw) return []
  const parsed = JSON.parse(raw) as unknown
  return Array.isArray(parsed) ? parsed as DbConnection[] : []
}

/** Il workspace da condividere, già senza credenziali, come testo JSON pronto per il file. */
export async function exportTeamWorkspaceText(): Promise<string> {
  useCollectionsStore.getState().hydrateNow()
  const workspace = buildTeamWorkspace({
    collections: useCollectionsStore.getState().collections,
    environments: useEnvironmentsStore.getState().environments,
    databaseConnections: await savedDatabaseConnections(),
    brokerConnections: await listAllBrokerConnectionProfiles(),
  })
  return JSON.stringify(workspace, null, 2)
}

export interface TeamImportSummary { collections: number; environments: number; databases: number; brokers: number }

/** Aggiunge al locale quello che il file porta; niente viene sovrascritto (i doppioni prendono un nome nuovo o restano i propri). */
export async function importTeamWorkspaceText(text: string): Promise<TeamImportSummary> {
  const workspace = parseTeamWorkspace(text)
  const collections = useCollectionsStore.getState()
  for (const imported of workspace.collections) {
    const duplicate = collections.collections.some((collection) => collection.name === imported.name)
    collections.importCollection(duplicate ? { ...imported, id: `${imported.id}-${Date.now()}`, name: `${imported.name} (shared)` } : imported)
  }
  if (workspace.environments.length) {
    useEnvironmentsStore.setState((state) => {
      const names = new Set(state.environments.map((environment) => environment.name))
      const added = workspace.environments.map((environment) => names.has(environment.name)
        ? { ...environment, id: `${environment.id}-${Date.now()}`, name: `${environment.name} (shared)` }
        : environment)
      return { environments: [...state.environments, ...added], activeEnvId: state.activeEnvId ?? added[0]?.id ?? null, loaded: true }
    })
    useEnvironmentsStore.getState().save()
  }
  const merged = mergeTeamConnections(
    { databaseConnections: await savedDatabaseConnections(), brokerConnections: await listAllBrokerConnectionProfiles() },
    workspace,
  )
  if (merged.added.databases) await safeStoragePut(STORAGE_BUCKET, CONNECTIONS_KEY, JSON.stringify(merged.databaseConnections))
  const existing = new Set((await listAllBrokerConnectionProfiles()).map((profile) => profile.id))
  for (const profile of merged.brokerConnections.filter((item) => !existing.has(item.id))) {
    // oxlint-disable-next-line eslint/no-await-in-loop -- the broker store serialises its writes anyway
    await upsertBrokerConnectionProfile(profile.protocol, profile.name, profile.config)
  }
  return { collections: workspace.collections.length, environments: workspace.environments.length, databases: merged.added.databases, brokers: merged.added.brokers }
}
