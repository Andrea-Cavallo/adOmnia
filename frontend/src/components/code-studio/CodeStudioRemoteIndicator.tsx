import { Server } from 'lucide-react'
import { connectionOfSession, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'

/** Persistent `SSH · host · root` chip for Remote SSH sessions; opens the connection panel. */
export function CodeStudioRemoteIndicator({ session }: { session: { id: string; project: { realPath?: string; rootPath?: string } } }) {
  const connectionId = connectionOfSession(session.id)
  const status = useRemoteSSHStore((state) => (connectionId ? state.statuses[connectionId] : undefined))
  if (!connectionId) return null
  const ready = status?.state === 'ready'
  const root = session.project.realPath || session.project.rootPath || ''
  return (
    <button type="button" onClick={() => void useRemoteSSHStore.getState().show('manage', connectionId)}
      title={ready ? 'Remote SSH connection: reconnect, disconnect, logs' : status?.error?.message ?? 'Remote SSH connection is not active'}
      className={`flex shrink-0 items-center gap-1.5 whitespace-nowrap rounded px-1.5 font-mono hover:bg-surface-2 ${ready ? 'text-accent' : 'text-danger'}`}>
      <Server size={12} aria-hidden="true" />
      SSH · {status?.label ?? connectionId} · {root}{ready ? '' : ` · ${status?.state ?? 'disconnected'}`}
    </button>
  )
}
