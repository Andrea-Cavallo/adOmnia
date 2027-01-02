import { safeSetItem } from '@/lib/safeLocalStorage'

/** Lista in localStorage, dal più vecchio al più nuovo; vuota se lo storage è illeggibile o corrotto. */
export function readStoredList<T>(key: string, isItem: (item: unknown) => item is T): T[] {
  try {
    const stored: unknown = JSON.parse(localStorage.getItem(key) ?? '[]')
    return Array.isArray(stored) ? stored.filter((item) => isItem(item)) : []
  } catch {
    return []
  }
}

/** Salva al massimo `max` elementi, i più nuovi; false se lo storage non li ha presi, per esempio perché è pieno. */
export function writeStoredList<T>(key: string, items: T[], max: number): boolean {
  const text = JSON.stringify(items.slice(-max))
  safeSetItem(key, text)
  try {
    return localStorage.getItem(key) === text
  } catch {
    return false
  }
}
