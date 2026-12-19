import { useState } from 'react'
import { Eye, EyeOff, Plus, Search, Trash2, X, Undo2 } from 'lucide-react'
import type { Environment } from '@/lib/types'
import { useEnvironmentsStore } from '@/stores/environments'
import { addMatrixKey, deleteMatrixKeys, matrixRows, renameMatrixKey, setMatrixSecret, setMatrixValue, stageTone, type StageTone } from '@/lib/envMatrix'
import { useUiTranslation } from '@/lib/uiI18n'
import { useTranslationLanguage } from '@/lib/lazyTranslations'
import { cn } from '@/lib/utils'

const TONE_BG: Record<StageTone, string> = { success: 'bg-success', info: 'bg-info', warning: 'bg-warning', error: 'bg-error', accent: 'bg-accent' }
const KEY_W = 248
const ENV_W = 260
const ACTIONS_W = 64

/** Grows a wrapping textarea to its content, so long values (URLs, tokens) are read in full. */
function fitHeight(el: HTMLTextAreaElement | null) {
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${el.scrollHeight}px`
}

const cellText = 'block w-full resize-none overflow-hidden rounded border border-transparent bg-transparent px-2 py-1 font-mono text-xs leading-5 text-text-1 outline-none [overflow-wrap:anywhere] whitespace-pre-wrap transition-colors hover:border-border-2 hover:bg-surface-2 focus:border-accent focus:bg-surface-2'

interface EnvMatrixProps {
  onDeleteEnvironment: (env: Environment) => void
  onAddEnvironment: () => void
}

/** All environments side by side: one row per variable, one column per stage. */
export function EnvMatrix({ onDeleteEnvironment, onAddEnvironment }: EnvMatrixProps) {
  const tr = useUiTranslation()
  const environments = useEnvironmentsStore((s) => s.environments)
  const activeEnvId = useEnvironmentsStore((s) => s.activeEnvId)
  const setActiveEnv = useEnvironmentsStore((s) => s.setActiveEnv)
  const setEnvironments = useEnvironmentsStore((s) => s.setEnvironments)
  const [newKey, setNewKey] = useState('')
  const [filter, setFilter] = useState('')
  const italian = useTranslationLanguage() === 'it'
  const [selected, setSelected] = useState<string[]>([])
  const [undo, setUndo] = useState<{ before: Environment[]; after: Environment[]; message: string }>()
  const rows = matrixRows(environments)
  const query = filter.trim().toLowerCase()
  const visible = query
    ? rows.filter((row) => row.key.toLowerCase().includes(query) || (!row.secret && Object.values(row.values).some((v) => v?.toLowerCase().includes(query))))
    : rows

  const checked = new Set(selected)
  const picked = visible.filter(row => checked.has(row.key)).map(row => row.key)
  const all = picked.length > 0 && picked.length === visible.length
  const across = italian ? 'tutti gli ambienti' : 'all environments'
  function remove(keys: string[], env?: Environment) {
    const after = deleteMatrixKeys(environments, keys, env?.id)
    const target = keys.length === 1 ? keys[0] : keys.length + (italian ? ' variabili' : ' variables')
    setUndo({ before: environments, after, message: target + ' · ' + (env?.name ?? across) })
    setSelected([])
    setEnvironments(after)
  }

  if (environments.length === 0) {
    return <p className="flex flex-1 items-center justify-center text-xs text-text-4">{tr('No environments yet.')}</p>
  }

  const addKey = () => {
    const key = newKey.trim()
    if (!key) return
    setEnvironments(addMatrixKey(environments, key))
    setNewKey('')
  }

  return <div className="flex min-h-0 flex-1 flex-col">
    <div className="flex flex-wrap items-center gap-3 border-b border-border-1 px-4 py-2">
      <label className="flex h-7 w-64 items-center gap-1.5 rounded border border-border-2 bg-surface-2 px-2 focus-within:border-accent">
        <Search size={12} className="shrink-0 text-text-4" />
        <input value={filter} onChange={(event) => { setFilter(event.target.value); setSelected([]) }} placeholder={tr('Search…')} aria-label={tr('Search…')}
          className="min-w-0 flex-1 bg-transparent text-xs text-text-1 outline-none placeholder:text-text-4" />
      </label>
      <span className="text-[11px] tabular-nums text-text-4">{visible.length} / {rows.length} · {environments.length} env</span>
      {picked.length > 0 && <button type="button" onClick={() => remove(picked)}
        className="flex h-7 items-center gap-1.5 rounded bg-error/10 px-2 text-xs text-error hover:bg-error/20">
        <Trash2 size={13} />{tr('Delete')} ({picked.length}) · {across}
      </button>}
      {undo?.after === environments && <div role="status" className="ml-auto flex min-w-0 items-center gap-2 text-xs text-text-2">
        <span className="max-w-52 truncate">{italian ? 'Rimosso' : 'Removed'} · {undo.message}</span>
        <button type="button" className="flex h-7 items-center gap-1 rounded px-2 font-medium text-text-1 hover:bg-surface-3"
          onClick={() => { setEnvironments(undo.before); setUndo(undefined); setSelected([]) }}><Undo2 size={13} />{tr('Undo')}</button>
      </div>}
    </div>

    <div className="min-h-0 flex-1 overflow-auto">
      <table className="table-fixed border-separate border-spacing-0 text-left"
        style={{ width: `max(100%, ${KEY_W + environments.length * ENV_W + ACTIONS_W}px)` }}>
        <colgroup>
          <col style={{ width: KEY_W }} />
          {environments.map((env) => <col key={env.id} />)}
          <col style={{ width: ACTIONS_W }} />
        </colgroup>
        <thead>
          <tr>
            <th className="sticky left-0 top-0 z-30 border-b border-r border-border-2 bg-surface-1 px-3 py-2 align-bottom text-[10px] font-semibold uppercase tracking-wider text-text-4">
              <label className="flex items-center gap-2">
                <input type="checkbox" checked={all} disabled={!visible.length} aria-label={italian ? 'Seleziona variabili visibili' : 'Select visible variables'}
                  ref={node => { if (node) node.indeterminate = picked.length > 0 && !all }}
                  onChange={() => setSelected(all ? [] : visible.map(row => row.key))} />
                {tr('Variable')}
              </label>
            </th>
            {environments.map((env) => {
              const active = env.id === activeEnvId
              const filled = env.variables.filter((v) => v.key.trim() && v.value !== '').length
              return <th key={env.id} className={cn('group/col sticky top-0 z-20 border-b border-border-2 p-0 align-bottom', active ? 'bg-surface-2' : 'bg-surface-1')}>
                <span className={cn('block h-0.5', TONE_BG[stageTone(env.name)])} />
                <div className="flex items-center gap-1 px-2 py-1.5">
                  <button type="button" onClick={() => setActiveEnv(env.id)} aria-pressed={active} title={tr('Set as active environment')}
                    className="flex min-w-0 flex-1 flex-col items-start rounded px-1.5 py-0.5 text-left outline-none transition-colors hover:bg-surface-3 focus-visible:ring-1 focus-visible:ring-accent">
                    <span className="flex w-full min-w-0 items-center gap-1.5">
                      <span className={cn('h-2 w-2 shrink-0 rounded-full', TONE_BG[stageTone(env.name)], !active && 'opacity-60')} />
                      <span className={cn('truncate text-xs font-semibold', active ? 'text-text-1' : 'text-text-2')}>{env.name}</span>
                      {active && <span className="shrink-0 rounded-sm bg-accent/15 px-1 text-[9px] font-semibold uppercase tracking-wide text-accent">{tr('Active')}</span>}
                    </span>
                    <span className="pl-3.5 text-[10px] font-normal tabular-nums text-text-4">{filled} / {rows.length}</span>
                  </button>
                  <button type="button" onClick={() => onDeleteEnvironment(env)} aria-label={`${tr('Delete')} ${env.name}`} title={tr('Delete')}
                    className="grid h-6 w-6 shrink-0 place-items-center rounded text-text-4 opacity-0 transition hover:bg-surface-3 hover:text-error focus-visible:opacity-100 group-hover/col:opacity-100">
                    <Trash2 size={12} />
                  </button>
                </div>
              </th>
            })}
            <th className="sticky top-0 z-20 border-b border-border-2 bg-surface-1 p-0 align-middle">
              <button type="button" onClick={onAddEnvironment} title={tr('New Environment')} aria-label={tr('New Environment')}
                className="mx-auto grid h-7 w-7 place-items-center rounded border border-dashed border-border-2 text-text-4 transition-colors hover:border-accent hover:text-accent">
                <Plus size={13} />
              </button>
            </th>
          </tr>
        </thead>
        <tbody>
          {visible.map((row) => <tr key={row.key} className="group/row">
            <td className="sticky left-0 z-10 border-b border-r border-border-1 bg-surface-1 px-2 py-1 align-top group-hover/row:bg-surface-2">
              <div className="flex items-start gap-1">
                <input type="checkbox" className="mx-1 mt-2 shrink-0" aria-label={(italian ? 'Seleziona ' : 'Select ') + row.key}
                  checked={checked.has(row.key)} onChange={event => setSelected(event.target.checked ? [...selected, row.key] : selected.filter(key => key !== row.key))} />
              <textarea key={row.key} ref={fitHeight} rows={1} defaultValue={row.key} aria-label={tr('Variable')} spellCheck={false}
                onInput={(event) => fitHeight(event.currentTarget)}
                onKeyDown={(event) => { if (event.key === 'Enter') { event.preventDefault(); event.currentTarget.blur() } }}
                onBlur={(event) => { const next = event.target.value.trim(); if (next && next !== row.key) setEnvironments(renameMatrixKey(environments, row.key, next)) }}
                className={cn(cellText, 'min-w-0 font-medium text-accent-light')} />
                <button type="button" onClick={() => remove([row.key])}
                  aria-label={tr('Delete') + ' ' + row.key + ' · ' + across} title={tr('Delete') + ' ' + row.key + ' · ' + across}
                  className="grid h-7 w-7 shrink-0 place-items-center rounded text-text-3 hover:bg-error/10 hover:text-error">
                  <Trash2 size={14} />
                </button>
              </div>
            </td>
            {environments.map((env) => {
              const value = row.values[env.id]
              const label = `${row.key} · ${env.name}`
              const change = (next: string) => setEnvironments(setMatrixValue(environments, row.key, env.id, next))
              return <td key={env.id} className={cn('border-b border-border-1 px-1.5 py-1 align-top group-hover/row:bg-surface-2/60', env.id === activeEnvId && 'bg-surface-2/40')}>
                <div className="group/cell flex items-start">
                {row.secret
                  ? <input type="password" value={value ?? ''} aria-label={label} placeholder={value === undefined ? tr('Not set') : ''}
                    onChange={(event) => change(event.target.value)} className={cn(cellText, 'h-7 min-w-0 placeholder:italic placeholder:text-text-4')} />
                  : <textarea ref={fitHeight} rows={1} value={value ?? ''} aria-label={label} spellCheck={false} title={value || undefined}
                    placeholder={value === undefined ? tr('Not set') : ''}
                    onChange={(event) => { change(event.target.value); fitHeight(event.currentTarget) }}
                    className={cn(cellText, 'min-w-0 placeholder:italic placeholder:text-text-4')} />}
                {value !== undefined && <button type="button" onClick={() => remove([row.key], env)}
                  title={tr('Delete') + ' ' + label} aria-label={tr('Delete') + ' ' + label}
                  className="grid h-7 w-6 shrink-0 place-items-center rounded text-text-3 opacity-0 hover:bg-surface-3 hover:text-error group-hover/cell:opacity-100 group-focus-within/cell:opacity-100">
                  <X size={13} />
                </button>}
                </div>
              </td>
            })}
            <td className="border-b border-border-1 px-1 py-1 align-top">
              <span className="flex items-center justify-center gap-0.5 opacity-0 transition-opacity focus-within:opacity-100 group-hover/row:opacity-100">
                <button type="button" onClick={() => setEnvironments(setMatrixSecret(environments, row.key, !row.secret))}
                  title={row.secret ? tr('Show value') : tr('Mask as secret')} className="grid h-7 w-6 place-items-center rounded text-text-4 hover:bg-surface-3 hover:text-text-1">
                  {row.secret ? <EyeOff size={12} /> : <Eye size={12} />}
                </button>
              </span>
            </td>
          </tr>)}
        </tbody>
      </table>
      {visible.length === 0 && <p className="px-4 py-6 text-center text-xs text-text-4">{rows.length ? tr('No results') : tr('No variables yet')}</p>}
    </div>

    <form className="flex items-center gap-2 border-t border-border-1 px-4 py-2" onSubmit={(event) => { event.preventDefault(); addKey() }}>
      <input value={newKey} onChange={(event) => setNewKey(event.target.value)} placeholder="NEW_VARIABLE" aria-label={tr('Add Variable')} spellCheck={false}
        className="h-7 w-56 rounded border border-border-2 bg-surface-2 px-2 font-mono text-xs text-text-1 outline-none placeholder:text-text-4 focus:border-accent" />
      <button type="submit" disabled={!newKey.trim()}
        className="flex h-7 items-center gap-1 rounded px-2 text-xs text-accent transition-colors hover:bg-accent/10 disabled:opacity-40">
        <Plus size={12} />{tr('Add Variable')}
      </button>
    </form>
  </div>
}
