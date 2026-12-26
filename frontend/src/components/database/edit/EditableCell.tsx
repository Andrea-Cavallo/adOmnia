import { useState } from 'react'
import { Undo2, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { cellText, validateCell, type CellValue, type TableColumnInfo } from './tableEdit'

/** The inline editor of one cell: Enter or blur keeps the text, Escape cancels, NULL sets SQL NULL. */
export function CellInput({ initial, column, onCommit, onCancel }: {
  initial: CellValue
  column?: TableColumnInfo
  onCommit: (value: CellValue) => void
  onCancel: () => void
}) {
  const [text, setText] = useState(cellText(initial))
  const problem = column ? validateCell(column, text) : ''
  return (
    <span className="flex items-center gap-1">
      <input
        autoFocus
        aria-label={`Edit ${column?.name ?? 'value'}`}
        value={text}
        onChange={(e) => setText(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter') { e.preventDefault(); onCommit(text) }
          if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); onCancel() }
        }}
        onBlur={(e) => { if (!e.relatedTarget?.closest('[data-cell-null]')) onCommit(text) }}
        title={problem || 'Enter to keep, Esc to cancel'}
        className={cn('h-6 min-w-0 flex-1 rounded border bg-surface-0 px-1.5 font-mono text-[11.5px] text-text-1 outline-none', problem ? 'border-error' : 'border-accent')}
      />
      {column?.nullable !== false && (
        <button type="button" data-cell-null onMouseDown={(e) => e.preventDefault()} onClick={() => onCommit(null)}
          className="h-6 rounded border border-border-2 px-1 text-[9.5px] text-text-3 hover:text-text-1" title="Set NULL">NULL</button>
      )}
    </span>
  )
}

/** A changed cell: old → new value, marked, with a revert button. */
export function PendingValue({ value, oldValue, onRevert }: { value: CellValue; oldValue?: unknown; onRevert: () => void }) {
  const oldText = oldValue === undefined ? undefined : cellText(oldValue)
  const newText = value === null ? 'NULL' : String(value)
  return (
    <span className="flex items-center gap-1" title={oldText !== undefined ? `${oldText} → ${newText}` : newText}>
      {oldText !== undefined && oldText !== newText && (
        <span className="truncate rounded bg-error/10 px-1 text-error line-through decoration-error/40">{oldText === '' ? '∅' : oldText}</span>
      )}
      {oldText !== undefined && oldText !== newText && <span className="text-text-4">→</span>}
      <span className={cn('truncate rounded bg-warning/15 px-1 text-warning', value === null && 'italic')}>{newText}</span>
      <button type="button" onClick={onRevert} title="Revert this cell" aria-label="Revert this cell" className="opacity-0 group-hover:opacity-100 text-text-4 hover:text-text-1"><Undo2 size={11} /></button>
    </span>
  )
}

/** A row being added: one input per column; an empty input means "use the column default". */
export function InsertRow({ index, columns, tableColumns, values, rowHeight, onChange, onRemove }: {
  index: number
  columns: string[]
  tableColumns: TableColumnInfo[]
  values: Record<string, CellValue>
  rowHeight: number
  onChange: (column: string, value: CellValue | undefined) => void
  onRemove: () => void
}) {
  return (
    <tr className="bg-success/5">
      <td className="sticky left-0 w-10 border-b border-r border-border-1 bg-surface-1 pr-1 text-right" style={{ height: rowHeight }}>
        <button type="button" onClick={onRemove} aria-label={`Remove new row ${index + 1}`} title="Remove new row" className="rounded p-0.5 text-success hover:bg-surface-3 hover:text-text-1"><X size={12} /></button>
      </td>
      {columns.map((name) => {
        const column = tableColumns.find((c) => c.name === name)
        const value = values[name]
        const problem = column && value !== undefined ? validateCell(column, value) : ''
        return (
          <td key={name} className="border-b border-r border-border-1 px-1.5" style={{ height: rowHeight }}>
            {column ? (
              <input
                aria-label={`New ${name}`}
                value={value === undefined || value === null ? '' : String(value)}
                placeholder={column.default != null ? 'default' : column.nullable ? 'NULL' : 'required'}
                title={problem || `${column.type}${column.nullable ? '' : ' NOT NULL'}`}
                onChange={(e) => onChange(name, e.target.value === '' ? undefined : e.target.value)}
                className={cn('h-6 w-full rounded border bg-surface-0 px-1.5 font-mono text-[11.5px] text-text-1 outline-none placeholder:text-text-4 focus:border-accent', problem ? 'border-error' : 'border-border-2')}
              />
            ) : <span className="text-[10px] text-text-4">computed</span>}
          </td>
        )
      })}
    </tr>
  )
}
