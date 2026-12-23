/** Desktop ids of Remote SSH sessions start with this prefix (internal/remotessh/client). */
export const REMOTE_SESSION_PREFIX = 'ssh~'

export function isRemoteSessionId(value: unknown): value is string {
  return typeof value === 'string' && value.startsWith(REMOTE_SESSION_PREFIX)
}

/** Key for per-project local storage: the same path on a server and on this computer are two projects. */
export function projectStorageKey(sessionId: string, projectPath: string): string {
  return isRemoteSessionId(sessionId) ? `${REMOTE_SESSION_PREFIX}${sessionId.split('~')[1]}:${projectPath}` : projectPath
}
