import type { SchemaColumn, SchemaItem } from './dbShared'

export interface CachedSchema {
  items: SchemaItem[]
  columns: Record<string, SchemaColumn[]>
}

const SCHEMA_TTL_MS = 5 * 60_000

/** Catalogs already read, per connection, schema and environment variables. Memory only. */
export function createSchemaCache(ttlMs = SCHEMA_TTL_MS, now: () => number = Date.now) {
  const entries = new Map<string, { connectionId: string; expires: number; schema: CachedSchema }>()
  const generations = new Map<string, number>()
  return {
    /** The generation is part of the key: a read still in flight when the catalog is invalidated stores under a dead key. */
    key: (connectionId: string, namespace: string, vars: Record<string, string>) =>
      JSON.stringify([connectionId, generations.get(connectionId) ?? 0, namespace, vars]),
    get(key: string): CachedSchema | undefined {
      const entry = entries.get(key)
      if (entry && entry.expires > now()) return entry.schema
      entries.delete(key)
      return undefined
    },
    set(key: string, connectionId: string, schema: CachedSchema) {
      entries.set(key, { connectionId, expires: now() + ttlMs, schema })
    },
    invalidate(connectionId: string) {
      generations.set(connectionId, (generations.get(connectionId) ?? 0) + 1)
      for (const [key, entry] of entries) if (entry.connectionId === connectionId) entries.delete(key)
    },
  }
}

const SQL_DDL_RE = /\b(CREATE|ALTER|DROP|RENAME|SP_RENAME)\b|\bSELECT\b[^;]*\bINTO\b/i
// Inserts and $out/$merge create a missing collection.
const MONGO_DDL_RE = /"operation"\s*:\s*"(create|drop|rename|insert)|"(create|drop|dropDatabase|renameCollection|\$out|\$merge)"\s*:/i
const ELASTIC_DDL_RE = /"method"\s*:\s*"(PUT|POST|DELETE)"/i
const REDIS_DDL_RE = /\bFLUSH(DB|ALL)\b/i

/**
 * True when a statement may change the object list or the columns. String literals are read too,
 * on purpose: dynamic SQL hides its DDL there, and a false positive only costs one catalog read.
 */
export function changesSchema(driver: string, text: string): boolean {
  if (driver === 'mongodb') return MONGO_DDL_RE.test(text)
  if (driver === 'elasticsearch') return ELASTIC_DDL_RE.test(text) && !/_search|_count/.test(text)
  if (driver === 'redis') return REDIS_DDL_RE.test(text)
  return SQL_DDL_RE.test(text)
}
