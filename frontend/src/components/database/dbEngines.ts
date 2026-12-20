import { useEffect, useState } from 'react'
import { serverUrl, sidecarFetch } from '@/lib/useServerPort'
import type { DbDriver } from './dbShared'

/** What one engine supports, as `internal/database/engine.go` declares it. */
export interface DbEngineCapabilities {
  queryLanguage: 'sql' | 'cql' | 'mongodb-json' | 'redis-json' | 'elasticsearch-json'
  explain: boolean
  analyze: boolean
  transactions: boolean
  readOnlyTransactions: boolean
  schemas: boolean
  pooling: boolean
  cancel: boolean
}

export interface DbEngine {
  id: DbDriver
  label: string
  kind: 'sql' | 'document' | 'key-value' | 'search' | 'wide-column'
  available: boolean
  note?: string
  capabilities: DbEngineCapabilities
}

/** Engine registry from the backend, keyed by driver id; empty until the sidecar answers. */
export function useDbEngines(port: number | null): Partial<Record<DbDriver, DbEngine>> {
  const [engines, setEngines] = useState<Partial<Record<DbDriver, DbEngine>>>({})
  useEffect(() => {
    const url = serverUrl(port, '/database/engines')
    if (!url) return
    let alive = true
    sidecarFetch(url)
      .then((res) => (res.ok ? res.json() as Promise<DbEngine[]> : []))
      .then((list) => { if (alive) setEngines(Object.fromEntries(list.map((e) => [e.id, e]))) })
      .catch(() => undefined) // ponytail: the console falls back to its built-in driver checks
    return () => { alive = false }
  }, [port])
  return engines
}
