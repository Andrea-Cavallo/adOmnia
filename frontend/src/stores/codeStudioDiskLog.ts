/** Quando i file di un progetto sono cambiati sul disco. Serve per quelli chiusi: di uno aperto conta il testo dell'editor. */
import { create } from 'zustand'
import type { GoIDEFilesChanged } from '@/lib/code-studio/codeStudioDiskChanges'

/** all: quando è cambiato "tutto", perché i percorsi erano troppi per elencarli. */
/** last: l'ultimo momento usato; il prossimo viene sempre dopo. */
interface DiskLog { last: number; all: number; paths: ReadonlyMap<string, number> }

const MODIFIED = 2
const MAX_PATHS = 5000
/** La notizia arriva dopo la modifica: il backend aspetta la fine di una raffica. */
const NEWS_DELAY_MS = 200

export const useDiskLog = create<Readonly<Record<string, DiskLog | undefined>>>(() => ({}))

export function logDiskChanges(sessionId: string, { changes, overflow }: GoIDEFilesChanged): void {
  const before = useDiskLog.getState()[sessionId]
  const at = Math.max(Date.now() - NEWS_DELAY_MS, (before?.last ?? 0) + 1)
  const paths = new Map(before?.paths)
  for (const { relativePath } of changes) paths.set(relativePath, at)
  // Di una cartella modificata dicono già i suoi file; una eliminata o ricreata porta con sé tutto il contenuto.
  for (const { relativePath, kind } of changes) if (kind !== MODIFIED) paths.set(`${relativePath}/`, at)
  useDiskLog.setState({ [sessionId]: overflow || paths.size > MAX_PATHS ? { last: at, all: at, paths: new Map() } : { last: at, all: before?.all ?? 0, paths } })
}

/** L'ultima volta che il file, o una cartella che lo contiene, è cambiato; 0 se non è mai successo. */
export function changedOnDiskAt(sessionId: string, path: string, log = useDiskLog.getState()[sessionId]): number {
  if (!log) return 0
  const folders = path.split('/').map((_, index, parts) => `${parts.slice(0, index).join('/')}/`).slice(1)
  return Math.max(log.all, ...[path, ...folders].map((item) => log.paths.get(item) ?? 0))
}

/** Un file cambiato dopo since tra quelli che contano; '' se è cambiato tutto, null se nessuno. */
export function changedOnDiskSince(sessionId: string, since: number, counts: (path: string) => boolean): string | null {
  const log = useDiskLog.getState()[sessionId]
  if (!log) return null
  return log.all > since ? '' : [...log.paths].find(([path, at]) => at > since && counts(path))?.[0] ?? null
}
