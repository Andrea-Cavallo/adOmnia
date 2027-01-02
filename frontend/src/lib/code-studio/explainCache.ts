import type { Explanation } from './explainPrompt'
import { readStoredList, writeStoredList } from './storedList'

export const EXPLAIN_CACHE_KEY = 'adomnia.codestudio.explanations'
const MAX_ENTRIES = 200

type Entry = [key: string, value: Explanation]

function isEntry(item: unknown): item is Entry {
  if (!Array.isArray(item) || typeof item[0] !== 'string') return false
  const value = item[1] as Partial<Explanation> | null | undefined
  return typeof value?.what === 'string' && (value.why === null || typeof value.why === 'string')
}

const load = (): Entry[] => readStoredList(EXPLAIN_CACHE_KEY, isEntry)

export function readExplanation(key: string): Explanation | null {
  return load().find(([stored]) => stored === key)?.[1] ?? null
}

export function writeExplanation(key: string, value: Explanation): void {
  const entries = load().filter(([stored]) => stored !== key)
  entries.push([key, value])
  writeStoredList(EXPLAIN_CACHE_KEY, entries, MAX_ENTRIES)
}
