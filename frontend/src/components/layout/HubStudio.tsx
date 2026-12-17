import { GitBranch, Layers } from 'lucide-react'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioVCSStore } from '@/stores/codeStudioVcs'
import { useEnvironmentsStore } from '@/stores/environments'
import { APP_VERSION } from '@/lib/buildInfo'

export function Build({ italian }: { italian: boolean }) {
  const build = useCodeStudioStore(s => s.executions.findLast(e => e.sessionId === s.activeSessionId && e.kind === 'build'))
  if (!build) return <><strong>—</strong><small>{italian ? 'Nessuna build' : 'No build yet'}</small></>
  return <><strong title={build.status}>{build.status}</strong><small title={build.command}>{build.command}</small></>
}

export function HubContext() {
  const id = useCodeStudioStore(s => s.activeSessionId)
  const branch = useCodeStudioVCSStore(s => id && s.status[id]?.branch)
  const env = useEnvironmentsStore(s => s.environments.find(e => e.id === s.activeEnvId)?.name)
  return <div className="hub-context">
    <span>adOmnia {APP_VERSION}</span>
    {branch && <span><GitBranch size={16} />{branch}</span>}
    {env && <span><Layers size={16} />{env}</span>}
  </div>
}
