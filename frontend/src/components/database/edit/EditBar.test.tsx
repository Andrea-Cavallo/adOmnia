import { expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { EditBar } from './EditBar'
import { emptyEdits } from './tableEdit'
import { EMPTY_BROWSE, filterPayload, type TableEditing } from './useTableEditing'

const noop = () => {}
const base: TableEditing = {
  table: { table: 'people', columns: [{ name: 'id', type: 'integer', nullable: false, primaryKey: true }], primaryKey: ['id'], editable: true },
  blocker: '', active: true, edits: emptyEdits(), count: 0, issues: [], busy: false, error: '',
  setCell: noop, revertCell: noop, toggleDelete: noop, addRow: noop, setInsertCell: noop, removeInsert: noop, discard: noop,
  preview: async () => [], apply: async () => {}, browse: EMPTY_BROWSE, browsing: false, more: false, statement: '',
  runBrowse: async () => {}, openTable: async () => {},
  loadObjects: async () => [], pendingItems: [], enabledCount: 0, toggleExcluded: noop,
}

it('shows the key and the pending change set with Save', () => {
  const html = renderToStaticMarkup(<EditBar editing={{ ...base, count: 2, enabledCount: 2 }} pageSize={200} onStructure={noop} />)
  for (const text of ['people', 'id', '2/2', 'Preview SQL', 'Discard', 'Save', 'Structure']) expect(html).toContain(text)
})

it('explains why a result is read-only and offers no Row button', () => {
  const html = renderToStaticMarkup(<EditBar editing={{ ...base, active: false, blocker: 'Add the primary key (id)' }} pageSize={200} onStructure={noop} />)
  expect(html).toContain('Read-only view')
  expect(html).toContain('Add the primary key (id)')
  expect(html).not.toContain('> Row')
})

it('sends filters the way the backend reads them', () => {
  expect(filterPayload({ column: 'a', op: 'in', value: 'x, y,,z' })).toEqual({ column: 'a', op: 'in', values: ['x', 'y', 'z'] })
  expect(filterPayload({ column: 'a', op: 'null', value: 'ignored' })).toEqual({ column: 'a', op: 'null' })
  expect(filterPayload({ column: 'a', op: 'between', value: '1', value2: '5' })).toEqual({ column: 'a', op: 'between', value: '1', value2: '5' })
})
