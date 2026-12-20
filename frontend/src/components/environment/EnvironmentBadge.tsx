import type { CSSProperties } from 'react'
import { AlertTriangle } from 'lucide-react'
import { stageTone, type StageTone } from '@/lib/envMatrix'
import './environmentColors.css'

const colors: Record<StageTone, string> = {
  success: 'var(--color-success)',
  info: 'var(--color-warning)',
  warning: 'color-mix(in srgb, var(--color-warning) 45%, var(--color-error))',
  error: '#991b1b',
  accent: 'var(--color-text-4)',
}

export function environmentStyle(name: string): CSSProperties {
  return { '--environment-color': colors[stageTone(name)] } as CSSProperties
}

export function EnvironmentBadge({ name }: { name: string }) {
  return <span className="environment-badge" data-production={stageTone(name) === 'error'} style={environmentStyle(name)}>
    {stageTone(name) === 'error'
      ? <AlertTriangle size={12} aria-hidden="true" className="shrink-0" />
      : <span className="environment-dot" aria-hidden="true" />}
    <span className="truncate">{name}</span>
  </span>
}
