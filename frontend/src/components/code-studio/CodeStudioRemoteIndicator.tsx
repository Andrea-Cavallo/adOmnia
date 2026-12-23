import { Server } from 'lucide-react'
import { connectionOfSession, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { useRemoteToolsStore } from '@/stores/codeStudioRemoteTools'
import { projectHasGo } from '@/lib/code-studio/goProject'
import type { GoIDESession } from '@/lib/code-studio-api'

/** Persistent `SSH · host · root` chip for Remote SSH sessions; opens the connection panel. */
export function CodeStudioRemoteIndicator({ session }: { session: GoIDESession }) {
  const connectionId = connectionOfSession(session.id)
  const status = useRemoteSSHStore((state) => (connectionId ? state.statuses[connectionId] : undefined))
  const go = useRemoteToolsStore((state) => state.tools[session.id]?.find((tool) => tool.name === 'go'))
  if (!connectionId) return null
  const ready = status?.state === 'ready'
  const missingGo = ready && projectHasGo(session.project) && go?.available === false ? go : null
  const root = session.project.realPath || session.project.rootPath || ''
  return (
    <button type="button" onClick={() => void useRemoteSSHStore.getState().show('manage', connectionId)}
      title={missingGo ? `${missingGo.error} Click to install it or set its path.` : ready ? 'Remote SSH connection: reconnect, disconnect, logs' : status?.error?.message ?? 'Remote SSH connection is not active'}
      className={`flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-1.5 font-mono hover:bg-surface-2 ${missingGo ? 'text-warning' : ready ? 'text-accent' : 'text-danger'}`}>
      <Server size={12} aria-hidden="true" />
      SSH · {status?.label ?? connectionId} · {root}{ready ? '' : ` · ${status?.state ?? 'disconnected'}`}{missingGo ? ' · Go missing' : ''}
    </button>
  )
}
