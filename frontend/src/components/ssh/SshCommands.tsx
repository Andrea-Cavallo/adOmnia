import { useEffect, useState } from 'react'
import { CornerDownLeft, Pencil, Play, Trash2 } from 'lucide-react'
import { Command } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/sshstudio/models'
import { Button } from '@/components/ui/button'
import { terminalHandle } from '@/components/code-studio/CodeStudioTerminalView'
import { writeGoIDETerminal } from '@/lib/code-studio-api'
import { confirm } from '@/lib/confirmDialog'
import { SSH, errorText } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'
import { FIELD } from './HostForm'

/** Saved commands for the focused terminal, or for all the ones side by side. */
export function SshCommands({ active, visible }: { active?: string; visible: string[] }) {
  const tr = useUiTranslation()
  const [commands, setCommands] = useState<Command[]>([])
  const [draft, setDraft] = useState(() => new Command())
  const [everywhere, setEverywhere] = useState(false)
  const [error, setError] = useState('')
  const attempt = async (work: () => Promise<Command[] | null>) => {
    setError('')
    try { setCommands((await work()) ?? []) } catch (reason) { setError(errorText(reason)) }
  }
  useEffect(() => { SSH.Commands().then((saved) => setCommands(saved ?? [])).catch((reason) => setError(errorText(reason))) }, [])

  const targets = everywhere && visible.length > 1 ? visible : active ? [active] : []
  const send = (text: string, run: boolean) => {
    setError('')
    for (const id of targets) {
      terminalHandle(id)?.paste(text)
      if (run) writeGoIDETerminal(id, '\r').catch((reason) => setError(errorText(reason)))
    }
  }
  const remove = async (command: Command) => {
    if (await confirm({ title: tr('Delete this command?'), message: command.name, confirmLabel: tr('Delete'), variant: 'danger' })) await attempt(() => SSH.DeleteCommand(command.id))
  }
  return (
    <aside aria-label={tr('Saved commands')} className="flex w-72 shrink-0 flex-col border-l border-border-1 bg-surface-1 text-xs">
      {visible.length > 1 && <label className="flex items-center gap-1.5 border-b border-border-1 px-3 py-2 text-text-2"><input type="checkbox" checked={everywhere} onChange={(event) => setEverywhere(event.target.checked)} />{tr('Send to all the terminals side by side')}</label>}
      <ul className="min-h-0 flex-1 overflow-auto p-1">
        {commands.length === 0 && <li className="p-2 text-text-3">{tr('No saved commands yet.')}</li>}
        {commands.map((command) => (
          <li key={command.id} className="group flex items-center rounded hover:bg-surface-2">
            <button type="button" disabled={!targets.length} title={`${tr('Insert without running')}\n\n${command.text}`} onClick={() => send(command.text, false)} className="min-w-0 flex-1 px-2 py-1.5 text-left disabled:opacity-50">
              <span className="block truncate">{command.name}</span><span className="block truncate font-mono text-[10px] text-text-3">{command.text}</span>
            </button>
            <button type="button" disabled={!targets.length} title={tr('Run')} aria-label={`${tr('Run')} ${command.name}`} onClick={() => send(command.text, true)} className="p-1 text-text-3 hover:text-success disabled:opacity-40"><Play size={12} /></button>
            <button type="button" title={tr('Edit')} aria-label={`${tr('Edit')} ${command.name}`} onClick={() => setDraft(command)} className="p-1 text-text-3 hover:text-text-1"><Pencil size={12} /></button>
            <button type="button" title={tr('Delete')} aria-label={`${tr('Delete')} ${command.name}`} onClick={() => void remove(command)} className="p-1 pr-2 text-text-3 hover:text-error"><Trash2 size={12} /></button>
          </li>
        ))}
      </ul>
      {error && <p role="alert" className="border-t border-error/30 bg-error/10 px-3 py-2 text-error">{error}</p>}
      <form className="flex flex-col gap-2 border-t border-border-1 p-2" onSubmit={(event) => { event.preventDefault(); void attempt(async () => { const all = await SSH.SaveCommand(draft); setDraft(new Command()); return all }) }}>
        <input required value={draft.name} onChange={(event) => setDraft(new Command({ ...draft, name: event.target.value }))} placeholder={tr('Name')} aria-label={tr('Name')} className={FIELD} />
        <textarea required rows={3} value={draft.text} onChange={(event) => setDraft(new Command({ ...draft, text: event.target.value }))} placeholder="df -h" aria-label={tr('Command')} spellCheck={false} className={`${FIELD} h-auto resize-y py-1.5 font-mono`} />
        <p className="text-[10px] text-text-3">{tr('Saved as plain text on this computer: no passwords here.')}</p>
        <div className="flex gap-1"><Button type="submit" size="sm"><CornerDownLeft size={12} className="mr-1" />{tr(draft.id ? 'Save' : 'Add command')}</Button>
          {draft.id && <Button type="button" size="sm" variant="ghost" onClick={() => setDraft(new Command())}>{tr('Cancel')}</Button>}</div>
      </form>
    </aside>
  )
}
