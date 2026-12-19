import { useEnvironmentsStore } from '@/stores/environments'
import { useHostsStore } from '@/stores/hosts'
import { EnvBar } from '@/components/environment/EnvBar'
import { HostBar } from '@/components/hosts/HostBar'

import { Layers3, Server } from 'lucide-react'
import './workspaceContext.css'
export function WorkspaceContextPickers() {
  const env = useEnvironmentsStore()
  const hosts = useHostsStore()
  return <div className="api-context-footer">
    <div>
      <Layers3 size={15} aria-hidden="true" />
      <EnvBar
        compact
        environments={env.environments}
        activeEnvId={env.activeEnvId}
        onSetActive={env.setActiveEnv}
        onAdd={(name) => env.addEnvironment(name)}
        onDelete={env.deleteEnvironment}
        onRename={env.renameEnvironment}
        onUpdateVars={env.updateVariables}
        onSetPrivate={env.setEnvironmentPrivate}
      />
    </div>
    <div>
      <Server size={15} aria-hidden="true" />
      <HostBar
        compact
        profiles={hosts.profiles}
        activeProfileId={hosts.activeProfileId}
        onSetActive={hosts.setActiveProfile}
        onAdd={(name) => hosts.addProfile(name)}
        onDelete={hosts.deleteProfile}
        onRename={hosts.renameProfile}
        onUpdateEntries={hosts.updateEntries}
      />
    </div>
  </div>
}
