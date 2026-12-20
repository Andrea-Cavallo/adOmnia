import type { CSSProperties } from 'react'
import { cn } from '@/lib/utils'

const TONE: Record<string, string> = {
  Production: 'border-error/40 text-error',
  Staging: 'border-warning/40 text-warning',
  Test: 'border-accent/40 text-accent',
  Development: 'border-border-2 text-text-2',
  Local: 'border-border-2 text-text-3',
}

/** Colour cue for a connection environment, used on the compact engine rail. */
export function environmentStyle(name: string): CSSProperties {
  if (name === 'Production') return { boxShadow: 'inset 2px 0 0 var(--color-error)' }
  if (name === 'Staging') return { boxShadow: 'inset 2px 0 0 var(--color-warning)' }
  return {}
}

/** Compact environment label for Database Studio connections and the workspace header. */
export function EnvironmentBadge({ name }: { name: string }) {
  return (
    <span
      className={cn(
        'inline-flex items-center rounded border px-1.5 py-0.5 font-mono text-[10px] uppercase tracking-wide',
        TONE[name] ?? 'border-border-1 text-text-4',
      )}
      title={`Environment: ${name}`}
    >
      {name}
    </span>
  )
}
