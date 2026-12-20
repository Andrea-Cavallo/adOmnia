import { useEffect, useRef, useState } from 'react'
import { Command, Keyboard, Search, X } from 'lucide-react'
import { chord, defaultKeys, type DbAction } from './dbNavigation'

export interface DbChoice {
  label: string
  group: string
  run: () => void
  action?: DbAction
  icon?: React.ReactNode
}

export function DbPalette({ choices, bindings, change, close }: {
  choices: DbChoice[]
  bindings: typeof defaultKeys
  change: (keys: typeof defaultKeys) => void
  close: () => void
}) {
  const dialog = useRef<HTMLDialogElement>(null)
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const [editing, setEditing] = useState(false)
  const [warning, setWarning] = useState('')
  const rows = choices.filter(c => editing ? c.action : query.trim().toLowerCase().split(/\s+/).every(word => (c.group + ' ' + c.label).toLowerCase().includes(word))).slice(0, 100)
  useEffect(() => {
    const node = dialog.current!
    node.showModal()
    return () => node.close()
  }, [])
  useEffect(() => { dialog.current?.querySelector('[aria-selected=true]')?.scrollIntoView?.({ block: 'nearest' }) }, [index])
  const pick = (choice: DbChoice) => { close(); choice.run() }
  return <dialog ref={dialog} onCancel={close} className="db-palette" aria-label="Open Anything">
    <header>
      <Search size={16} />
      {editing ? <strong>Database shortcuts</strong> : <input aria-label="Open Anything" placeholder="Search connections, objects, tabs or commands" value={query}
        onChange={event => { setQuery(event.target.value); setIndex(0) }}
        onKeyDown={event => {
          if (!rows.length) return
          if (event.key === 'Enter' && rows[index]) pick(rows[index])
          if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
            event.preventDefault()
            setIndex((index + (event.key === 'ArrowDown' ? 1 : -1) + rows.length) % rows.length)
          }
        }} />}
      <button title="Keyboard shortcuts" aria-label="Keyboard shortcuts" aria-pressed={editing} onClick={() => { setEditing(!editing); setIndex(0) }}><Keyboard size={16} /></button>
      <button aria-label="Close" onClick={close}><X size={15} /></button>
    </header>
    {editing && <p>Select a shortcut and press a new combination. Mod = Ctrl or ⌘.</p>}
    <div className="db-choices" role={editing ? undefined : 'listbox'} aria-label="Database actions">
      {!rows.length && <p>No matches in this workspace</p>}
      {rows.map((row, i) => {
        const action = row.action
        if (editing && action) return <label key={action}>{row.label}
          <input readOnly value={bindings[action]} onKeyDown={event => {
            if (['Tab', 'Escape'].includes(event.key)) return
            event.preventDefault()
            const key = chord(event.nativeEvent)
            if (!key) return
            if (!event.ctrlKey && !event.altKey && !event.metaKey) return setWarning('Include Ctrl, ⌘ or Alt.')
            if (Object.entries(bindings).some(([id, value]) => id !== action && value === key)) return setWarning('Shortcut already assigned.')
            setWarning('')
            change({ ...bindings, [action]: key })
          }} />
        </label>
        return <button type="button" key={row.group + i} role="option" aria-selected={index === i} onClick={() => pick(row)}>
          {row.icon ?? <Command size={14} />}<span>{row.label}</span><small>{row.group}</small>{action && <kbd>{bindings[action]}</kbd>}
        </button>
      })}
    </div>
    {editing ? <footer><span role="alert">{warning}</span><button onClick={() => { change(defaultKeys); setWarning('') }}>Reset shortcuts</button></footer>
      : <footer>↑ ↓ Navigate　 Enter Open　 Esc Close</footer>}
  </dialog>
}
