/**
 * Percorso di un file dentro il progetto, dalla sua radice; null se è fuori. Si parte da quello assoluto: il
 * relativePath del language server è relativo alla sua unità, che può essere una sottocartella, mentre le
 * regole AI valgono dalla radice del progetto.
 */
export function projectRelativePath(projectRoot: string, absolutePath: string): string | null {
  const windows = /^[A-Za-z]:/.test(projectRoot)
  const slashes = (path: string) => (windows ? path.replace(/\\/g, '/') : path)
  const folder = `${slashes(projectRoot).replace(/\/+$/, '')}/`
  const path = slashes(absolutePath)
  const inside = windows ? path.toLowerCase().startsWith(folder.toLowerCase()) : path.startsWith(folder)
  return inside && path.length > folder.length ? path.slice(folder.length) : null
}
