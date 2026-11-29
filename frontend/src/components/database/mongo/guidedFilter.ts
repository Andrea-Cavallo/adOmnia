export type FilterOperator = 'eq' | 'ne' | 'contains' | 'starts' | 'gt' | 'gte' | 'lt' | 'lte' | 'exists' | 'missing'
export type FilterValueType = 'auto' | 'text' | 'number' | 'boolean' | 'date' | 'objectid' | 'null'
export interface FilterRule { id: string; field: string; operator: FilterOperator; value: string; type: FilterValueType }

function typedValue(rule: FilterRule): unknown {
  const value = rule.value.trim()
  if (rule.type === 'text') return rule.value
  if (rule.type === 'null') return null
  if (rule.type === 'objectid') {
    if (!/^[a-f\d]{24}$/i.test(value)) throw new Error('ObjectId must contain exactly 24 hexadecimal characters.')
    return { $oid: value }
  }
  if (rule.type === 'date') {
    const date = new Date(value)
    if (!value || Number.isNaN(date.getTime())) throw new Error('Enter a valid date, such as 2026-11-29.')
    return { $date: date.toISOString() }
  }
  if (rule.type === 'boolean') {
    if (value !== 'true' && value !== 'false') throw new Error('Boolean values must be true or false.')
    return value === 'true'
  }
  if (rule.type === 'number') {
    if (!value || !Number.isFinite(Number(value))) throw new Error('Enter a valid number.')
    return Number(value)
  }
  if (value === 'true' || value === 'false') return value === 'true'
  if (value === 'null') return null
  if (/^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/.test(value) && Number.isFinite(Number(value))) return Number(value)
  return rule.value
}

export function buildGuidedFilter(rules: FilterRule[], match: 'all' | 'any'): string {
  const clauses = rules.filter((rule) => rule.field.trim()).map((rule) => {
    const field = rule.field.trim()
    if (field.startsWith('$') || field.includes('\0') || field.split('.').some((part) => !part || part.startsWith('$'))) throw new Error('Choose a valid document field, such as name or address.city.')
    let condition: unknown
    if (rule.operator === 'exists' || rule.operator === 'missing') condition = { $exists: rule.operator === 'exists' }
    else if (rule.operator === 'contains' || rule.operator === 'starts') {
      const escaped = rule.value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
      if (!escaped) throw new Error('Enter the text to search for.')
      condition = { $regex: `${rule.operator === 'starts' ? '^' : ''}${escaped}`, $options: 'i' }
    } else condition = rule.operator === 'eq' ? typedValue(rule) : { [`$${rule.operator}`]: typedValue(rule) }
    return Object.fromEntries([[field, condition]])
  })
  return JSON.stringify(clauses.length > 1 ? { [match === 'all' ? '$and' : '$or']: clauses } : clauses[0] ?? {})
}
