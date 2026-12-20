import type { GoIDEEditorDocument, GoIDESplit } from './codeStudioTypes'

/** Toglie un documento dal gruppo dello split: se era l'ultimo lo split si chiude. */
/** Split dell'editor nella forma salvata: percorsi al posto degli ID di documento, che cambiano a ogni avvio. */
export function splitViewFor(split: GoIDESplit | null | undefined, documents: GoIDEEditorDocument[]) {
  const pathOf = (id: string) => documents.find((item) => item.document.id === id && !item.document.external)?.document.relativePath
  const activePath = split ? pathOf(split.documentId) : undefined
  if (!split || !activePath) return undefined
  return { orientation: split.orientation, activePath, paths: split.tabs.flatMap((id) => pathOf(id) ?? []) }
}

export function splitFromView(view: { orientation: string; activePath: string; paths?: string[] } | null | undefined, documents: GoIDEEditorDocument[]): GoIDESplit | null {
  if (!view || (view.orientation !== 'right' && view.orientation !== 'down')) return null
  const idOf = (path: string) => documents.find((item) => item.document.relativePath === path)?.document.id
  const documentId = idOf(view.activePath)
  if (!documentId) return null
  const tabs = (view.paths ?? []).flatMap((path) => idOf(path) ?? [])
  return { orientation: view.orientation, documentId, tabs: tabs.includes(documentId) ? tabs : [documentId, ...tabs] }
}

export function removeFromSplit(split: GoIDESplit | null | undefined, documentId: string): GoIDESplit | null {
  if (!split) return null
  const tabs = split.tabs.filter((id) => id !== documentId)
  if (tabs.length === 0) return null
  if (split.documentId !== documentId) return { ...split, tabs }
  const index = split.tabs.indexOf(documentId)
  return { ...split, tabs, documentId: tabs[Math.min(index, tabs.length - 1)] }
}
