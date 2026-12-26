import { Plus, X } from 'lucide-react'
import type { ColumnFilter, FilterOp } from './useTableEditing'
import type { TableColumnInfo } from './tableEdit'
import { filterOperators, filterSummary } from './filters'

const FIELD = 'h-7 min-w-0 rounded border border-border-2 bg-surface-2 px-2 text-[11px] text-text-1'

const OP_LABELS: Record<string, string> = {
  null: 'is NULL', notnull: 'is not NULL', starts: 'starts with', ends: 'ends with',
  in: 'in list', regex: 'matches regex', fulltext: 'full-text', jsonpath: 'JSON path',
}

export function FilterConditions({ filters, match, columns, onChange, depth = 0, driver }: {
  filters: ColumnFilter[]; match: 'and' | 'or'; columns: TableColumnInfo[]; depth?: number; driver?: string
  onChange: (filters: ColumnFilter[], match: 'and' | 'or') => void
}) {
  const update = (index: number, patch: Partial<ColumnFilter>) => onChange(filters.map((f, i) => i === index ? { ...f, ...patch } : f), match)
  const add = () => ({ column: columns[0]?.name ?? '', op: '=' as const, value: '' })
  return <fieldset className="min-w-0 space-y-2 rounded border border-border-2 p-2">
    <legend className="px-1 text-[11px] text-text-3">{depth ? 'Group' : 'Advanced filters'}</legend>
    <label className="flex items-center gap-2 text-[11px] text-text-3">Match
      <select aria-label="Group match" className={FIELD} value={match} onChange={e => onChange(filters, e.target.value as 'and' | 'or')}>
        <option value="and">All conditions (AND)</option><option value="or">Any condition (OR)</option>
      </select>
    </label>
    {filters.map((filter, index) => <div key={index} className="flex items-start gap-1">
      <div className="min-w-0 flex-1">
        {filter.filters ? <FilterConditions filters={filter.filters} match={filter.match ?? 'and'} columns={columns} depth={depth + 1} driver={driver}
          onChange={(children, nextMatch) => update(index, { filters: children, match: nextMatch })} />
        : <div className="flex flex-wrap gap-1.5">
          <select aria-label="Column" className={FIELD} value={filter.column} onChange={e => update(index, { column: e.target.value, op: '=', value: '', value2: '' })}>
            {columns.map(column => <option key={column.name} value={column.name}>{column.name} · {column.type}</option>)}
          </select>
          <select aria-label="Operator" className={FIELD} value={filter.op} onChange={e => update(index, { op: e.target.value as FilterOp })}>
            {filterOperators(columns.find(c => c.name === filter.column)?.type ?? '', driver).map(op => <option key={op} value={op}>{OP_LABELS[op] ?? op}</option>)}
          </select>
          {filter.op !== 'null' && filter.op !== 'notnull' && <input aria-label="Value" className={FIELD} value={filter.value ?? ''}
            placeholder={filter.op === 'in' ? 'a, b, c' : filter.op === 'regex' ? 'pattern' : filter.op === 'jsonpath' ? '$.field' : 'value'} onChange={e => update(index, { value: e.target.value })} />}
          {filter.op === 'between' && <input aria-label="Second value" className={FIELD} value={filter.value2 ?? ''} placeholder="and" onChange={e => update(index, { value2: e.target.value })} />}
        </div>}
      </div>
      <button type="button" aria-label={`Remove ${filter.filters ? 'group' : 'condition'}`} title={filterSummary(filter)} className="p-1 text-text-3 hover:text-error"
        onClick={() => onChange(filters.filter((_, i) => i !== index), match)}><X size={14} /></button>
    </div>)}
    <div className="flex gap-2">
      <button type="button" disabled={!columns.length} className={FIELD} onClick={() => onChange([...filters, add()], match)}><Plus size={12} className="mr-1 inline" />Condition</button>
      {depth < 8 && <button type="button" disabled={!columns.length} className={FIELD} onClick={() => onChange([...filters, { column: '', op: '=', match: 'or', filters: [add()] }], match)}><Plus size={12} className="mr-1 inline" />Group</button>}
    </div>
  </fieldset>
}
