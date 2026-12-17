import { useState } from 'react'
import { Ban, Check, FileDiff, Plus, Undo2 } from 'lucide-react'
import type { GoIDEDependencyActionRequest, GoIDEDependencyState } from '@/lib/code-studio-api'
import { RenameGoModule } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { CodeStudioAlert, CodeStudioButton, CodeStudioField } from './CodeStudioModal'

/** Un'azione sul go.mod: comando mostrato nella conferma e richiesta strutturata per il backend. */
export interface GoModEdit {
  title: string
  command: string
  request: Pick<GoIDEDependencyActionRequest, 'action' | 'modulePath' | 'version'>
  danger?: boolean
}

interface CodeStudioGoModSettingsProps {
  state: GoIDEDependencyState
  running: boolean
  sessionId: string
  onRenamed: () => Promise<void>
  onEdit: (edit: GoModEdit) => void
}

/**
 * Editor visuale delle direttive di go.mod che non sono dipendenze: go, toolchain, module,
 * exclude e retract. Il cambio di modulo ha una propria anteprima multi-file.
 */
export function CodeStudioGoModSettings({ state, running, onEdit, sessionId, onRenamed }: CodeStudioGoModSettingsProps) {
  const [goVersion, setGoVersion] = useState(state.goVersion ?? '')
  const [toolchain, setToolchain] = useState(state.toolchain ?? '')
  const [modulePath, setModulePath] = useState(state.modulePath)
  const [preview, setPreview] = useState<Awaited<ReturnType<typeof RenameGoModule>> | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const rename = async () => {
    const target = modulePath.trim()
    if (busy || running || !target || target === state.modulePath) return
    const store = useCodeStudioStore.getState()
    if (store.activeSessionId !== sessionId) return
    const dirty = store.documents.find(item => item.document.sessionId === sessionId && item.dirty &&
      /(?:[.]go$|(?:^|[/\\])go[.](?:mod|work)$)/.test(item.document.relativePath))
    if (dirty) {
      setError(`Save changes in ${dirty.document.relativePath} before renaming the module.`)
      return
    }
    setBusy(true)
    setError('')
    try {
      const result = await RenameGoModule(sessionId, state.moduleDirectory, state.modulePath, target, preview?.digest ?? '')
      if (!preview) {
        setPreview(result)
        return
      }
      setPreview(null)
      setNotice(`Renamed module and updated ${result.imports} imports in ${result.files.length} files.`)
      if (useCodeStudioStore.getState().activeSessionId === sessionId) {
        await Promise.all([store.refreshProject(), onRenamed()])
      }
    } catch (reason) {
      setPreview(null)
      setError(String(reason))
    } finally {
      setBusy(false)
    }
  }
  const [excludePath, setExcludePath] = useState('')
  const [excludeVersion, setExcludeVersion] = useState('')
  const [retract, setRetract] = useState('')
  const [synced, setSynced] = useState({ goVersion: state.goVersion, toolchain: state.toolchain, modulePath: state.modulePath })
  if (synced.goVersion !== state.goVersion || synced.toolchain !== state.toolchain || synced.modulePath !== state.modulePath) {
    setSynced({ goVersion: state.goVersion, toolchain: state.toolchain, modulePath: state.modulePath })
    setGoVersion(state.goVersion ?? '')
    setToolchain(state.toolchain ?? '')
    setModulePath(state.modulePath)
    setPreview(null)
  }

  const directive = (label: string, value: string, current: string, placeholder: string, setValue: (value: string) => void, edit: () => GoModEdit, hint?: string) => (
    <div className="flex items-end gap-2">
      <CodeStudioField label={label} hint={hint} className="flex-1">
        <input value={value} onChange={(event) => setValue(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter' && value.trim() && value.trim() !== current && !running) onEdit(edit()) }} placeholder={placeholder} className="gs-input gs-mono" />
      </CodeStudioField>
      <CodeStudioButton variant="secondary" icon={Check} disabled={running || !value.trim() || value.trim() === current} onClick={() => onEdit(edit())}>Apply</CodeStudioButton>
    </div>
  )

  return (
    <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto">
      <form className="flex items-end gap-2" onSubmit={(event) => { event.preventDefault(); void rename() }}>
        <CodeStudioField label="Module path" hint="Updates go.mod, Go imports and references in other workspace modules." className="flex-1">
          <input aria-label="Module path" onKeyDown={event => {
            if (event.key === 'Enter' && preview) event.preventDefault()
          }} value={modulePath} disabled={busy} onChange={event => {
            setModulePath(event.target.value)
            setPreview(null)
            setNotice('')
            setError('')
          }} className="gs-input gs-mono" />
        </CodeStudioField>
        <CodeStudioButton type="submit" variant="primary" icon={FileDiff} loading={busy} disabled={running || busy || !modulePath.trim() || modulePath.trim() === state.modulePath}>
          {preview ? 'Rename and update imports' : 'Preview rename'}
        </CodeStudioButton>
      </form>
      {error && <CodeStudioAlert>{error}</CodeStudioAlert>}
      {notice && <p role="status" className="gs-hint">{notice}</p>}
      {preview && <section className="gs-surface p-3">
        <p className="gs-mono break-all">{state.modulePath} → {modulePath.trim()}</p>
        <p className="gs-hint">This will save {preview.files.length} files and update {preview.imports} imports on disk.</p>
        <ul className="gs-mono max-h-32 overflow-auto text-xs">{preview.files.map(file => <li key={file}>{file}</li>)}</ul>
      </section>}
      <div className="grid grid-cols-2 gap-3">
        {directive('Go version', goVersion, state.goVersion ?? '', '1.24', setGoVersion, () => ({
          title: 'Change Go version?', command: `go mod edit -go=${goVersion.trim()}`, request: { action: 'goversion', modulePath: '', version: goVersion.trim() },
        }))}
        {directive('Toolchain', toolchain, state.toolchain ?? '', 'go1.24.3 or none', setToolchain, () => ({
          title: 'Change toolchain directive?', command: `go mod edit -toolchain=${toolchain.trim()}`, request: { action: 'toolchain', modulePath: '', version: toolchain.trim() },
        }))}
      </div>

      <section className="flex flex-col gap-1.5">
        <h3 className="gs-label">Exclude</h3>
        <div className="gs-list">
          {state.excludes.length === 0 && <div className="gs-list-empty">No excluded module versions.</div>}
          {state.excludes.map((exclude) => (
            <div key={`${exclude.path}@${exclude.version}`} className="gs-list-row">
              <span className="gs-mono min-w-0 flex-1 truncate text-text-1">{exclude.path} <span className="text-text-4">{exclude.version}</span></span>
              <CodeStudioButton small variant="ghost" icon={Undo2} disabled={running} onClick={() => onEdit({ title: 'Remove exclude?', command: `go mod edit -dropexclude=${exclude.path}@${exclude.version}`, request: { action: 'dropexclude', modulePath: exclude.path, version: exclude.version } })}>Remove</CodeStudioButton>
            </div>
          ))}
        </div>
        <div className="flex items-end gap-2">
          <input value={excludePath} onChange={(event) => setExcludePath(event.target.value)} placeholder="example.com/lib" aria-label="Module to exclude" className="gs-input gs-mono flex-1" />
          <input value={excludeVersion} onChange={(event) => setExcludeVersion(event.target.value)} placeholder="v1.2.3" aria-label="Version to exclude" className="gs-input gs-mono w-32" />
          <CodeStudioButton variant="secondary" icon={Ban} disabled={running || !excludePath.trim() || !excludeVersion.trim()} onClick={() => onEdit({ title: 'Exclude module version?', command: `go mod edit -exclude=${excludePath.trim()}@${excludeVersion.trim()}`, request: { action: 'exclude', modulePath: excludePath.trim(), version: excludeVersion.trim() } })}>Exclude</CodeStudioButton>
        </div>
      </section>

      <section className="flex flex-col gap-1.5">
        <h3 className="gs-label">Retract <span className="font-normal text-text-4">— versions of this module that users should not pick</span></h3>
        <div className="gs-list">
          {state.retracts.length === 0 && <div className="gs-list-empty">No retracted versions.</div>}
          {state.retracts.map((item) => {
            const value = item.low === item.high ? item.low : `[${item.low},${item.high}]`
            return (
              <div key={value} className="gs-list-row">
                <div className="min-w-0 flex-1">
                  <div className="gs-mono truncate text-text-1">{value}</div>
                  {item.rationale && <div className="mt-0.5 truncate text-[11.5px] text-text-4">{item.rationale}</div>}
                </div>
                <CodeStudioButton small variant="ghost" icon={Undo2} disabled={running} onClick={() => onEdit({ title: 'Remove retraction?', command: `go mod edit -dropretract=${value}`, request: { action: 'dropretract', modulePath: '', version: value } })}>Remove</CodeStudioButton>
              </div>
            )
          })}
        </div>
        <div className="flex items-end gap-2">
          <input value={retract} onChange={(event) => setRetract(event.target.value)} placeholder="v1.0.1 or [v1.0.0,v1.0.5]" aria-label="Version to retract" className="gs-input gs-mono flex-1" />
          <CodeStudioButton variant="secondary" icon={Plus} disabled={running || !retract.trim()} onClick={() => onEdit({ title: 'Retract version?', command: `go mod edit -retract=${retract.trim()}`, request: { action: 'retract', modulePath: '', version: retract.trim() } })}>Retract</CodeStudioButton>
        </div>
      </section>

      <div className="flex items-center gap-2 border-t border-border-1 pt-3">
        <CodeStudioButton variant="secondary" icon={FileDiff} disabled={running} onClick={() => onEdit({ title: 'Preview go mod tidy?', command: 'go mod tidy -diff', request: { action: 'tidydiff', modulePath: '', version: '' } })}>Preview tidy</CodeStudioButton>
        <span className="gs-hint">Shows what go mod tidy would change in go.mod and go.sum without touching them (Go 1.23+).</span>
      </div>
    </div>
  )
}
