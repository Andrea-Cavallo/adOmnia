import { useEffect, useState } from 'react'
import { Link2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { agentSpace, type Project } from '@/lib/agent-space-api'
import { availableRefs, missingRefs, REF_KINDS, relink, savedRefs, type RefKind, type RefLists } from '@/lib/projectRefs'
import { useAgentSpaceStore } from '@/stores/agentSpace'
import { FIELD, type Say } from './agentUi'

const LABELS: Record<RefKind, [string, string]> = {
  collections: ['Raccolte API', 'API collections'], environments: ['Ambienti', 'Environments'], brokers: ['Connessioni broker', 'Broker connections'], databases: ['Connessioni database', 'Database connections'],
}

/** The collections, environments and connections of a project; the ones that disappeared can be relinked. */
export function ProjectRefs({ say, project }: { say: Say; project: Project }) {
  const { run, syncRunning } = useAgentSpaceStore()
  const [available, setAvailable] = useState<RefLists | null>(null)
  const [draft, setDraft] = useState<RefLists | null>(null)
  const saved = savedRefs(project.refs)
  useEffect(() => {
    let alive = true
    void availableRefs().then((found) => { if (alive) setAvailable(found) }, () => undefined)
    return () => { alive = false }
  }, [project.id])
  const count = REF_KINDS.reduce((sum, kind) => sum + saved[kind].length, 0)
  const lost = available ? missingRefs(saved, available).length : 0
  const open = () => run(async () => { setAvailable(await availableRefs()); setDraft(saved) })
  const save = () => run(async () => { if (draft) await agentSpace.SetProjectRefs(project.id, draft); setDraft(null); await syncRunning() })
  return (
    <>
      <Button variant="ghost" size="sm" className={lost ? 'text-warning' : undefined} onClick={() => void open()}><Link2 size={12} />{lost ? say(`${lost} da ricollegare`, `${lost} to relink`) : `${say('Collegamenti', 'Links')} (${count})`}</Button>
      {draft && available && (
        <DialogOverlay open onClose={() => setDraft(null)}>
          <DialogContent size="sm">
            <DialogHeader><h2 className="text-sm font-semibold text-text-1">{say('Collegamenti del progetto', 'Project links')}</h2></DialogHeader>
            <DialogBody className="flex max-h-[60vh] flex-col gap-3 overflow-auto">
              <p className="text-[11px] text-text-3">{say('Il progetto salva solo i riferimenti: le credenziali restano nei loro moduli.', 'The project stores references only: credentials stay in their modules.')}</p>
              {missingRefs(draft, available).map(({ kind, ref }) => (
                <label key={`${kind}-${ref.id}`} className="flex flex-col gap-1 text-[11px] text-warning">{say(...LABELS[kind])}: {say(`"${ref.name}" manca`, `"${ref.name}" is missing`)}
                  <select className={FIELD} value="" onChange={(event) => setDraft(relink(draft, kind, ref.id, available[kind].find((entry) => entry.id === event.target.value) ?? null))}>
                    <option value="">{say('Ricollega a…', 'Relink to…')}</option>
                    {available[kind].map((entry) => <option key={entry.id} value={entry.id}>{entry.name}</option>)}
                    <option value="-">{say('Togli il collegamento', 'Remove the link')}</option>
                  </select>
                </label>
              ))}
              {REF_KINDS.map((kind) => (
                <fieldset key={kind} className="flex flex-col gap-1 text-xs text-text-2"><legend className="pb-1 text-[11px] text-text-3">{say(...LABELS[kind])}</legend>
                  {available[kind].length === 0 && <span className="text-[11px] text-text-4">{say('Nessuna salvata in adOmnia.', 'None saved in adOmnia.')}</span>}
                  {available[kind].map((entry) => (
                    <label key={entry.id} className="flex items-center gap-2"><input type="checkbox" checked={draft[kind].some((ref) => ref.id === entry.id)} onChange={(event) => setDraft({ ...draft, [kind]: event.target.checked ? [...draft[kind], entry] : draft[kind].filter((ref) => ref.id !== entry.id) })} />{entry.name}</label>
                  ))}
                </fieldset>
              ))}
            </DialogBody>
            <DialogFooter><Button variant="ghost" size="sm" onClick={() => setDraft(null)}>{say('Annulla', 'Cancel')}</Button><Button size="sm" onClick={() => void save()}>{say('Salva', 'Save')}</Button></DialogFooter>
          </DialogContent>
        </DialogOverlay>
      )}
    </>
  )
}
