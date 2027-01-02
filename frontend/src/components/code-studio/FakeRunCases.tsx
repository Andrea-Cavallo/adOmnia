import { useEffect, useMemo, useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { ChevronDown } from 'lucide-react'
import { ContextMenu, type ContextMenuItem } from '@/components/ui/ContextMenu'
import { createAIRedactor } from '@/lib/aiRedaction'
import { readCases, removeCase, saveCase } from '@/lib/code-studio/fakeRunCases'
import { redactHttp, redactInputs, redactKnown } from '@/lib/code-studio/fakeRunRedact'
import { keepValues, signatureInputs } from '@/lib/code-studio/fakeRunSignature'
import type { FakeRunCase } from '@/lib/code-studio/fakeRunTypes'
import { setDescription, setHttp, setInputs, type FakeRunState } from '@/stores/codeStudioFakeRun'

/** I casi si salvano in chiaro: dice se tra i valori c'è qualcosa che l'AI non vedrebbe. */
export function looksSecret({ description, inputs, http, secrets }: Pick<FakeRunState, 'description' | 'inputs' | 'http' | 'secrets'>): boolean {
  const redactor = createAIRedactor()
  const redact = redactKnown(redactor.redact, secrets)
  redact(description)
  if (http) redactHttp(redact, http)
  else redactInputs(redact, inputs)
  return redactor.count() > 0
}

function applyCase({ sessionId, target, language }: FakeRunState, { description, inputs, http }: FakeRunCase): void {
  setDescription(sessionId, description)
  if (http || !inputs) return setHttp(sessionId, http)
  setHttp(sessionId, null)
  // Dal salvataggio i parametri possono essere cambiati: valgono solo quelli con lo stesso nome e tipo.
  const fields = signatureInputs(target, language)
  setInputs(sessionId, fields ? keepValues(fields, inputs) : inputs)
}

const REMOVE = 'remove:'

function menuItems(cases: FakeRunCase[]): ContextMenuItem[] {
  const newestFirst = [...cases].reverse()
  return [
    ...newestFirst.map(({ id, name, description }) => ({ id, label: name, description: description && description !== name ? description : undefined })),
    { id: 'remove', label: 'Delete a saved case', separatorBefore: true, submenu: newestFirst.map(({ id, name }) => ({ id: REMOVE + id, label: name, danger: true })) },
  ]
}

/** "Save case" e il menu dei casi salvati per questa funzione. */
export function FakeRunCases({ run, keepFocus }: { run: FakeRunState; keepFocus: () => void }) {
  const { functionKey, description, inputs, http, target } = run
  const [version, setVersion] = useState(0)
  // version: l'elenco vive in localStorage e si rilegge dopo ogni modifica.
  const cases = useMemo(() => readCases(functionKey), [functionKey, version])
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null)
  const [name, setName] = useState<string | null>(null)
  const [message, setMessage] = useState('')
  const nameRef = useRef<HTMLInputElement>(null)
  const saveRef = useRef<HTMLButtonElement>(null)
  const naming = name !== null
  useEffect(() => { if (naming) nameRef.current?.select() }, [naming])

  const close = () => { setName(null); saveRef.current?.focus() }
  const wanted = name?.trim() ?? ''
  const same = cases.find((item) => item.name === wanted)
  const save = (event: FormEvent) => {
    event.preventDefault()
    if (!wanted) return
    const id = same?.id ?? crypto.randomUUID()
    saveCase(functionKey, { id, name: wanted, description, inputs: http ? null : inputs, http })
    const saved = readCases(functionKey).some((item) => item.id === id)
    setMessage(saved ? `Saved "${wanted}".` : 'Not saved: the local storage is full.')
    setVersion(version + 1)
    if (saved) close()
  }
  const choose = (id: string) => {
    setMenu(null)
    if (id.startsWith(REMOVE)) {
      removeCase(functionKey, id.slice(REMOVE.length))
      setMessage('Saved case deleted.')
      return setVersion(version + 1)
    }
    const chosen = cases.find((item) => item.id === id)
    // Caricarlo può togliere il risultato e con lui il pulsante del menu: il focus resta nel pannello.
    keepFocus()
    if (chosen) applyCase(run, chosen)
    setMessage(chosen ? `Loaded "${chosen.name}".` : '')
  }
  const onKeyDown = (event: KeyboardEvent) => { if (event.key === 'Escape') { event.stopPropagation(); close() } }

  return <>
    <button ref={saveRef} type="button" className="cs-card-action" aria-expanded={naming} title="Keeps these inputs on this computer, for this function" onClick={() => { setMessage(''); setName(naming ? null : description.trim().slice(0, 60) || `${target.name} ${cases.length + 1}`) }}>Save case</button>
    {cases.length > 0 && <button type="button" className="cs-card-action fake-run-menu" aria-haspopup="menu" aria-expanded={menu !== null} onClick={(event) => {
      const rect = event.currentTarget.getBoundingClientRect()
      setMenu({ x: rect.left, y: rect.bottom + 4 })
    }}>Saved cases ({cases.length})<ChevronDown size={12} aria-hidden="true" /></button>}
    <span role="status" className="cs-card-line">{message}</span>
    {menu && <ContextMenu appearance="studio" x={menu.x} y={menu.y} items={menuItems(cases)} onSelect={choose} onClose={() => setMenu(null)} />}
    {naming && <form className="fake-run-save" aria-label="Save case" onSubmit={save} onKeyDown={onKeyDown}>
      <input ref={nameRef} className="fake-run-field" aria-label="Case name" value={name} maxLength={80} onChange={(event) => setName(event.target.value)} />
      <button type="submit" className="cs-card-action" disabled={!wanted}>{same ? 'Replace' : 'Save'}</button>
      <button type="button" className="cs-card-action" onClick={close}>Cancel</button>
      {looksSecret(run) && <p role="note" className="fake-run-warning">Some values look like secrets. Saved cases are stored as plain text on this computer.</p>}
    </form>}
  </>
}
