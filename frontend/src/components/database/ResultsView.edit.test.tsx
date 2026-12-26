// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it } from 'vitest'
import { ResultsView } from './ResultsView'
import { emptyEdits } from './edit/tableEdit'
import { EMPTY_BROWSE, type TableEditing } from './edit/useTableEditing'
import type { DbResult } from './dbShared'

const noop = () => {}

const result: DbResult = {
  columns: ['id', 'name'],
  rows: [{ id: 1, name: 'Ada' }],
  rowsAffected: 0,
  durationMs: 1,
  driver: 'sqlite',
  limited: false,
  destructive: false,
  statementType: 'SELECT',
}

const editing: TableEditing = {
  table: {
    table: 'people',
    columns: [
      { name: 'id', type: 'integer', nullable: false, primaryKey: true },
      { name: 'name', type: 'text', nullable: true, primaryKey: false },
    ],
    primaryKey: ['id'],
    editable: true,
  },
  blocker: '', active: true, edits: emptyEdits(), count: 0, issues: [], busy: false, error: '',
  setCell: noop, revertCell: noop, toggleDelete: noop, addRow: noop, setInsertCell: noop, removeInsert: noop, discard: noop,
  preview: async () => [], apply: async () => {}, browse: EMPTY_BROWSE, browsing: false, more: false, statement: '',
  runBrowse: async () => {}, openTable: async () => {},
  loadObjects: async () => [], pendingItems: [], enabledCount: 0, toggleExcluded: noop,
}

it('starts a cell edit from F2 on a focused grid cell', async () => {
  const host = document.createElement('div')
  document.body.append(host)
  const root = createRoot(host)
  try {
    await act(async () => {
      root.render(
        <ResultsView
          result={result}
          isMongo={false}
          error=""
          logs={[]}
          onExportJson={noop}
          onExportCsv={noop}
          onRerun={noop}
          editing={editing}
        />,
      )
    })
    const cell = host.querySelector<HTMLTableCellElement>('td[role="gridcell"][tabindex="0"]')
    expect(cell).toBeTruthy()
    expect(cell?.getAttribute('title')).toBe('Double-click or F2 to edit; Ctrl+C to copy')
    await act(async () => {
      cell!.focus()
      cell!.dispatchEvent(new KeyboardEvent('keydown', { key: 'F2', bubbles: true }))
    })
    expect(host.querySelector('input[aria-label="Edit id"]')).toBeTruthy()
  } finally {
    await act(async () => { root.render(null) })
    host.remove()
  }
})
