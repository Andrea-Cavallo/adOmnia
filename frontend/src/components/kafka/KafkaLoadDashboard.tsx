import { useRef, useState } from 'react'
import { Activity, ArrowRight, Play, Radio, Settings2 } from 'lucide-react'
import { ThroughputChart, type ThroughputBucket } from '../loadtest/loadTestParts'
import './kafkaLoadDashboard.css'

export interface KafkaLoadResult {
  ok: boolean
  error?: string
  topic: string
  concurrency: number
  totalMessages: number
  successes: number
  failures: number
  totalMs: number
  avgMs: number
  p50Ms: number
  p95Ms: number
  p99Ms: number
  throughput: number
  errorRate: number
  throughputTimeline?: ThroughputBucket[]
  errors?: string[]
}

export interface ProducerPlan {
  concurrency: number
  messages: number
  duration: number
  timed: boolean
  ramp: number
}

interface Props {
  topic: string
  topics: string[]
  onTopic: (value: string) => void
  connectedConfig: boolean
  plan: ProducerPlan
  update: (patch: Partial<ProducerPlan>) => void
  varyField: string
  setVaryField: (value: string) => void
  payload: string
  busy: boolean
  running: boolean
  run: () => void
  edit: () => void
  result: KafkaLoadResult | null
}

function Metrics({ result }: { result: KafkaLoadResult }) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const latency = [['Average', result.avgMs], ['p50', result.p50Ms], ['p95', result.p95Ms], ['p99', result.p99Ms]] as const
  const maximum = Math.max(1, ...latency.map(([, value]) => value))
  return (
    <div className="kld-report">
      <header><Activity size={16} />Last run <small>{result.concurrency} workers · {(result.totalMs / 1000).toFixed(2)} s</small></header>
      <code>{result.topic}</code>
      <div className="kld-stats">
        {[
          ['Messages', result.totalMessages.toLocaleString()], ['Acknowledged', result.successes.toLocaleString()],
          ['Failed', result.failures.toLocaleString()], ['Error rate', result.errorRate + '%'],
          ['Throughput', result.throughput.toLocaleString() + ' msg/s'], ['p95 latency', result.p95Ms + ' ms'],
        ].map(([label, value]) => <div key={label} data-bad={result.failures > 0 && (label === 'Failed' || label === 'Error rate')}>
          {label}<strong>{value}</strong>
        </div>)}
      </div>
      {result.errors?.map((error, i) => <p className="kld-error" key={i}>{error}</p>)}
      <h4>Producer latency</h4>
      {latency.map(([label, value]) => <div key={label} className="kld-latency">
        {label}<span><i style={{ width: `${100 * value / maximum}%` }} /></span><code>{value} ms</code>
      </div>)}
      {!!result.throughputTimeline?.length && <>
        <h4>Messages per second</h4>
        <ThroughputChart timeline={result.throughputTimeline} canvasRef={canvas} unit="messages" />
      </>}
    </div>
  )
}

export function KafkaLoadDashboard({ topic, topics, onTopic, connectedConfig, plan, update, varyField, setVaryField, payload, busy, running, run, edit, result }: Props) {
  const [reportFirst, setReportFirst] = useState(false)
  const fields = [
    ['concurrency', 'Workers', 1, 100],
    plan.timed ? ['duration', 'Duration (s)', 1, 300] as const : ['messages', 'Messages', 1, 100000] as const,
    ['ramp', 'Ramp-up (ms)', 0, Number.MAX_SAFE_INTEGER],
  ] as const
  const invalid = fields.find(([key, , min, max]) => !Number.isInteger(plan[key]) || plan[key] < min || plan[key] > max)
  const issue = !connectedConfig ? 'Set a broker in Connection settings.'
    : !topic.trim() || /\s/.test(topic) ? 'Enter a destination topic without spaces.'
    : invalid ? `${invalid[1]} must be a whole number from ${invalid[2]} to ${invalid[3]}.`
    : plan.timed && plan.concurrency > 1 && plan.ramp >= plan.duration * 1000 ? 'Ramp-up must finish before the test ends.' : ''
  return (
    <div className="kld">
      {result && <button className="kld-switch-pane" type="button" onClick={() => setReportFirst(!reportFirst)}>
        {reportFirst ? 'Show producer settings' : 'Show last run'}
      </button>}
      <div className="kld-grid" data-report-first={reportFirst && !!result}>
        <section className="kld-plan">
          <header><Settings2 size={16} />Producer load test</header>
          <label className="kld-topic">Destination topic
            <input value={topic} disabled={busy} list="kafka-load-topics" placeholder="orders" onChange={event => onTopic(event.target.value)} />
          </label>
          <datalist id="kafka-load-topics">{topics.map(name => <option key={name} value={name} />)}</datalist>
          <div className="kld-switch" role="group" aria-label="Stop condition">
            {[false, true].map(timed => <button key={String(timed)} type="button" disabled={busy} aria-pressed={plan.timed === timed}
              onClick={() => update({ timed })}>{timed ? 'Duration' : 'Message count'}</button>)}
          </div>
          <div className="kld-fields">
            {fields.map(([key, label, min, max]) => <label key={key}>{label}
              <input type="number" value={plan[key]} min={min} max={max} disabled={busy} onChange={event => update({ [key]: Number(event.target.value) })} />
            </label>)}
            <label>JSON vary field<input disabled={busy} value={varyField} placeholder="Optional" onChange={event => setVaryField(event.target.value)} /></label>
          </div>
          {issue ? <p role="status" className="kld-error">{issue}</p> : <p>
            Publish {plan.timed ? `for ${plan.duration} s` : `${plan.messages.toLocaleString()} messages`} to <code>{topic}</code> with {plan.concurrency} workers.
          </p>}
          <button className="kld-start" type="button" onClick={() => { setReportFirst(true); run() }} disabled={busy || !!issue}>
            {running ? <Activity size={15} /> : <Play size={14} fill="currentColor" />}{running ? 'Publishing…' : 'Start test'}
          </button>
          <p>Uses the key, headers and payload from Publish. No consumer group is joined.</p>
        </section>
        <div className="kld-content">
          {running && <div role="status" className="kld-report">Sending messages. Metrics appear when the run finishes.</div>}
          {result && !running && <Metrics result={result} />}
          <section className="kld-payload">
            <header><Radio size={16} />Message template<button type="button" disabled={busy} onClick={edit}>Edit in Publish <ArrowRight size={13} /></button></header>
            <pre>{payload || '(empty message)'}</pre>
          </section>
        </div>
      </div>
    </div>
  )
}
