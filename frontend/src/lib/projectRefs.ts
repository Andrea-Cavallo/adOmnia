import type { SpaceRefs } from '@/lib/agent-space-api'
import { listAllBrokerConnectionProfiles } from '@/lib/brokerConnections'
import { savedDatabaseConnections } from '@/lib/teamWorkspaceIO'
import { useCollectionsStore } from '@/stores/collections'
import { useEnvironmentsStore } from '@/stores/environments'

export type RefKind = 'collections' | 'environments' | 'brokers' | 'databases'
export interface RefItem { id: string; name: string }
export type RefLists = Record<RefKind, RefItem[]>
export const REF_KINDS: RefKind[] = ['collections', 'environments', 'brokers', 'databases']

const item = ({ id, name }: RefItem): RefItem => ({ id, name })

/** What the project can point at: names and ids only, never a credential. */
export async function availableRefs(): Promise<RefLists> {
  const [brokers, databases] = await Promise.all([listAllBrokerConnectionProfiles(), savedDatabaseConnections()])
  return {
    collections: useCollectionsStore.getState().collections.map((entry) => item(entry)),
    environments: useEnvironmentsStore.getState().environments.map((entry) => item(entry)),
    brokers: brokers.map((entry) => item(entry)),
    databases: databases.map((entry) => item(entry)),
  }
}

export function savedRefs(refs: SpaceRefs): RefLists {
  return { collections: refs.collections ?? [], environments: refs.environments ?? [], brokers: refs.brokers ?? [], databases: refs.databases ?? [] }
}

/** The saved references that no longer exist here. */
export function missingRefs(saved: RefLists, available: RefLists): { kind: RefKind; ref: RefItem }[] {
  return REF_KINDS.flatMap((kind) => saved[kind].filter((ref) => !available[kind].some((entry) => entry.id === ref.id)).map((ref) => ({ kind, ref })))
}

export function relink(saved: RefLists, kind: RefKind, lostId: string, next: RefItem | null): RefLists {
  const kept = saved[kind].filter((entry) => entry.id !== lostId && entry.id !== next?.id)
  return { ...saved, [kind]: next ? [...kept, next] : kept }
}
