/** Desktop ids of Remote SSH sessions start with this prefix (internal/remotessh/client). */
export const REMOTE_SESSION_PREFIX = 'ssh~'

export function isRemoteSessionId(value: unknown): value is string {
  return typeof value === 'string' && value.startsWith(REMOTE_SESSION_PREFIX)
}

/** Key for per-project local storage: the same path on a server and on this computer are two projects. */
export function projectStorageKey(sessionId: string, projectPath: string): string {
  return isRemoteSessionId(sessionId) ? `${REMOTE_SESSION_PREFIX}${sessionId.split('~')[1]}:${projectPath}` : projectPath
}

/**
 * Repository path of a session, as the Git API takes it. On a server it carries the session
 * (`ssh~<connection>~<session>:/path`), so it can never be read as a folder of this computer.
 */
export function sessionRepoPath(sessionId: string, root: string): string {
  return root && isRemoteSessionId(sessionId) ? `${sessionId}:${root}` : root
}

/** Splits a path made by sessionRepoPath; a local path has no session. */
export function splitRepoPath(path: string): { sessionId: string | null; root: string } {
  const end = isRemoteSessionId(path) ? path.indexOf(':') : -1
  return end < 0 ? { sessionId: null, root: path } : { sessionId: path.slice(0, end), root: path.slice(end + 1) }
}
