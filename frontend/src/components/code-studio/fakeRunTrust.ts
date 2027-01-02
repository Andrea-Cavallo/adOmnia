/** Fake Run legge la funzione con il language server, che parte solo in un progetto fidato. */
import { useCodeStudioStore } from '@/stores/codeStudio'

/** Aspettare il language server non serve: senza questo permesso non parte. */
export const NEEDS_TRUST = 'Fake Run reads the function with the language server, and it starts only in a project you trust. Trust this project, then try again.'

const trustedIn = ({ sessions }: Pick<ReturnType<typeof useCodeStudioStore.getState>, 'sessions'>, sessionId: string): boolean =>
  sessions.some(({ id, project }) => id === sessionId && project.authorization === 'tooling-permitted')

export const isTrusted = (sessionId: string): boolean => trustedIn(useCodeStudioStore.getState(), sessionId)
export const useTrusted = (sessionId: string): boolean => useCodeStudioStore((state) => trustedIn(state, sessionId))
