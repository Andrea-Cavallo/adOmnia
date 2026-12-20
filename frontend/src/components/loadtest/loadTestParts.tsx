import { formatLatency } from './latencyFormat'
import { useEffect } from 'react'

import type { LoadTestBucket, LoadTestTimelinePoint } from '@/lib/loadtest-api'

// The chart reads only second/reqs/avgMs, so a bucket from any source with those fits.
export type ThroughputBucket = Pick<LoadTestBucket, 'second' | 'reqs' | 'avgMs'>
export type TimelinePoint = LoadTestTimelinePoint
export type { LoadTestResult } from '@/lib/loadtest-api'

function drawThroughputChart(canvas: HTMLCanvasElement, timeline: ThroughputBucket[]) {
  const ctx = canvas.getContext('2d')
  if (!ctx) return
  const style = getComputedStyle(canvas)
  const accent = style.getPropertyValue('--color-info').trim() || '#ffffff'
  const grid = style.getPropertyValue('--color-border-1').trim() || '#242424'
  const ink = style.getPropertyValue('--color-text-3').trim() || '#777777'
  const ratio = Math.min(window.devicePixelRatio || 1, 2)
  const W = Math.max(300, canvas.getBoundingClientRect().width)
  const H = 180
  canvas.width = Math.round(W * ratio)
  canvas.height = H * ratio
  ctx.setTransform(ratio, 0, 0, ratio, 0, 0)
  const pad = { top: 10, right: 10, bottom: 18, left: 38 }
  const maxReqs = Math.max(...timeline.map((b) => b.reqs), 1)
  const areaW = W - pad.left - pad.right
  const areaH = H - pad.top - pad.bottom
  const lastSecond = Math.max(0, timeline[timeline.length - 1].second)
  const barW = areaW / (lastSecond + 1)
  const width = Math.min(36, Math.max(barW - 2, 1))

  ctx.clearRect(0, 0, W, H)
  ctx.strokeStyle = grid
  ctx.lineWidth = 1
  for (let i = 0; i <= 4; i++) {
    const y = pad.top + areaH * (i / 4)
    ctx.beginPath(); ctx.moveTo(pad.left, y); ctx.lineTo(W - pad.right, y); ctx.stroke()
  }
  const fill = ctx.createLinearGradient(0, pad.top, 0, H - pad.bottom)
  fill.addColorStop(0, accent)
  fill.addColorStop(1, 'transparent')
  ctx.fillStyle = fill
  timeline.forEach(b => {
    const barH = Math.max(2, (b.reqs / maxReqs) * areaH)
    if (b.reqs > 0) ctx.fillRect(pad.left + (b.second + .5) * barW - width / 2, H - pad.bottom - barH, width, barH)
  })
  ctx.fillStyle = ink
  ctx.font = '11px monospace'
  ctx.textAlign = 'right'
  ctx.fillText(String(maxReqs), pad.left - 3, pad.top + 9)
  ctx.fillText('0', pad.left - 3, H - pad.bottom - 1)
  ctx.textAlign = 'left'
  ctx.fillText('0s', pad.left, H - 2)
  ctx.textAlign = 'right'
  ctx.fillText(`${lastSecond + 1}s`, W - pad.right, H - 2)
}

export function ThroughputChart({ timeline, canvasRef, unit = 'requests' }: { unit?: 'messages' | 'requests'; timeline: ThroughputBucket[]; canvasRef: React.RefObject<HTMLCanvasElement | null> }) {
  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas || !timeline.length) return
    const draw = () => drawThroughputChart(canvas, timeline)
    draw()
    const resize = new ResizeObserver(draw)
    resize.observe(canvas)
    const theme = new MutationObserver(draw)
    theme.observe(document.documentElement, { attributes: true, attributeFilter: ['style', 'class', 'data-theme', 'data-skin'] })
    return () => { resize.disconnect(); theme.disconnect() }
  }, [timeline, canvasRef])
  return <canvas ref={canvasRef} width={640} height={180} style={{ width: '100%', height: 180 }} role="img" aria-label={`Completed ${unit} per second. Peak ${Math.max(0, ...timeline.map((bucket) => bucket.reqs))} ${unit} per second.`} />
}

export function PercentileRow({ label, value, max }: { label: string; value: number; max: number }) {
  return (
    <div className="ltd-pct">
      <span className="ltd-pct-label">{label}</span>
      <div className="ltd-pct-track"><div className="ltd-pct-fill" style={{ width: `${Math.max(2, (value / max) * 100)}%` }} /></div>
      <span>{formatLatency(value)}</span>
    </div>
  )
}

/** One row per request: when it left, how long it took, what came back. Shows races and gaps at a glance. */
export function Waterfall({ timeline }: { timeline: TimelinePoint[] }) {
  const rows = [...timeline].sort((a, b) => (a.startMs ?? 0) - (b.startMs ?? 0))
  const end = Math.max(...rows.map((r) => (r.startMs ?? 0) + r.latencyMs), 1)
  return (
    <div>
      {rows.map((row, index) => {
        const start = row.startMs ?? 0
        return (
          <div key={index} className="ltd-wf-row">
            <span className="ltd-wf-idx">#{index + 1}</span>
            <span className="ltd-wf-start">+{start.toFixed(0)}ms</span>
            <div className="ltd-wf-track">
              <div className="ltd-wf-bar" data-ok={row.ok} style={{ left: `${(start / end) * 100}%`, width: `${Math.max(0.5, (row.latencyMs / end) * 100)}%` }} />
            </div>
            <span className="ltd-wf-ms">{formatLatency(row.latencyMs)}</span>
            <span className="ltd-wf-code" data-ok={row.ok}>{row.status || 'ERR'}</span>
            {row.error && <span className="ltd-wf-err">{row.error}</span>}
          </div>
        )
      })}
    </div>
  )
}
