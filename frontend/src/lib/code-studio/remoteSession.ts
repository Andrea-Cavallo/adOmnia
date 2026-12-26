/** Desktop ids of Remote SSH sessions start with this prefix (internal/remotessh/client). */
export const REMOTE_SESSION_PREFIX = 'ssh~'

/** The connection of a remote session, null for one of this computer. */
export function connectionOf(sessionId: string): string | null {
  return isRemoteSessionId(sessionId) ? sessionId.split('~')[1] || null : null
}

export function isRemoteSessionId(value: unknown): value is string {
  return typeof value === 'string' && value.startsWith(REMOTE_SESSION_PREFIX)
}

/** Key for per-project local storage: the same path on a server and on this computer are two projects. */
export function projectStorageKey(sessionId: string, projectPath: string): string {
  return isRemoteSessionId(sessionId) ? `${REMOTE_SESSION_PREFIX}${sessionId.split('~')[1]}:${projectPath}` : projectPath
}

/** projectStorageKey of an open project, for what the desktop remembers about it (histories, marks). */
export function sessionStorageKey(session: { id: string; project: { realPath: string } }): string {
  return projectStorageKey(session.id, session.project.realPath)
}

/** The projects on this computer: a folder of this computer must never match the same path on a server. */
export function localSessions<T extends { id: string }>(sessions: readonly T[]): T[] {
  return sessions.filter((session) => !isRemoteSessionId(session.id))
}

/** Name of an open project in a list; its place follows when the name alone does not tell it apart. */
export function sessionMenuLabel(session: NamedSession, sessions: readonly NamedSession[], host?: string): string {
  const { name, rootPath } = session.project
  if (isRemoteSessionId(session.id)) return `${name} · SSH · ${host ?? session.id.split('~')[1]} · ${rootPath}`
  return sessions.some((other) => other.id !== session.id && other.project.name === name) ? `${name} · ${rootPath}` : name
}

interface NamedSession { id: string; project: { name: string; rootPath: string } }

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
