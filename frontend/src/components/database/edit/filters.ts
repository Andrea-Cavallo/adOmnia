import type { ColumnFilter, FilterOp } from './useTableEditing'

/** Offer operators that make sense for the column, leaving coercion to the database. */
export function filterOperators(type: string, driver?: string): FilterOp[] {
  const equality: FilterOp[] = ['=', '!=', 'in', 'null', 'notnull']
  const isJson = /json|jsonb/i.test(type)
  if (isJson) {
    const ops: FilterOp[] = [...equality, 'jsonpath']
    if (driver === 'postgres' || driver === 'mysql' || driver === 'sqlite' || driver === 'sqlserver' || driver === 'oracle') return ops
    return equality
  }
  if (/bool|bit\b|blob|binary|bytea/i.test(type)) return equality
  const ordered: FilterOp[] = ['=', '!=', '<', '<=', '>', '>=', 'between', 'in', 'null', 'notnull']
  if (/int|numeric|decimal|number|float|double|real|money|date|time|serial/i.test(type)) return ordered
  // Text columns get pattern operators plus engine-native regex and full-text.
  const text: FilterOp[] = [...ordered, 'contains', 'starts', 'ends']
  if (driver === 'postgres' || driver === 'mysql' || driver === 'sqlite' || driver === 'oracle' || driver === 'sqlserver') {
    text.push('regex')
  }
  if (driver === 'postgres' || driver === 'mysql' || driver === 'sqlserver' || driver === 'oracle') {
    text.push('fulltext')
  }
  return text
}

export function filterSummary(filter: ColumnFilter): string {
  if (filter.filters) return '(' + filter.filters.map(filterSummary).join(` ${(filter.match ?? 'and').toUpperCase()} `) + ')'
  if (filter.op === 'null' || filter.op === 'notnull') return `${filter.column} IS ${filter.op === 'notnull' ? 'NOT ' : ''}NULL`
  if (filter.op === 'regex') return `${filter.column} ~ ${filter.value ?? ''}`
  if (filter.op === 'fulltext') return `${filter.column} MATCHES ${filter.value ?? ''}`
  if (filter.op === 'jsonpath') return `${filter.column} @ ${filter.value ?? ''}`
  return `${filter.column} ${filter.op} ${filter.value ?? ''}${filter.op === 'between' ? ' AND ' + (filter.value2 ?? '') : ''}`
}

export function hasEmptyFilterGroup(filters: ColumnFilter[]): boolean {
  return filters.some(f => f.filters && (!f.filters.length || hasEmptyFilterGroup(f.filters)))
}
