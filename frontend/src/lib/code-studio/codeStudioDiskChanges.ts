/** Payload dell'evento `files.changed` (codeStudio.FilesChanged). */
export interface GoIDEDiskChange {
  path: string
  relativePath: string
  /** 1 creato, 2 modificato, 3 eliminato (come workspace/didChangeWatchedFiles). */
  kind: 1 | 2 | 3
}

export interface GoIDEFilesChanged {
  changes: GoIDEDiskChange[]
  overflow: boolean
  limited: boolean
}

const CREATED = 1
const DELETED = 3
const MODIFIED = 2

function parentOf(relativePath: string): string {
  const slash = relativePath.lastIndexOf('/')
  return slash < 0 ? '' : relativePath.slice(0, slash)
}

/** Documenti aperti da ricontrollare: quelli toccati, o tutti in caso di overflow. */
export function documentsToCheck<T extends { relativePath: string }>(documents: T[], batch: GoIDEFilesChanged): T[] {
  if (batch.overflow) return documents
  const touched = new Set(batch.changes.map((change) => change.relativePath))
  return documents.filter((document) => touched.has(document.relativePath))
}

/** Cartelle già caricate nell'albero da rileggere: solo creazioni ed eliminazioni cambiano un elenco. */
export function directoriesToRefresh(loaded: string[], batch: GoIDEFilesChanged): string[] {
  if (batch.overflow) return loaded
  const parents = new Set(batch.changes.filter((change) => change.kind !== MODIFIED).map((change) => parentOf(change.relativePath)))
  return loaded.filter((directory) => parents.has(directory))
}

/** Oltre questo numero di percorsi conviene rileggere tutto ciò che è caricato. */
const MAX_MERGED_CHANGES = 500

/** Unisce due lotti: per ogni percorso vale l'ultima notizia, e un file ricreato resta una creazione. */
export function mergeBatches(first: GoIDEFilesChanged, second: GoIDEFilesChanged): GoIDEFilesChanged {
  const byPath = new Map(first.changes.map((change) => [change.relativePath, change]))
  for (const change of second.changes) {
    const earlier = byPath.get(change.relativePath)
    byPath.set(change.relativePath, earlier && earlier.kind !== MODIFIED && change.kind === MODIFIED ? { ...change, kind: CREATED } : change)
  }
  const overflow = first.overflow || second.overflow || byPath.size > MAX_MERGED_CHANGES
  return { changes: [...byPath.values()], overflow, limited: first.limited || second.limited }
}

/** Toglie dalla cache le cartelle eliminate o ricreate, con ciò che contengono: il loro elenco non vale più. */
export function forgetReplacedDirectories<T>(directories: Record<string, T>, batch: GoIDEFilesChanged): Record<string, T> {
  const replaced = new Set(batch.changes.filter((change) => change.kind !== MODIFIED).map((change) => change.relativePath))
  const stale = (directory: string): boolean => directory !== '' && (replaced.has(directory) || stale(parentOf(directory)))
  const kept = Object.entries(directories).filter(([directory]) => !stale(directory))
  return kept.length === Object.keys(directories).length ? directories : Object.fromEntries(kept)
}

/** Vero se un documento aperto è stato eliminato su disco. */
export function wasDeleted(relativePath: string, batch: GoIDEFilesChanged): boolean {
  return batch.changes.some((change) => change.relativePath === relativePath && change.kind === DELETED)
}
