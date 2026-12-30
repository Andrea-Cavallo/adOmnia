import { UpdateDetachedRequestSnapshot } from '@/wailsjs/go/main/App'
import { useCollectionsStore } from '@/stores/collections'
import { useTabsStore } from '@/stores/tabs'

/**
 * Renames a request (or folder) everywhere it is shown: the collection tree, every tab open on it
 * and the detached windows. Only the name changes: unsaved edits of a tab stay unsaved.
 */
export function renameRequest(id: string, name: string, collectionId?: string): void {
  if (collectionId) useCollectionsStore.getState().renameNode(collectionId, id, name)
  useTabsStore.getState().renameRequestTabs(id, name)

  // A detached window keeps its own copy of the tab and would publish the old name back.
  const { tabs, detachedTabIds, getViewState } = useTabsStore.getState()
  for (const tab of tabs) {
    if (tab.request.id !== id || !detachedTabIds[tab.id]) continue
    UpdateDetachedRequestSnapshot(tab.id, JSON.stringify({ tab, viewState: getViewState(tab.id) }))
      .catch((error: unknown) => console.error('Could not rename the detached request window', error))
  }
}
