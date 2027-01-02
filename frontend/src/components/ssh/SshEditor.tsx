import { useState } from 'react'
import { Editor } from '@monaco-editor/react'
import { TextFile } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/sshstudio/models'
import { Button } from '@/components/ui/button'
import { confirm } from '@/lib/confirmDialog'
import { applyAdomniaMonacoTheme, configureMonacoLoader, useAdomniaEditorTheme } from '@/lib/monacoSetup'
import { SSH, errorText } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'

configureMonacoLoader()

/** Edits a file of the server. Saving never overwrites a newer version without asking. */
export default function SshEditor({ host, file, onClose }: { host: string; file: TextFile; onClose: () => void }) {
  const tr = useUiTranslation()
  const theme = useAdomniaEditorTheme()
  const [saved, setSaved] = useState(file)
  const [text, setText] = useState(file.text)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const dirty = text !== saved.text
  const save = async () => {
    setBusy(true)
    setError('')
    const next = new TextFile({ ...saved, text })
    try {
      setSaved(await SSH.WriteText(host, next, false).catch(async (reason) => {
        if (!errorText(reason).includes('changed on the server')) throw reason
        if (!await confirm({ title: tr('The file changed on the server'), message: tr('Someone changed it after you opened it. Saving replaces their version with yours.'), confirmLabel: tr('Replace'), variant: 'danger' })) throw reason
        return SSH.WriteText(host, next, true)
      }))
    } catch (reason) { setError(errorText(reason)) }
    finally { setBusy(false) }
  }
  const close = async () => {
    if (!dirty || await confirm({ title: tr('Discard the changes?'), message: file.path, confirmLabel: tr('Discard'), variant: 'danger' })) onClose()
  }
  return (
    <div role="dialog" aria-label={file.path} className="absolute inset-0 z-20 flex flex-col bg-surface-0"
      onKeyDown={(event) => { if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 's') { event.preventDefault(); if (dirty && !busy) void save() } }}>
      <header className="flex items-center gap-2 border-b border-border-1 px-3 py-1.5 text-xs">
        <span className="min-w-0 flex-1 truncate font-mono">{file.path}{dirty && ' •'}</span>
        <Button size="sm" disabled={!dirty || busy} onClick={() => void save()}>{tr('Save')}</Button>
        <Button size="sm" variant="ghost" onClick={() => void close()}>{tr('Close')}</Button>
      </header>
      {error && <p role="alert" className="bg-error/10 px-3 py-2 text-xs text-error">{error}</p>}
      <div className="min-h-0 flex-1"><Editor path={`ssh://${host}${file.path}`} theme={theme} beforeMount={applyAdomniaMonacoTheme} value={text} onChange={(value) => setText(value ?? '')}
        options={{ automaticLayout: true, minimap: { enabled: false }, fontSize: 13, scrollBeyondLastLine: false }} /></div>
    </div>
  )
}
