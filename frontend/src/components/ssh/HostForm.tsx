import { useEffect, useState } from 'react'
import { Profile } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'
import { Button } from '@/components/ui/button'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { SSH, errorText, parseTags } from '@/lib/ssh-studio-api'
import { pickFile } from '@/lib/fileDialogs'
import { useUiTranslation } from '@/lib/uiI18n'

export const FIELD = 'h-8 w-full rounded border border-border-2 bg-surface-0 px-2 text-xs text-text-1 outline-none focus:border-accent'
const LABEL = 'flex flex-col gap-1 text-[11px] text-text-3'

interface HostFormProps { profile: Profile; groups: string[]; onSave: (profile: Profile, password?: string) => Promise<void>; onClose: () => void }

export function HostForm({ profile, groups, onSave, onClose }: HostFormProps) {
  const tr = useUiTranslation()
  const [draft, setDraft] = useState(profile)
  const [tags, setTags] = useState((profile.tags ?? []).join(', '))
  const [saved, setSaved] = useState(false) // a password is kept for this host
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  useEffect(() => { if (profile.id) SSH.HasPassword(profile.id).then(setSaved).catch((reason) => setError(errorText(reason))) }, [profile.id])
  const set = (change: Partial<Profile>) => setDraft((current) => new Profile({ ...current, ...change }))
  const submit = async () => {
    try { await onSave(new Profile({ ...draft, name: draft.name.trim(), host: draft.host?.trim(), user: draft.user?.trim(), group: draft.group?.trim(), tags: parseTags(tags) }), password) } catch (reason) { setError(errorText(reason)) }
  }
  return (
    <DialogOverlay open onClose={onClose}>
      <DialogContent>
        <DialogHeader>{tr(profile.id ? 'Edit host' : 'New host')}</DialogHeader>
        <form onSubmit={(event) => { event.preventDefault(); void submit() }}>
          <DialogBody>
            <div className="flex flex-col gap-3">
              {draft.alias ? <p className="font-mono text-xs text-text-2">~/.ssh/config · {draft.alias}</p> : (
                <div className="grid grid-cols-[1fr_8rem_5rem] gap-2">
                  <label className={LABEL}>{tr('Host')}<input autoFocus required value={draft.host ?? ''} onChange={(event) => set({ host: event.target.value })} placeholder="server.example.com" className={FIELD} /></label>
                  <label className={LABEL}>{tr('User')}<input value={draft.user ?? ''} onChange={(event) => set({ user: event.target.value })} className={FIELD} /></label>
                  <label className={LABEL}>{tr('Port')}<input inputMode="numeric" value={draft.port || ''} placeholder="22" onChange={(event) => set({ port: Number(event.target.value.replace(/\D/g, '')) })} className={FIELD} /></label>
                </div>
              )}
              <div className="grid grid-cols-2 gap-2">
                <label className={LABEL}>{tr('Name')}<input value={draft.name} onChange={(event) => set({ name: event.target.value })} className={FIELD} /></label>
                <label className={LABEL}>{tr('Group')}<input list="ssh-groups" value={draft.group ?? ''} onChange={(event) => set({ group: event.target.value })} className={FIELD} /></label>
                <datalist id="ssh-groups">{groups.map((group) => <option key={group} value={group} />)}</datalist>
              </div>
              <div className="flex items-end gap-2">
                <label className={`${LABEL} flex-1`}>{tr('Tags (separated by commas)')}<input value={tags} onChange={(event) => setTags(event.target.value)} className={FIELD} /></label>
                <label className={LABEL}>{tr('Color')}<input type="color" value={draft.color || '#888888'} onChange={(event) => set({ color: event.target.value })} className="h-8 w-12 cursor-pointer rounded border border-border-2 bg-surface-1 p-1" /></label>
                {draft.color && <Button type="button" variant="ghost" onClick={() => set({ color: '' })}>{tr('No color')}</Button>}
              </div>
              <div className="flex items-end gap-2">
                <label className={`${LABEL} flex-1`}>{tr('Private key (optional)')}<input value={draft.identityFile ?? ''} placeholder="~/.ssh/id_ed25519" onChange={(event) => set({ identityFile: event.target.value })} className={`${FIELD} font-mono`} /></label>
                <Button type="button" variant="ghost" onClick={() => void pickFile(tr('Private key (optional)')).then((path) => { if (path) set({ identityFile: path }) })}>{tr('Browse…')}</Button>
              </div>
              <div className="flex items-end gap-2">
                <label className={`${LABEL} flex-1`}>{tr('Password to keep (optional)')}<input type="password" autoComplete="new-password" value={password} placeholder={saved ? tr('Saved. Type to replace it.') : ''} onChange={(event) => setPassword(event.target.value)} className={FIELD} /></label>
                {saved && <Button type="button" variant="ghost" onClick={() => void SSH.SetPassword(profile.id, '').then(() => setSaved(false)).catch((reason) => setError(errorText(reason)))}>{tr('Forget')}</Button>}
              </div>
              <p className="text-[11px] text-text-3">{tr('Left empty, the password is asked at each sign-in. A kept one is encrypted on this computer, sent only to this address and user, and never exported. Passphrases and codes are never saved.')}</p>
              <label className="flex items-start gap-2 text-xs text-text-2"><input type="checkbox" className="mt-0.5" checked={!!draft.terminalOnly} onChange={(event) => set({ terminalOnly: event.target.checked })} />
                <span>{tr('Terminal only')}<span className="block text-[11px] text-text-3">{tr('For bastions and appliances that refuse files, tunnels and commands: nothing but terminals is asked of them.')}</span></span></label>
              {error && <p role="alert" className="text-xs text-error">{error}</p>}
            </div>
          </DialogBody>
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={onClose}>{tr('Cancel')}</Button>
            <Button type="submit">{tr('Save')}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </DialogOverlay>
  )
}
