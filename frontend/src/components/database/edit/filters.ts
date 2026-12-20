import type { ColumnFilter, FilterOp } from './useTableEditing'

/** Offer operators that make sense for the column, leaving coercion to the database. */
export function filterOperators(type: string): FilterOp[] {
  const equality: FilterOp[] = ['=', '!=', 'in', 'null', 'notnull']
  if (/bool|bit\b|json|blob|binary|bytea/i.test(type)) return equality
  const ordered: FilterOp[] = ['=', '!=', '<', '<=', '>', '>=', 'between', 'in', 'null', 'notnull']
  if (/int|numeric|decimal|number|float|double|real|money|date|time|serial/i.test(type)) return ordered
  return [...ordered, 'contains', 'starts', 'ends']
}

export function filterSummary(filter: ColumnFilter): string {
  if (filter.filters) return '(' + filter.filters.map(filterSummary).join(` ${(filter.match ?? 'and').toUpperCase()} `) + ')'
  if (filter.op === 'null' || filter.op === 'notnull') return `${filter.column} IS ${filter.op === 'notnull' ? 'NOT ' : ''}NULL`
  return `${filter.column} ${filter.op} ${filter.value ?? ''}${filter.op === 'between' ? ' AND ' + (filter.value2 ?? '') : ''}`
}

export function hasEmptyFilterGroup(filters: ColumnFilter[]): boolean {
  return filters.some(f => f.filters && (!f.filters.length || hasEmptyFilterGroup(f.filters)))
}
