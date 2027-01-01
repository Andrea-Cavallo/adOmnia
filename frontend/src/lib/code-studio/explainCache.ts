import { safeSetItem } from '@/lib/safeLocalStorage'
import type { Explanation } from './explainPrompt'

export const EXPLAIN_CACHE_KEY = 'adomnia.codestudio.explanations'
const MAX_ENTRIES = 200

type Entry = [key: string, value: Explanation]

function isEntry(item: unknown): item is Entry {
  if (!Array.isArray(item) || typeof item[0] !== 'string') return false
  const value = item[1] as Partial<Explanation> | null | undefined
  return typeof value?.what === 'string' && (value.why === null || typeof value.why === 'string')
}

/** Dal più vecchio al più nuovo; vuoto se lo storage è illeggibile o corrotto. */
function load(): Entry[] {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(EXPLAIN_CACHE_KEY) ?? '[]')
    return Array.isArray(stored) ? stored.filter((item) => isEntry(item)) : []
  } catch {
    return []
  }
}

export function readExplanation(key: string): Explanation | null {
  return load().find(([stored]) => stored === key)?.[1] ?? null
}

export function writeExplanation(key: string, value: Explanation): void {
  const entries = load().filter(([stored]) => stored !== key)
  entries.push([key, value])
  safeSetItem(EXPLAIN_CACHE_KEY, JSON.stringify(entries.slice(-MAX_ENTRIES)))
}
