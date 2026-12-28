export type Say = (it: string, en: string) => string

export const FIELD = 'h-8 w-full rounded border border-border-2 bg-surface-0 px-2 text-xs text-text-1 outline-none focus:border-accent'
export const FULL_MINUTES = [15, 60, 240]

export function profileLabel(profile: string, say: Say): string {
  switch (profile) {
    case 'read': return say('Sola lettura', 'Read-only')
    case 'write': return say('Scrittura', 'Write')
    case 'full': return say('Accesso completo', 'Full access')
    default: return say('Permessi della CLI', 'The CLI’s own permissions')
  }
}
