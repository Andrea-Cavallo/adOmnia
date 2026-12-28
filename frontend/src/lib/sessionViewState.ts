import { useCallback } from 'react'
import { create } from 'zustand'

/** Filters of the modules that a named Agent Workspace session saves and restores. Never put a secret here. */
const useViewValues = create<{ values: Record<string, unknown> }>(() => ({ values: {} }))

/** useState whose value belongs to the open session: `key` is "module.field". */
export function useSessionViewState<T>(key: string, initial: T): [T, (value: T | ((current: T) => T)) => void] {
  const value = useViewValues((state) => (key in state.values ? state.values[key] as T : initial))
  const set = useCallback((next: T | ((current: T) => T)) => {
    useViewValues.setState(({ values }) => {
      const current = key in values ? values[key] as T : initial
      return { values: { ...values, [key]: typeof next === 'function' ? (next as (current: T) => T)(current) : next } }
    })
  // Only the first initial value counts, as for useState.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
  return [value, set]
}

export const exportSessionView = (): Record<string, unknown> => useViewValues.getState().values
export const importSessionView = (values: Record<string, unknown>): void => useViewValues.setState({ values })
