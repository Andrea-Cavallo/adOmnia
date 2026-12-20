import { lazy, Suspense, useMemo } from 'react'
import { useAppStore } from '@/stores/app'
import { useTabsStore } from '@/stores/tabs'
import type { HubProjectFallback } from './HubStudio'

// Code Studio stays lazy: its stores load only when the Hub needs the project card.
const Build = lazy(() => import('./HubStudio').then(m => ({ default: m.Build })))
const Services = lazy(() => import('./HubStudio').then(m => ({ default: m.Services })))
const ProjectCard = lazy(() => import('./HubStudio').then(m => ({ default: m.HubProjectCard })))

export function HubOverview({ now, italian, project }: { now: Date; italian: boolean; project: HubProjectFallback | null }) {
  const mock = useAppStore(s => s.mockRunning)
  const proxy = useAppStore(s => s.proxyRunning)
  const ws = useAppStore(s => s.websocketRunning)
  const sse = useAppStore(s => s.sseRunning)
  // adOmnia's own servers: shown apart, they are not the project's services.
  const tools = [mock && 'Mock', proxy && 'Proxy', ws && 'WebSocket', sse && 'SSE'].filter(Boolean)
  const history = useTabsStore(s => s.responseHistory)
  const day = now.toDateString()
  const hours = useMemo(() => {
    const counts = Array<number>(24).fill(0)
    for (const entry of history) {
      if (!entry.recordedAt) continue
      const time = new Date(entry.recordedAt)
      if (time.toDateString() === day) counts[time.getHours()]++
    }
    return counts
  }, [day, history])
  const peak = Math.max(1, ...hours)
  const current = now.getHours()
  const stats = <>
    <div><div>{italian ? 'Servizi del progetto' : 'Project Services'}
      <Suspense fallback={<strong>—</strong>}><Services italian={italian} /></Suspense>
      {tools.length > 0 && <small>{italian ? 'Strumenti adOmnia' : 'adOmnia tools'}: {tools.join(' · ')}</small>}</div></div>
    <div><div>{italian ? 'Richieste oggi' : 'Requests Today'}<strong>{hours.reduce((n, count) => n + count, 0)}</strong>
      <small>{italian ? 'Nella cronologia' : 'In history'}</small></div>
      {/* The last hours up to now light up in the signal color. */}
      <span className="hub-bars" aria-hidden="true">{hours.slice(0, current + 1).slice(-12).map((n, i, list) => <i key={i} data-recent={i >= list.length - 4 || undefined} style={{ height: Math.max(3, n / peak * 26) }} />)}</span></div>
    <div><div>{italian ? 'Stato build' : 'Build Status'}<Suspense fallback={<strong>—</strong>}><Build italian={italian} root={project?.root} /></Suspense></div></div>
  </>
  return (
    <Suspense fallback={<section className="hub-overview"><div className="hub-stats">{stats}</div></section>}>
      <ProjectCard fallback={project} italian={italian}>{stats}</ProjectCard>
    </Suspense>
  )
}
