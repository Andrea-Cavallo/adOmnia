import { useId, useState } from 'react'
import { Plus, Search, X } from 'lucide-react'
import { buildGuidedFilter, type FilterOperator, type FilterRule, type FilterValueType } from './guidedFilter'
import './mongoExplorer.css'

const freshRule = (): FilterRule => ({ id: crypto.randomUUID(), field: '', operator: 'eq', value: '', type: 'auto' })
const operators: Array<[FilterOperator, string]> = [['eq', 'equals'], ['ne', 'does not equal'], ['contains', 'contains text'], ['starts', 'starts with'], ['gt', 'greater than'], ['gte', 'at least'], ['lt', 'less than'], ['lte', 'at most'], ['exists', 'exists'], ['missing', 'is missing']]

export function MongoFilterBuilder({ filter, fields, disabled, onApply, onAdvanced, onClear }: { filter: string; fields: string[]; disabled: boolean; onApply: (filter: string) => void; onAdvanced: () => void; onClear: () => void }) {
  const listId = useId()
  const [rules, setRules] = useState<FilterRule[]>([freshRule()])
  const [match, setMatch] = useState<'all' | 'any'>('all')
  const [appliedFilter, setAppliedFilter] = useState('')
  const [error, setError] = useState('')
  const externalFilter = filter.trim() && filter.trim() !== '{}' && filter !== appliedFilter
  const patch = (id: string, next: Partial<FilterRule>) => { setRules((current) => current.map((rule) => rule.id === id ? { ...rule, ...next } : rule)); setError('') }
  const apply = () => {
    try {
      if (rules.some((rule) => !rule.field.trim() && (rule.value || rules.length > 1))) throw new Error('Choose a field for each search condition.')
      const next = buildGuidedFilter(rules, match)
      setAppliedFilter(next); setError(''); onApply(next)
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Check your search conditions.') }
  }
  return <div className="mongo-search-builder">
    <div className="mongo-search-heading"><div><strong>Search documents</strong><span>Build a filter without writing JSON.</span></div><button type="button" onClick={onAdvanced}>Advanced JSON</button></div>
    {externalFilter ? <div className="mongo-search-existing"><p>A custom filter is active. Open Advanced JSON to edit it, or start a new guided search.</p><button type="button" onClick={() => { onClear(); setRules([freshRule()]); setError('') }}>Start a new search</button></div> : <>
      <div className="mongo-search-match"><span>Match</span><select aria-label="Match conditions" value={match} disabled={disabled} onChange={(event) => setMatch(event.target.value as 'all' | 'any')}><option value="all">all conditions (AND)</option><option value="any">any condition (OR)</option></select><span>in the collection</span></div>
      <datalist id={listId}>{fields.map((field) => <option key={field} value={field} />)}</datalist>
      {rules.map((rule, index) => <div className="mongo-search-rule" key={rule.id}>
        <input list={listId} aria-label={`Field ${index + 1}`} placeholder="Choose or type a field…" value={rule.field} disabled={disabled} onChange={(event) => patch(rule.id, { field: event.target.value })} />
        <select aria-label={`Operator ${index + 1}`} value={rule.operator} disabled={disabled} onChange={(event) => patch(rule.id, { operator: event.target.value as FilterOperator })}>{operators.map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select>
        {rule.operator !== 'exists' && rule.operator !== 'missing' ? <>
          <input aria-label={`Value ${index + 1}`} placeholder="Value to find" value={rule.value} disabled={disabled} onChange={(event) => patch(rule.id, { value: event.target.value })} onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); apply() } }} />
          <select aria-label={`Value type ${index + 1}`} value={rule.type} disabled={disabled || rule.operator === 'contains' || rule.operator === 'starts'} onChange={(event) => patch(rule.id, { type: event.target.value as FilterValueType })}>{(['auto', 'text', 'number', 'boolean', 'date', 'objectid', 'null'] as const).map((type) => <option key={type} value={type}>{type === 'auto' ? 'Auto type' : type === 'objectid' ? 'ObjectId' : type}</option>)}</select>
        </> : <span className="mongo-search-no-value">No value needed</span>}
        <button type="button" disabled={disabled || rules.length === 1} aria-label={`Remove condition ${index + 1}`} onClick={() => setRules((current) => current.filter((item) => item.id !== rule.id))}><X size={14} /></button>
      </div>)}
      <div className="mongo-search-actions"><button type="button" disabled={disabled || rules.length >= 20} onClick={() => setRules((current) => [...current, freshRule()])}><Plus size={13} /> Add condition</button><span>Fields can use dot notation, such as address.city.</span><button type="button" className="mongo-search-submit" disabled={disabled} onClick={apply}><Search size={14} /> Search collection</button></div>
      {error && <p className="mongo-search-error" role="alert">{error}</p>}
    </>}
  </div>
}
