import { Invoke } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh'
import { isRemoteSessionId, splitRepoPath } from './remoteSession'

export { REMOTE_SESSION_PREFIX, isRemoteSessionId } from './remoteSession'

/** The session a GoIDE call targets: its first argument, or that argument's `sessionId` field. */
export function sessionOfCall(args: readonly unknown[]): string | null {
  const first = args[0]
  if (typeof first === 'string') return first
  if (first && typeof first === 'object' && 'sessionId' in first) {
    const sessionId = (first as { sessionId?: unknown }).sessionId
    return typeof sessionId === 'string' ? sessionId : null
  }
  return null
}

/**
 * Local sessions call the generated binding unchanged. Remote sessions never run locally: the
 * desktop forwards allowlisted methods to the helper and refuses the rest with a reason.
 */
export function routeGoIDE<F extends (...args: never[]) => unknown>(method: string, local: F, args: Parameters<F>): ReturnType<F> {
  if (!isRemoteSessionId(sessionOfCall(args))) return local(...args) as ReturnType<F>
  return Invoke(method, args as unknown as unknown[]) as ReturnType<F>
}

/** GitSync calls name a repository, not a session: one on a server runs there, never on this computer. */
export function routeGitSync<F extends (...args: never[]) => unknown>(method: string, local: F, args: Parameters<F>): ReturnType<F> {
  const [repository, ...rest] = args as unknown as unknown[]
  const { sessionId, root } = typeof repository === 'string' ? splitRepoPath(repository) : { sessionId: null, root: '' }
  if (!sessionId) return local(...args) as ReturnType<F>
  return Invoke('RepoGit', [sessionId, root, method, rest]) as ReturnType<F>
}
