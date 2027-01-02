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

/** Salva al massimo `max` elementi, i più nuovi. */
export function writeStoredList<T>(key: string, items: T[], max: number): void {
  safeSetItem(key, JSON.stringify(items.slice(-max)))
}
