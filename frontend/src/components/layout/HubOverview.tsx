import { lazy, Suspense, useMemo } from 'react'
import { CodeXml, Grip, Layers, Zap } from 'lucide-react'
import { useAppStore } from '@/stores/app'
import { useTabsStore } from '@/stores/tabs'
import { useEnvironmentsStore } from '@/stores/environments'

const Build = lazy(() => import('./HubStudio').then(m => ({ default: m.Build })))

export function HubOverview({ now, italian }: { now: Date; italian: boolean }) {
  const mock = useAppStore(s => s.mockRunning)
  const proxy = useAppStore(s => s.proxyRunning)
  const ws = useAppStore(s => s.websocketRunning)
  const sse = useAppStore(s => s.sseRunning)
  const services = [mock && 'Mock', proxy && 'Proxy', ws && 'WebSocket', sse && 'SSE'].filter(Boolean)
  const envs = useEnvironmentsStore(s => s.environments)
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
  const names = envs.map(env => env.name).join(' · ')
  return (
    <section className="hub-overview">
      <header><Grip /><div><h2>{italian ? 'Panoramica workspace' : 'Workspace Overview'}</h2>
        <p>{italian ? 'Progetto, servizi e attività' : 'Project, services and activity at a glance'}</p></div></header>
      <div className="hub-stats">
        <div><Layers /><div>{italian ? 'Servizi attivi' : 'Active Services'}<strong>{services.length} / 4</strong>
          <small>{services.join(' · ') || (italian ? 'Nessun servizio attivo' : 'No services running')}</small></div></div>
        <div><Zap /><div>{italian ? 'Richieste oggi' : 'Requests Today'}<strong>{hours.reduce((n, count) => n + count, 0)}</strong>
          <small>{italian ? 'Nella cronologia' : 'In history'}</small></div>
          <span className="hub-bars" aria-hidden="true">{hours.map((n, i) => <i key={i} style={{ height: Math.max(2, n / peak * 26) }} />)}</span></div>
        <div><Layers /><div>{italian ? 'Ambienti' : 'Environments'}<strong>{envs.length}</strong><small title={names}>{names || '—'}</small></div></div>
        <div><CodeXml /><div>{italian ? 'Stato build' : 'Build Status'}<Suspense fallback={<strong>—</strong>}><Build italian={italian} /></Suspense></div></div>
      </div>
    </section>
  )
}
