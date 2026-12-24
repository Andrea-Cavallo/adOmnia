import type { GoIDEDocumentDiskState } from '@/lib/code-studio-api'
import type { GoIDEEditorDocument } from '@/stores/codeStudioTypes'

export const SAVE_UNCONFIRMED = 'The connection was lost while saving. After you reconnect, the file on the server is compared before anything is sent again.'
export const SAVE_NOT_DELIVERED = 'The last save did not reach the disk: the file there is unchanged. Save again to send your version.'

/**
 * Folds a disk check into an open document. A save whose answer was lost is settled by comparing
 * contents: the disk already holds it (nothing to resend), the disk is unchanged (offer to save
 * again) or it holds something else (a normal conflict). The buffer is never touched here.
 */
export function applyDiskState(item: GoIDEEditorDocument, checkedToken: string, disk: GoIDEDocumentDiskState, keepError = false): GoIDEEditorDocument {
  if (item.diskToken !== checkedToken) return item // saved or reloaded while the check was in flight
  if (!disk.changed) {
    if (item.unconfirmedSave === undefined) return item
    return { ...item, unconfirmedSave: undefined, saveError: keepError ? item.saveError : SAVE_NOT_DELIVERED }
  }
  const content = disk.content ?? ''
  if (content === item.unconfirmedSave || content === item.buffer) {
    return { ...item, content, savedContent: content, dirty: item.buffer !== content, diskToken: disk.diskToken, modifiedAt: disk.modifiedAt, externalState: null, unconfirmedSave: undefined, saveError: null }
  }
  return { ...item, externalState: disk, unconfirmedSave: undefined }
}
