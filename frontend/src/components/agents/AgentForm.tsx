import { useEffect, useState } from 'react'
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogOverlay } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { agentSpace, discoverLocalServers, type LocalServer, type SpaceAbilities, type SpaceAgent, type SpaceProfile } from '@/lib/agent-space-api'
import { listHubAgents, type HubAgentCli } from '@/lib/hub-agent-api'
import { useAgentSpaceStore } from '@/stores/agentSpace'
import { FIELD, profileLabel, type Say } from './agentUi'

interface AgentFormProps { say: Say; agent: SpaceAgent | null; projectFolder: string; onClose: () => void }

/** New agent, or the model and folder of a stopped one. Nothing starts from here. */
export function AgentForm({ say, agent, projectFolder, onClose }: AgentFormProps) {
  const { current, apply, run, error } = useAgentSpaceStore()
  const [clis, setClis] = useState<HubAgentCli[]>([])
  const [servers, setServers] = useState<LocalServer[] | null>(null)
  const [abilities, setAbilities] = useState<SpaceAbilities | null>(null)
  const [name, setName] = useState(agent?.name ?? '')
  const [cli, setCli] = useState(agent?.cli ?? '')
  const [model, setModel] = useState(agent?.model ?? '')
  const [localUrl, setLocalUrl] = useState(agent?.localUrl ?? '')
  const [folder, setFolder] = useState(agent?.folder ?? '')
  const [profile, setProfile] = useState<string>(agent?.profile ?? '')

  useEffect(() => {
    let alive = true
    void listHubAgents().then((found) => {
      if (!alive) return
      const installed = found.filter((item) => item.path)
      setClis(installed)
      setCli((value) => value || installed[0]?.id || '')
    })
    discoverLocalServers().then((found) => { if (alive) setServers(found) }, () => { if (alive) setServers([]) })
    return () => { alive = false }
  }, [])
  useEffect(() => {
    if (!cli) return
    let alive = true
    void agentSpace.Abilities(cli).then((found) => { if (alive) setAbilities(found) })
    return () => { alive = false }
  }, [cli])

  const profiles = abilities?.profiles ?? []
  const chosenProfile = (profiles as string[]).includes(profile) ? profile : profiles[0] ?? ''
  const models = servers?.find((item) => item.baseUrl === localUrl)?.models ?? []
  const weak = models.find((item) => item.id === model)?.weakTools
  const local = abilities?.local ? localUrl : ''

  const submit = () => run(async () => {
    if (!current) return
    const saved = await agentSpace.SaveAgent(current.session.id, {
      id: agent?.id ?? '', name, cli, model: abilities?.model ? model.trim() : '', localUrl: local, folder,
      profile: chosenProfile as SpaceProfile, deny: agent?.deny ?? ['api', 'kafka'], conversation: '',
    })
    apply(saved)
    const added = saved.agents?.find(item => !current.session.agents?.some(previous => previous.id === item.id))
    if (added) useAgentSpaceStore.getState().setLayout({ active: added.id, view: 'tabs' })
    onClose()
  })
  const label = 'flex flex-col gap-1 text-[11px] text-text-3'
  return (
    <DialogOverlay open onClose={onClose}>
      <DialogContent size="sm">
        <DialogHeader><h2 className="text-sm font-semibold text-text-1">{agent ? say('Modifica agente', 'Edit agent') : say('Nuovo agente', 'New agent')}</h2></DialogHeader>
        <DialogBody className="flex flex-col gap-3">
          <label className={label}>{say('Nome', 'Name')}<input autoFocus className={FIELD} value={name} maxLength={80} onChange={(event) => setName(event.target.value)} /></label>
          <label className={label}>{say('Provider (CLI installate)', 'Provider (installed CLIs)')}
            <select className={FIELD} value={cli} onChange={(event) => { setCli(event.target.value); setLocalUrl(''); setModel('') }}>{clis.map((item) => <option key={item.id} value={item.id}>{item.name}</option>)}</select>
          </label>
          {abilities?.local && (
            <label className={label}>{say('Dove gira il modello', 'Where the model runs')}
              <select className={FIELD} value={localUrl} onChange={(event) => { setLocalUrl(event.target.value); setModel('') }}>
                <option value="">{say('Provider della CLI', 'The CLI’s own provider')}</option>
                {servers?.map((item) => <option key={item.baseUrl} value={item.baseUrl}>{say('Locale', 'Local')}: {item.name}</option>)}
                {localUrl && !servers?.some((item) => item.baseUrl === localUrl) && <option value={localUrl}>{localUrl} ({say('non risponde', 'not answering')})</option>}
              </select>
              {servers?.length === 0 && <span>{say('Nessun server locale risponde. Avvia Ollama o LM Studio e riapri questa finestra.', 'No local server answers. Start Ollama or LM Studio and reopen this dialog.')}</span>}
            </label>
          )}
          {abilities?.model && (
            <label className={label}>{say('Modello', 'Model')}
              {local
                ? <select className={FIELD} value={model} onChange={(event) => setModel(event.target.value)}><option value="">{say('Scegli…', 'Choose…')}</option>{models.map((item) => <option key={item.id} value={item.id}>{item.id}{item.weakTools ? ` · ${say('senza strumenti', 'no tools')}` : ''}</option>)}</select>
                : <input className={FIELD} value={model} placeholder={say('Predefinito della CLI', 'CLI default')} onChange={(event) => setModel(event.target.value)} />}
            </label>
          )}
          {local.includes(':11434') && <p className="text-[11px] text-text-3">{say('Un agente richiede un contesto ampio: in Ollama imposta “Context length” ad almeno 32k, altrimenti il modello rifiuta la prima richiesta.', 'An agent needs a large context: set “Context length” in Ollama to at least 32k, or the model refuses the first request.')}</p>}
          {weak && <p role="alert" className="text-[11px] text-warning">{say('Questo modello non supporta gli strumenti: non potrà usare adOmnia via MCP né modificare file.', 'This model does not support tools: it cannot use adOmnia over MCP or edit files.')}</p>}
          <div className={label}>{say('Cartella', 'Folder')}
            <div className="flex items-center gap-2">
              <span className="min-w-0 flex-1 truncate font-mono text-xs text-text-1" title={folder || projectFolder}>{folder || `${projectFolder} (${say('progetto', 'project')})`}</span>
              <Button variant="outline" size="sm" onClick={() => void run(async () => { const picked = await agentSpace.PickFolder(say('Cartella dell’agente', 'Agent folder')); if (picked) setFolder(picked) })}>{say('Cambia', 'Change')}</Button>
              {folder && <Button variant="ghost" size="sm" onClick={() => setFolder('')}>{say('Usa progetto', 'Use project')}</Button>}
            </div>
          </div>
          <label className={label}>{say('Permessi', 'Permissions')}
            <select className={FIELD} value={chosenProfile} onChange={(event) => setProfile(event.target.value)}>{profiles.map((item) => <option key={item} value={item}>{profileLabel(item, say)}</option>)}</select>
          </label>
          {error && <p role="alert" className="text-xs text-error">{error}</p>}
        </DialogBody>
        <DialogFooter>
          <Button variant="ghost" size="sm" onClick={onClose}>{say('Annulla', 'Cancel')}</Button>
          <Button size="sm" disabled={!name.trim() || !cli || (local !== '' && !model)} onClick={() => void submit()}>{agent ? say('Salva', 'Save') : say('Aggiungi', 'Add')}</Button>
        </DialogFooter>
      </DialogContent>
    </DialogOverlay>
  )
}
