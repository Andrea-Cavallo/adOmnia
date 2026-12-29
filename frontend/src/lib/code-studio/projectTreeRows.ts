import type { GoIDEFileEntry } from '@/lib/code-studio-api'

/** Una riga dell'albero. Le cartelle con un'unica sottocartella formano una riga sola: entry è la prima, target l'ultima. */
export interface ProjectTreeRow {
  entry: GoIDEFileEntry
  target: GoIDEFileEntry
  name: string
  depth: number
  open: boolean
  /** Cartelle aperte che contengono la riga, dalla più esterna: una guida verticale ciascuna. */
  parents: readonly string[]
}

const MAX_COMPACT_FOLDERS = 12

function compact(entry: GoIDEFileEntry, directories: Record<string, GoIDEFileEntry[]>): Pick<ProjectTreeRow, 'target' | 'name'> {
  let target = entry
  let name = entry.name
  for (let guard = 0; entry.directory && guard < MAX_COMPACT_FOLDERS; guard++) {
    const children = directories[target.relativePath]
    if (children?.length !== 1 || !children[0].directory) break
    target = children[0]
    name += `/${target.name}`
  }
  return { target, name }
}

/** Le righe dei soli rami aperti, nell'ordine in cui si vedono, e le cartelle aperte ancora da leggere. */
export function projectTreeRows(directories: Record<string, GoIDEFileEntry[]>, expanded: ReadonlySet<string>): { rows: ProjectTreeRow[]; missing: string[] } {
  const rows: ProjectTreeRow[] = []
  const missing: string[] = []
  const add = (entries: GoIDEFileEntry[], depth: number, parents: readonly string[]): void => {
    for (const entry of entries) {
      const { target, name } = compact(entry, directories)
      const open = entry.directory && expanded.has(entry.relativePath)
      rows.push({ entry, target, name, depth, open, parents })
      if (!open) continue
      const children = directories[target.relativePath]
      if (children) add(children, depth + 1, [...parents, entry.relativePath])
      else missing.push(target.relativePath)
    }
  }
  add(directories[''] ?? [], 2, [])
  return { rows, missing }
}

/** Cartelle che contengono il percorso, dalla più esterna; con `itself` anche il percorso. */
export function ancestorsOf(relativePath: string, itself = false): string[] {
  const segments = relativePath.split('/')
  return segments.slice(0, itself ? undefined : -1).map((_, index) => segments.slice(0, index + 1).join('/'))
}

export function rowIndexOf(rows: ProjectTreeRow[], relativePath: string | null): number {
  if (!relativePath) return -1
  return rows.findIndex((row) => row.entry.relativePath === relativePath || row.target.relativePath === relativePath)
}
