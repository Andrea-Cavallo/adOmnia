import { useEffect, useRef, useState } from 'react'
import { Button } from '@/components/ui/button'
import { sparkline } from '@/lib/code-studio/jvmMonitor'
import { SSH, errorText, formatBytes, formatUptime, loadBetween, type Load, type Stats } from '@/lib/ssh-studio-api'
import { useUiTranslation } from '@/lib/uiI18n'

const INTERVAL = 3000
const READINGS = 61 // three minutes
const CHART = { width: 240, height: 48 }

function Card({ title, value, detail, series, max }: { title: string; value: string; detail?: string; series: number[][]; max: number }) {
  return (
    <section className="rounded border border-border-1 bg-surface-1 p-3">
      <h3 className="text-[11px] text-text-3">{title}</h3>
      <p className="font-mono text-sm text-text-1">{value}</p>
      <p className="h-4 truncate text-[11px] text-text-3">{detail}</p>
      <svg aria-hidden viewBox={`0 0 ${CHART.width} ${CHART.height}`} preserveAspectRatio="none" className="mt-2 h-12 w-full">
        {series.map((values, index) => <polyline key={index} fill="none" stroke="currentColor" strokeWidth="1.5" strokeDasharray={index ? '3 3' : undefined} vectorEffect="non-scaling-stroke"
          className={index ? 'text-text-3' : 'text-accent'} points={sparkline(values, max, CHART.width, CHART.height)} />)}
      </svg>
    </section>
  )
}

const percent = (used: number, total: number) => (total > 0 ? used / total * 100 : 0)

/** Load of a Linux server, read from /proc while this view is on screen. */
export function SshMonitor({ host, online }: { host: string; online: boolean }) {
  const tr = useUiTranslation()
  const root = useRef<HTMLDivElement>(null)
  const [history, setHistory] = useState<Stats[]>([])
  const [error, setError] = useState('')

  useEffect(() => {
    if (!online || error) return
    let timer = 0
    let stopped = false
    const read = async () => {
      // The panel stays mounted while another one is open: hidden, it has no size.
      if (root.current?.clientWidth && !document.hidden) {
        try {
          const next = await SSH.Stats(host)
          if (!stopped) setHistory((items) => [...items, next].slice(-READINGS))
        } catch (reason) { if (!stopped) setError(errorText(reason)) }
      }
      if (!stopped) timer = window.setTimeout(() => void read(), INTERVAL)
    }
    void read()
    return () => { stopped = true; window.clearTimeout(timer) }
  }, [host, online, error])

  const latest = history[history.length - 1]
  const loads = history.slice(1).map((after, index) => loadBetween(history[index], after)).filter((load): load is Load => load !== null)
  const load = loads[loads.length - 1]
  const peak = Math.max(1024, ...loads.flatMap((item) => [item.received, item.sent]))
  return (
    <div ref={root} className="flex min-h-0 flex-1 flex-col gap-3 overflow-auto p-3 text-xs">
      {!online && <p className="text-text-3">{tr('Connect to see the load of the server.')}</p>}
      {online && error && <p role="alert" className="flex items-center gap-2 text-error">{error}<Button size="sm" variant="ghost" onClick={() => setError('')}>{tr('Retry')}</Button></p>}
      {online && !error && !latest && <p className="text-text-3">{tr('Reading the server…')}</p>}
      {latest && <>
        <p className="text-text-2">{tr('Uptime')} <span className="font-mono text-text-1">{formatUptime(latest.uptime)}</span> · {tr('Load average')} <span className="font-mono text-text-1">{latest.load}</span></p>
        <div className="grid grid-cols-[repeat(auto-fit,minmax(13rem,1fr))] gap-3">
          <Card title="CPU" value={load ? `${load.cpu.toFixed(0)}%` : '…'} detail={`${latest.cores} ${tr('cores')}`} series={[loads.map((item) => item.cpu)]} max={100} />
          <Card title={tr('Memory')} value={`${formatBytes(latest.memUsed)} / ${formatBytes(latest.memTotal)}`} detail={latest.swapTotal ? `Swap ${formatBytes(latest.swapUsed)} / ${formatBytes(latest.swapTotal)}` : undefined}
            series={[history.map((item) => percent(item.memUsed, item.memTotal))]} max={100} />
          <Card title={tr('Network')} value={load ? `↓ ${formatBytes(load.received)}/s` : '…'} detail={load && `↑ ${formatBytes(load.sent)}/s`} series={[loads.map((item) => item.received), loads.map((item) => item.sent)]} max={peak} />
        </div>
        <section className="rounded border border-border-1 bg-surface-1 p-3">
          <h3 className="mb-2 text-[11px] text-text-3">{tr('Local disks')}</h3>
          <ul className="flex flex-col gap-2">{(latest.disks ?? []).map((disk) => {
            const used = percent(disk.used, disk.size)
            return (
              <li key={disk.mount} className="grid grid-cols-[minmax(6rem,1fr)_2fr_14rem] items-center gap-3">
                <span className="truncate font-mono" title={disk.mount}>{disk.mount}</span>
                <span aria-hidden className="h-1.5 overflow-hidden rounded-full bg-surface-3"><span className={`block h-full ${used >= 90 ? 'bg-error' : used >= 75 ? 'bg-warning' : 'bg-success'}`} style={{ width: `${Math.min(100, used)}%` }} /></span>
                <span className="text-right font-mono text-text-2">{formatBytes(disk.used)} / {formatBytes(disk.size)} · {used.toFixed(0)}%</span>
              </li>
            )
          })}</ul>
        </section>
      </>}
      <p className="text-[11px] text-text-3">{tr('Nothing is installed on the server. It is read every 3 seconds, only while this view is visible.')}</p>
    </div>
  )
}
