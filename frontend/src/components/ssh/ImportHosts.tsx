import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { pickFile } from '@/lib/fileDialogs'
import { SSH, errorText, type Profile } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'

/** Sessions of PuTTY and MobaXterm: the ones installed here, or an exported file. */
export function ImportHosts({ onDone, onClose }: { onDone: () => Promise<void>; onClose: () => void }) {
  const tr = useUiTranslation()
  const [found, setFound] = useState<Profile[] | null>(null)
  const [skipped, setSkipped] = useState<number[]>([])
  const [error, setError] = useState('')
  const show = (profiles: Profile[] | null) => { setFound(profiles ?? []); setSkipped([]) }
  useEffect(() => { SSH.FindImports('').then(show).catch((reason) => { setFound([]); setError(errorText(reason)) }) }, [])
  const attempt = async (work: () => Promise<unknown>) => {
    setError('')
    try { await work() } catch (reason) { setError(errorText(reason)) }
  }
  const fromFile = () => attempt(async () => {
    const path = await pickFile(tr('Choose an exported file'), 'PuTTY, MobaXterm', '*.reg;*.ini;*.mxtsessions')
    if (path) show(await SSH.FindImports(path))
  })
  const chosen = (found ?? []).filter((_, index) => !skipped.includes(index))
  return (
    <DialogOverlay open onClose={onClose}>
      <DialogContent>
        <DialogHeader>{tr('Import hosts from PuTTY or MobaXterm')}</DialogHeader>
        <DialogBody>
          <div className="flex flex-col gap-3 text-xs">
            <p className="text-text-3">{tr('Only SSH sessions are listed: name, address, user and folder. Passwords and .ppk keys are not imported: load the key in an agent, or convert it to OpenSSH with PuTTYgen.')}</p>
            {found?.length === 0 && <p>{tr('No new sessions found.')}</p>}
            {!!found?.length && <ul className="max-h-72 overflow-auto rounded border border-border-1">{found.map((profile, index) => (
              <li key={`${profile.name}:${profile.host}:${profile.user}:${profile.port}`}><label className="flex cursor-pointer items-center gap-2 px-2 py-1.5 hover:bg-surface-2">
                <input type="checkbox" checked={!skipped.includes(index)} onChange={(event) => setSkipped((items) => event.target.checked ? items.filter((item) => item !== index) : [...items, index])} />
                <span className="min-w-0 flex-1"><span className="block truncate">{profile.group && <span className="text-text-3">{profile.group} / </span>}{profile.name}</span>
                  <span className="block truncate font-mono text-[10px] text-text-3">{profile.user && `${profile.user}@`}{profile.host}{profile.port ? `:${profile.port}` : ''}</span></span>
              </label></li>
            ))}</ul>}
            <div><Button type="button" size="sm" variant="ghost" onClick={() => void fromFile()}>{tr('Choose an exported file')}…</Button></div>
            {error && <p role="alert" className="text-error">{error}</p>}
          </div>
        </DialogBody>
        <DialogFooter>
          <Button type="button" variant="ghost" onClick={onClose}>{tr('Cancel')}</Button>
          <Button type="button" disabled={!chosen.length} onClick={() => void attempt(async () => { await SSH.Import(chosen); await onDone() })}>{tr('Import')} ({chosen.length})</Button>
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}
