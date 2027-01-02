/** Progetti in cui il debugger parte per un altro pannello, che resta in vista al suo posto. */
const waiting = new Set<string>()

/** Il prossimo avvio del debugger in questo progetto non cambia il pannello. */
export const startDebuggerBehind = (sessionId: string): void => { waiting.add(sessionId) }

/** Vale per un solo avvio. Restituisce se era stato chiesto. */
export const endDebuggerBehind = (sessionId: string): boolean => waiting.delete(sessionId)
