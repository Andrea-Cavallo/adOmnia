
export type JsonDiffStatus = 'added' | 'removed' | 'changed'

export interface JsonDiffRow {
  path: string
  left: string
  right: string
  status: JsonDiffStatus
}

export interface JsonDiffModel {
  rows: JsonDiffRow[]
  error: string
  equal: boolean
}

export function displayJsonValue(value: unknown): string {
  if (typeof value === 'string') return JSON.stringify(value)
  return JSON.stringify(value, null, 2) ?? String(value)
}

export function flattenJson(value: unknown, path = '$', out: Record<string, string> = {}): Record<string, string> {
  if (value === null || typeof value !== 'object') {
    out[path] = displayJsonValue(value)
    return out
  }
  if (Array.isArray(value)) {
    if (value.length === 0) out[path] = '[]'
    value.forEach((item, index) => flattenJson(item, `${path}[${index}]`, out))
    return out
  }
  const entries = Object.entries(value as Record<string, unknown>)
  if (entries.length === 0) out[path] = '{}'
  entries.forEach(([key, item]) => flattenJson(item, `${path}.${key}`, out))
  return out
}

export function buildJsonDiff(left: string, right: string): JsonDiffModel {
  if (!left.trim() || !right.trim()) return { rows: [], error: '', equal: false }
  try {
    const leftFlat = flattenJson(JSON.parse(left))
    const rightFlat = flattenJson(JSON.parse(right))
    const paths = [...new Set([...Object.keys(leftFlat), ...Object.keys(rightFlat)])].sort((a, b) => a.localeCompare(b))
    const rows = paths.reduce<JsonDiffRow[]>((acc, path) => {
      const hasLeft = Object.prototype.hasOwnProperty.call(leftFlat, path)
      const hasRight = Object.prototype.hasOwnProperty.call(rightFlat, path)
      if (!hasLeft) acc.push({ path, left: '', right: rightFlat[path], status: 'added' })
      else if (!hasRight) acc.push({ path, left: leftFlat[path], right: '', status: 'removed' })
      else if (leftFlat[path] !== rightFlat[path]) acc.push({ path, left: leftFlat[path], right: rightFlat[path], status: 'changed' })
      return acc
    }, [])
    return { rows, error: '', equal: rows.length === 0 }
  } catch (error) {
    return { rows: [], error: error instanceof Error ? error.message : 'Invalid JSON in one or both inputs', equal: false }
  }
}

export function diffCounts(rows: JsonDiffRow[]): Record<JsonDiffStatus, number> {
  return rows.reduce<Record<JsonDiffStatus, number>>((acc, row) => {
    acc[row.status] += 1
    return acc
  }, { added: 0, removed: 0, changed: 0 })
}
