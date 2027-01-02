import { useEffect, useRef, useState } from 'react'
import { BookOpen, ExternalLink, PackageMinus, PackagePlus, RefreshCw, type LucideIcon } from 'lucide-react'
import { useShallow } from 'zustand/react/shallow'
import {
  addRustDependency, getRustDependencies, getRustDocPage, previewRustDependencyAdd, previewRustDependencyRemove, previewRustDependencyUpdate, previewRustDoc,
  removeRustDependency, runRustDoc, updateRustDependencies, type RustCrate, type RustDependencyChange, type RustUpdatePreview,
} from '@/lib/code-studio-api'
import { openExternal } from '@/lib/openExternal'
import { activeGoIDERelativePath, dirtyGoIDEDocuments, useCodeStudioStore } from '@/stores/codeStudio'
import { DependencyKind } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/rust/models'
import { CodeStudioAlert, CodeStudioButton, CodeStudioField, CodeStudioModal } from './CodeStudioModal'
import { ToolBusyRow, ToolErrorRow, ToolLoadingRow, ToolProjectSelect } from './CodeStudioToolRows'
import { CodeStudioUnsavedFileList } from './CodeStudioUnsavedFileList'
import { parseConsoleLines, type ConsoleChunk } from './codeStudioConsoleLines'
import { runVisibleInstall, type VisibleInstall } from './codeStudioVisibleInstall'
import { useToolReport } from './useToolReport'

export type CargoAction = 'add' | 'remove' | 'update' | 'doc'

const ACTIONS: Record<CargoAction, { title: string; icon: LucideIcon; note: string }> = {
  add: { title: 'Add Dependency', icon: PackagePlus, note: 'cargo add uses the network to read the crates. It edits Cargo.toml and Cargo.lock.' },
  remove: { title: 'Remove Dependency', icon: PackageMinus, note: 'The list is what the package declares, without the dependencies of a single target platform.' },
  update: { title: 'Update Dependencies', icon: RefreshCw, note: 'The check and the update use the network. Only Cargo.lock changes, for the whole Cargo workspace.' },
  doc: { title: 'Build Documentation', icon: BookOpen, note: 'cargo doc compiles the project: its build.rs files and procedural macros run.' },
}

/** Tasks of `internal/languages/rust/cargoedit.go` and `cargodoc.go`. */
const CARGO_TASKS: ReadonlySet<string> = new Set(['cargo-add-dependency', 'cargo-remove-dependency', 'cargo-update-dependencies', 'cargo-doc'])

const KINDS = [
  { value: DependencyKind.DependencyNormal, text: 'Normal', badge: '' },
  { value: DependencyKind.DependencyDev, text: 'Development', badge: 'dev' },
  { value: DependencyKind.DependencyBuild, text: 'Build script', badge: 'build' },
]
const KIND_BADGES = new Map<string, string>(KINDS.map((kind) => [kind.value, kind.badge]))

const CRATE_NAME = /^[A-Za-z0-9][A-Za-z0-9_-]*$/
const NO_CHUNKS: ConsoleChunk[] = []

let openRequest: ((sessionId: string, action: CargoAction) => void) | null = null

/** Opens one of the Cargo dialogs of a project. */
export function openCargoDialog(sessionId: string, action: CargoAction): void {
  openRequest?.(sessionId, action)
}

const words = (text: string) => text.split(/[\s,]+/).filter(Boolean)
const crateLabel = (crate: RustCrate) => crate.package || (crate.problem && crate.module) || (crate.module ? `${crate.module} (workspace)` : 'Whole workspace')

/** The crate of the open file: the deepest folder that holds it. */
function crateOf(crates: RustCrate[], path: string): RustCrate | undefined {
  return crates.filter((crate) => crate.module === '' || path.startsWith(`${crate.module}/`)).sort((a, b) => b.module.length - a.module.length)[0]
}

/** Cargo's own words: its progress lines come before the error. */
function cargoProblem(chunks: ConsoleChunk[]): string {
  const lines = parseConsoleLines(chunks.filter((chunk) => chunk.stream !== 'system')).map((line) => line.text)
  const first = lines.findIndex((line) => line.startsWith('error'))
  return first < 0 ? 'Cargo did not complete. The output is in the Run console.' : lines.slice(first).join('\n').trim()
}

/** Why the last command of a package did not complete: a refusal, or a run whose output says it. */
type CargoProblem = { message: string } | { runId: string }

/** A command can end after the dialog has moved on: its problem belongs to the place where it started. */
const placeOf = (sessionId: string | null, action: CargoAction, module = '') => JSON.stringify([sessionId, action, module])

interface PaneProps {
  sessionId: string
  crate: RustCrate
  disabled: boolean
  run: (target: VisibleInstall) => void
}

/** Add, remove and update dependencies, and build the documentation. Every command is confirmed and runs in the Run console. */
export function CodeStudioCargoDependencies() {
  const { sessionId, report: crates, error, busy, open, close, reload } = useToolReport(getRustDependencies, CARGO_TASKS)
  const [action, setAction] = useState<CargoAction>('add')
  const [chosen, setChosen] = useState<string | null>(null)
  const [openPath, setOpenPath] = useState('')
  const [problems, setProblems] = useState<ReadonlyMap<string, CargoProblem>>(new Map())
  const [documented, setDocumented] = useState<ReadonlySet<string>>(new Set())
  const unsaved = useCodeStudioStore(useShallow((state) => sessionId
    ? dirtyGoIDEDocuments(state, sessionId).filter(({ document }) => document.name === 'Cargo.toml' || document.name.endsWith('.rs'))
    : []))

  useEffect(() => {
    openRequest = (id, next) => {
      setAction(next)
      setChosen(null)
      setOpenPath(activeGoIDERelativePath(useCodeStudioStore.getState(), id))
      // A refusal is about values that the form does not show any more.
      setProblems((current) => new Map([...current].filter(([, problem]) => 'runId' in problem)))
      open(id)
    }
    return () => { openRequest = null }
  }, [open])

  const { title, icon, note } = ACTIONS[action]
  const choices = (crates ?? []).filter((crate) => crate.package !== '' || !!crate.problem || action === 'update' || action === 'doc')
  const crate = choices.find((item) => item.module === chosen) ?? crateOf(choices, openPath) ?? choices.find((item) => !item.problem) ?? choices[0]
  const place = placeOf(sessionId, action, crate?.module)
  const problem = problems.get(place)
  const output = useCodeStudioStore((state) => problem && 'runId' in problem ? state.consoleByRun[problem.runId] ?? NO_CHUNKS : NO_CHUNKS)
  const problemText = problem && ('runId' in problem ? cargoProblem(output) : problem.message)

  const run = (target: VisibleInstall) => {
    if (!sessionId) return
    const settle = (next?: CargoProblem) => setProblems((current) => {
      const problemsNow = new Map(current)
      if (next) problemsNow.set(place, next)
      else problemsNow.delete(place)
      return problemsNow
    })
    settle()
    void runVisibleInstall(sessionId, { ...target, onRefused: (message) => settle({ message }), onFailed: (runId) => settle({ runId }) })
  }
  const pane: PaneProps | null = sessionId && crate && !crate.problem ? { sessionId, crate, disabled: !!busy || unsaved.length > 0, run } : null
  // A pane belongs to one project: the key drops its form and its results when the project changes.
  const key = `${sessionId}:${crate?.module}`

  return (
    <CodeStudioModal open={!!sessionId} onClose={close} title={title} subtitle={crate?.package || undefined} icon={icon} size="lg" divided flush top>
      {crate && choices.length > 1 && (
        <ToolProjectSelect caption="Package" label="Cargo package" value={crate.module} options={choices.map((item) => ({ value: item.module, text: crateLabel(item) }))} onChange={setChosen} />
      )}
      {busy && <ToolBusyRow label={busy.label} />}
      {unsaved.length > 0 && sessionId && (
        <div className="flex flex-col gap-2 border-b border-border-1 px-3 py-2">
          <CodeStudioAlert tone="warning">Save these files first: Cargo reads them from the disk.</CodeStudioAlert>
          <CodeStudioUnsavedFileList documents={unsaved} />
          <CodeStudioButton small className="self-end" onClick={() => void useCodeStudioStore.getState().saveAllDocuments(sessionId)}>Save All</CodeStudioButton>
        </div>
      )}
      {problemText && (
        <div className="border-b border-border-1 px-3 py-2">
          <CodeStudioAlert><pre className="gs-mono max-h-48 overflow-auto whitespace-pre-wrap">{problemText}</pre></CodeStudioAlert>
        </div>
      )}
      {!crates && !error && <ToolLoadingRow>Reading Cargo.toml…</ToolLoadingRow>}
      {error && <ToolErrorRow message={error} onRetry={reload} />}
      {crate?.problem && <ToolErrorRow message={crate.problem} onRetry={reload} />}
      {crates && !crate && !error && <p className="px-3 py-3 text-[11px] text-text-3">No Cargo package in this project.</p>}
      {pane && action === 'add' && <AddPane key={key} {...pane} />}
      {pane && action === 'remove' && <RemovePane key={key} {...pane} />}
      {pane && action === 'update' && <UpdatePane key={key} {...pane} />}
      {pane && action === 'doc' && <DocPane key={key} {...pane} ready={documented.has(key)} onReady={() => setDocumented((current) => new Set(current).add(key))} />}
      <p className="border-t border-border-1 px-3 py-2 text-[10.5px] text-text-4">{note}</p>
    </CodeStudioModal>
  )
}

function AddPane({ sessionId, crate, disabled, run }: PaneProps) {
  const [name, setName] = useState('')
  const [version, setVersion] = useState('')
  const [features, setFeatures] = useState('')
  const [kind, setKind] = useState(DependencyKind.DependencyNormal)
  const [optional, setOptional] = useState(false)
  const dev = kind === DependencyKind.DependencyDev
  const wanted = name.trim()
  const crateInput = useRef<HTMLInputElement>(null)
  // The form appears after the dialog has put the focus on Close: move it, unless the user is choosing the package.
  useEffect(() => {
    if (!(document.activeElement instanceof HTMLSelectElement)) crateInput.current?.focus()
  }, [])
  const invalid = wanted !== '' && !CRATE_NAME.test(wanted)

  const add = () => {
    const change: RustDependencyChange = { package: crate.package, crate: wanted, version: version.trim(), features: words(features), kind, optional: optional && !dev }
    run({
      preview: () => previewRustDependencyAdd(sessionId, crate.module, change),
      install: () => addRustDependency(sessionId, crate.module, change, true),
      confirmLabel: 'Add',
      initialFocus: 'confirm',
      done: `${wanted} is now a dependency of ${crate.package}.`,
      onDone: () => setName((current) => current.trim() === wanted ? '' : current),
    })
  }

  return (
    <form className="grid grid-cols-2 gap-3 px-3 py-3" onSubmit={(event) => { event.preventDefault(); add() }}>
      <CodeStudioField label="Crate" hint={invalid ? 'Use letters, digits, - and _ only.' : undefined}>
        <input ref={crateInput} data-autofocus aria-label="Crate" aria-invalid={invalid} value={name} onChange={(event) => setName(event.target.value)} placeholder="serde" className="gs-input font-mono" spellCheck={false} />
      </CodeStudioField>
      <CodeStudioField label="Version" hint="Empty for the latest one.">
        <input aria-label="Version" value={version} onChange={(event) => setVersion(event.target.value)} placeholder="1.0" className="gs-input font-mono" spellCheck={false} />
      </CodeStudioField>
      <CodeStudioField label="Features" hint="Separated by commas.">
        <input aria-label="Features" value={features} onChange={(event) => setFeatures(event.target.value)} placeholder="derive" className="gs-input font-mono" spellCheck={false} />
      </CodeStudioField>
      <CodeStudioField label="Kind">
        <select aria-label="Kind" value={kind} onChange={(event) => setKind(event.target.value as DependencyKind)} className="gs-input">
          {KINDS.map((item) => <option key={item.value} value={item.value}>{item.text}</option>)}
        </select>
      </CodeStudioField>
      <label className="flex items-center gap-2 text-[11px] text-text-2">
        <input type="checkbox" aria-label="Optional" checked={optional && !dev} disabled={dev} onChange={(event) => setOptional(event.target.checked)} /> Optional
      </label>
      <CodeStudioButton type="submit" small variant="primary" className="justify-self-end" disabled={disabled || !CRATE_NAME.test(wanted)}>Add…</CodeStudioButton>
    </form>
  )
}

function RemovePane({ sessionId, crate, disabled, run }: PaneProps) {
  const remove = ({ crate: name, kind }: RustCrate['dependencies'][number]) => {
    const change: RustDependencyChange = { package: crate.package, crate: name, version: '', features: [], kind, optional: false }
    run({
      preview: () => previewRustDependencyRemove(sessionId, crate.module, change),
      install: () => removeRustDependency(sessionId, crate.module, change, true),
      confirmLabel: 'Remove',
      variant: 'danger',
      done: `${name} is no longer a dependency of ${crate.package}.`,
    })
  }
  if (crate.dependencies.length === 0) return <p className="px-3 py-3 text-[11px] text-text-3">{crate.package} declares no dependencies.</p>
  return (
    <div className="gs-list max-h-[50vh] overflow-auto">
      {crate.dependencies.map((item) => (
        <div key={`${item.kind}:${item.crate}`} className="gs-list-row">
          <span className="truncate font-mono text-[12px] text-text-1" title={item.crate}>{item.crate}</span>
          <span className="truncate font-mono text-[11px] text-text-3" title={item.version || item.source}>{item.version || item.source}</span>
          <span className="flex min-w-0 flex-1 items-center gap-1">
            {KIND_BADGES.get(item.kind) && <span className="gs-badge">{KIND_BADGES.get(item.kind)}</span>}
            {item.optional && <span className="gs-badge">optional</span>}
          </span>
          <CodeStudioButton small variant="danger-ghost" disabled={disabled} aria-label={`Remove ${item.crate}${KIND_BADGES.get(item.kind) && crate.dependencies.some((other) => other !== item && other.crate === item.crate) ? ` (${KIND_BADGES.get(item.kind)})` : ''}`} onClick={() => remove(item)}>Remove…</CodeStudioButton>
        </div>
      ))}
    </div>
  )
}

function UpdatePane({ sessionId, crate, disabled, run }: PaneProps) {
  const [only, setOnly] = useState('')
  const [preview, setPreview] = useState<RustUpdatePreview | null>(null)
  const [checking, setChecking] = useState(false)
  const [error, setError] = useState('')
  const request = useRef<ReturnType<typeof previewRustDependencyUpdate> | null>(null)
  const stop = () => {
    const running = request.current
    request.current = null
    void running?.cancel()
  }
  useEffect(() => stop, [])

  const reset = () => {
    stop()
    setChecking(false)
    setPreview(null)
    setError('')
  }
  const check = async () => {
    reset()
    setChecking(true)
    const current = previewRustDependencyUpdate(sessionId, crate.module, words(only))
    request.current = current
    try {
      const found = await current
      if (request.current === current) setPreview(found)
    } catch (reason) {
      if (request.current === current) setError(reason instanceof Error ? reason.message : String(reason))
    } finally {
      if (request.current === current) {
        request.current = null
        setChecking(false)
      }
    }
  }
  const update = ({ plan }: RustUpdatePreview) => run({
    preview: () => Promise.resolve(plan),
    install: () => updateRustDependencies(sessionId, crate.module, words(only), true),
    confirmLabel: 'Update',
    initialFocus: 'confirm',
    done: 'The dependencies are updated.',
    onDone: reset,
  })

  const changes = preview?.changes ?? []
  return (
    <>
      <form className="flex items-center gap-2 border-b border-border-1 px-3 py-2" onSubmit={(event) => { event.preventDefault(); if (!checking && !disabled) void check() }}>
        <input aria-label="Crates" value={only} onChange={(event) => { setOnly(event.target.value); reset() }} placeholder="Every crate, or some names" className="gs-input min-w-0 flex-1 font-mono text-[11px]" spellCheck={false} />
        {checking
          ? <CodeStudioButton key="stop" small onClick={reset}>Stop</CodeStudioButton>
          : <CodeStudioButton key="check" type="submit" small disabled={disabled}>Check for Updates</CodeStudioButton>}
      </form>
      {checking && <ToolLoadingRow>Checking for updates…</ToolLoadingRow>}
      {error && <div className="px-3 py-2"><CodeStudioAlert><pre className="gs-mono max-h-48 overflow-auto whitespace-pre-wrap">{error}</pre></CodeStudioAlert></div>}
      {preview && changes.length === 0 && <p role="status" className="px-3 py-3 text-[11px] text-text-3">Everything is up to date.</p>}
      {preview && changes.length > 0 && (
        <>
          <div className="gs-list max-h-[50vh] overflow-auto">
            {changes.map((item) => (
              <div key={`${item.action}:${item.crate}:${item.from}:${item.to}`} className="gs-list-row">
                <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-text-1" title={item.crate}>{item.crate}</span>
                <span className="font-mono text-[11px] text-text-3">{[item.from, item.to].filter(Boolean).join(' → ')}</span>
                <span className="gs-badge">{item.action}</span>
              </div>
            ))}
          </div>
          <div className="flex justify-end border-t border-border-1 px-3 py-2">
            <CodeStudioButton small variant="primary" disabled={disabled} onClick={() => update(preview)}>{`Update ${changes.length} ${changes.length === 1 ? 'Crate' : 'Crates'}…`}</CodeStudioButton>
          </div>
        </>
      )}
    </>
  )
}

function DocPane({ sessionId, crate, disabled, run, ready, onReady }: PaneProps & { ready: boolean; onReady: () => void }) {
  const [withDependencies, setWithDependencies] = useState(false)
  const [error, setError] = useState('')
  const build = () => run({
    preview: () => previewRustDoc(sessionId, crate.module, withDependencies),
    install: () => runRustDoc(sessionId, crate.module, withDependencies, true),
    confirmLabel: 'Build',
    initialFocus: 'confirm',
    done: 'The documentation is ready: open it from Build Documentation.',
    onDone: onReady,
  })
  const openPage = async () => {
    setError('')
    try {
      openExternal(await getRustDocPage(sessionId, crate.module))
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : String(reason))
    }
  }
  return (
    <div className="flex flex-col gap-2 px-3 py-3">
      <div className="flex items-center gap-2">
        <label className="flex flex-1 items-center gap-2 text-[11px] text-text-2">
          <input type="checkbox" aria-label="Include the dependencies" checked={withDependencies} onChange={(event) => setWithDependencies(event.target.checked)} /> Include the dependencies
        </label>
        {ready && <CodeStudioButton small icon={ExternalLink} onClick={() => void openPage()}>Open in Browser</CodeStudioButton>}
        <CodeStudioButton small variant="primary" disabled={disabled} onClick={build}>Build…</CodeStudioButton>
      </div>
      {error && <CodeStudioAlert>{error}</CodeStudioAlert>}
    </div>
  )
}
