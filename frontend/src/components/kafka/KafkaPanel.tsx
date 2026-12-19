import { KafkaLoadDashboard, type KafkaLoadResult, type ProducerPlan } from './KafkaLoadDashboard'
import { Clipboard } from '@wailsio/runtime'
import { useEffect, useMemo, useRef, useState } from 'react'
import { withContentKeys } from '@/lib/contentKeys'
import { formatBytes } from '@/components/database/mongo/ui'
import type { Dispatch, ReactNode, SetStateAction } from 'react'
import {
  Activity,
  AlertTriangle,
  Bug,
  CheckCircle2,
  Copy,
  Database,
  Eye,
  Gauge,
  HardDrive,
  Layers,
  ListTree,
  Lock,
  Pencil,
  Plus,
  Radio,
  RefreshCcw,
  RotateCcw,
  Search,
  Send,
  Settings,
  Split,
  Timer,
  Trash2,
  Upload,
  Users,
  type LucideIcon,
} from 'lucide-react'
import { useServerPort, serverUrl, sidecarFetch } from '@/lib/useServerPort'
import { confirm } from '@/lib/confirmDialog'
import { cn } from '@/lib/utils'
import { resolveBrokerPayload, saveLastBrokerConnection } from '@/lib/brokerConnections'
import { ConnectionProfiles } from './ConnectionProfiles'
import { useEntityHandoff } from '@/lib/entities/dispatch'
import { showEntityNotice } from '@/lib/entities/notice'
import { BROKER_AGENT_DRAFT, type KafkaTopicFormat } from '@/lib/agentAppSync'
import { downloadText } from '@/lib/fileUtils'
import { formatJsonViewerContent } from '@/lib/jsonViewer'
import { goName, jsonToGo } from '@/lib/jsonToGo'
import { showModule } from '@/lib/moduleRouting'
import { fixtureFileName, parseFixture, toFixture } from '@/lib/kafkaFixture'

type Tab = 'overview' | 'topics' | 'groups' | 'messages' | 'produce' | 'load'
type ProduceMode = 'single' | 'bulk'

interface BrokerConfig {
  brokers: string
  topic: string
  groupId: string
  clientId: string
  tls: boolean
  saslEnabled: boolean
  saslMechanism: string
  saslUsername: string
  saslPassword: string
  /** TLS PEM files on this machine: cluster CA and, for mTLS, client certificate and key. */
  caFile?: string
  certFile?: string
  keyFile?: string
  insecureSkipVerify?: boolean
  /** Message formats per topic (prepared by an agent or saved with the profile), offered in Publish. */
  templates?: KafkaTopicFormat[]
  /** Name of an agent draft not saved yet. */
  agentDraft?: string
}

interface KVRow {
  key: string
  value: string
}

interface KafkaMessage {
  key?: string
  value?: string
  partition?: number
  offset?: number
  timestamp?: string
  headers?: Record<string, string>
  size?: number
}

interface KafkaBaseResult {
  ok?: boolean
  error?: string
}

interface KafkaResult extends KafkaBaseResult {
  topic?: string
  partition?: number
  offset?: number
  count?: number
  successes?: number
  failures?: number
  totalMessages?: number
  throughput?: number
  avgMs?: number
  p50Ms?: number
  p95Ms?: number
  p99Ms?: number
  errorRate?: number
  lastPartition?: number
  lastOffset?: number
  messages?: KafkaMessage[]
  topics?: string[]
  brokers?: Array<{ id?: number; addr?: string; controller?: boolean }>
}

interface ClusterOverview extends KafkaBaseResult {
  health?: 'healthy' | 'degraded' | 'critical'
  controllerId?: number
  brokerCount?: number
  topicCount?: number
  internalTopicCount?: number
  partitionCount?: number
  underReplicated?: number
  offlinePartitions?: number
  brokers?: Array<{ id?: number; addr?: string; controller?: boolean }>
  topics?: string[]
  topicSizes?: Record<string, number>
  totalBytes?: number
}

interface TopicPartition {
  id: number
  leader: number
  replicas: number[]
  isr: number[]
  offlineReplicas?: number[]
  oldestOffset: number
  latestOffset: number
  messages: number
  sizeBytes?: number
}

interface TopicConfig {
  name: string
  value: string
  readOnly: boolean
  default: boolean
  source: string
  sensitive: boolean
}

interface TopicDetail extends KafkaBaseResult {
  topic?: string
  isInternal?: boolean
  partitions?: TopicPartition[]
  configs?: TopicConfig[]
  sizeBytes?: number
}

interface ConsumerGroupPartition {
  topic: string
  partition: number
  offset: number
  latestOffset: number
  lag: number
  metadata?: string
  error?: string
}

interface ConsumerGroupMember {
  memberId: string
  clientId: string
  clientHost: string
  assignments?: Record<string, number[]>
}

interface ConsumerGroupInfo {
  groupId: string
  state: string
  protocol?: string
  memberCount: number
  totalLag: number
  members: ConsumerGroupMember[]
  partitions: ConsumerGroupPartition[]
}

interface ConsumerGroupsResult extends KafkaBaseResult {
  groups?: ConsumerGroupInfo[]
}

interface BrokerMessage {
  id: string
  timestamp: string
  topic: string
  content: string
  headers?: Record<string, string>
  metadata?: Record<string, string>
}

const mechanisms = ['PLAIN', 'SCRAM-SHA-256', 'SCRAM-SHA-512']
const inputClass = 'h-8 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 outline-none focus:border-accent'
const textAreaClass = 'px-3 py-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono outline-none focus:border-accent resize-y'
const labelClass = 'text-[11px] font-medium text-text-2'

function Field({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex min-w-0 flex-col gap-1">
      <span className={labelClass}>{label}</span>
      {children}
    </label>
  )
}

function Metric({ icon: Icon, label, value, tone = 'default' }: { icon: LucideIcon; label: string; value: string; tone?: 'default' | 'good' | 'warn' | 'bad' }) {
  return (
    <div className="min-w-0 rounded-xl border border-border-1 bg-surface-1 p-4">
      <div className="flex items-center gap-2">
        <Icon size={14} className={cn(tone === 'good' && 'text-success', tone === 'warn' && 'text-warning', tone === 'bad' && 'text-error', tone === 'default' && 'text-text-3')} />
        <span className="text-xs font-medium text-text-3">{label}</span>
      </div>
      <p className="mt-2 truncate text-lg font-medium tabular-nums text-text-1">{value}</p>
    </div>
  )
}

/** Whether the payload is JSON (shown, and formattable) or plain text (sent as is). */
function jsonPayloadState(value: string): { kind: 'empty' } | { kind: 'json'; value: unknown } | { kind: 'invalid'; error: string } {
  const trimmed = value.trim()
  if (!trimmed) return { kind: 'empty' }
  if (!/^[[{"]/.test(trimmed)) return { kind: 'invalid', error: 'plain text' }
  try { return { kind: 'json', value: JSON.parse(trimmed) as unknown } } catch (err) { return { kind: 'invalid', error: err instanceof Error ? err.message : String(err) } }
}

function HeadersEditor({ rows, onChange }: { rows: KVRow[]; onChange: (rows: KVRow[]) => void }) {
  // Rows have no identity of their own and are edited in place, so each gets a stable slot id (not its position, not its content).
  const [slots, setSlots] = useState(() => ({ ids: rows.map((_, slot) => slot), next: rows.length }))
  let current = slots
  if (slots.ids.length !== rows.length) {
    current = { ids: rows.map((_, slot) => slots.next + slot), next: slots.next + rows.length }
    setSlots(current)
  }
  return (
    <div className="space-y-1.5">
      {rows.map((row, index) => (
        <div key={current.ids[index]} className="grid grid-cols-[150px_1fr_26px] gap-1.5">
          <input value={row.key} onChange={(event) => onChange(rows.map((r, i) => i === index ? { ...r, key: event.target.value } : r))} className={cn(inputClass, 'h-7 font-mono')} placeholder="header" />
          <input value={row.value} onChange={(event) => onChange(rows.map((r, i) => i === index ? { ...r, value: event.target.value } : r))} className={cn(inputClass, 'h-7 font-mono')} placeholder="value" />
          <button type="button" onClick={() => { setSlots({ ids: current.ids.filter((_, i) => i !== index), next: current.next }); onChange(rows.filter((_, i) => i !== index)) }} title="Remove header" className="grid place-items-center text-text-4 hover:text-error">
            <Trash2 size={13} />
          </button>
        </div>
      ))}
      <button type="button" onClick={() => { setSlots({ ids: [...current.ids, current.next], next: current.next + 1 }); onChange([...rows, { key: '', value: '' }]) }} className="inline-flex items-center gap-1 text-[11px] text-accent hover:text-accent/80">
        <Plus size={12} /> Add header
      </button>
    </div>
  )
}

function JsonResult({ result }: { result: unknown }) {
  if (!result) {
    return (
      <div className="flex min-h-[220px] flex-col items-center justify-center rounded border border-dashed border-border-2 bg-surface-1/60 text-center">
        <Radio size={22} className="mb-2 text-text-4" />
        <p className="text-xs font-semibold text-text-2">No Kafka response yet</p>
        <p className="mt-1 text-[11px] text-text-4">Run an action to inspect the raw backend output.</p>
      </div>
    )
  }
  return (
    <pre className="max-h-[calc(100vh-190px)] overflow-auto border-b border-border-1 py-4 text-xs font-mono text-text-2 whitespace-pre-wrap">
      {JSON.stringify(result, null, 2)}
    </pre>
  )
}

export type KafkaDraft = Partial<BrokerConfig> & { reconnect?: boolean; profileId?: string | null }

const emptyDraft: KafkaDraft = {}

export function KafkaPanel({
  initial = emptyDraft,
  profileId,
  onMessages,
  embedded = false,
  requestedTab,
  onTabChange,
  connectNonce,
  onConnectionState,
}: {
  initial?: KafkaDraft
  profileId?: string | null
  onMessages?: (msgs: BrokerMessage[]) => void
  embedded?: boolean
  requestedTab?: Tab
  onTabChange?: (tab: Tab) => void
  connectNonce?: number
  onConnectionState?: (state: 'idle' | 'connecting' | 'connected' | 'error', detail: string) => void
}) {
  const port = useServerPort()
  const [tab, setTab] = useState<Tab>(requestedTab ?? 'messages')
  useEffect(() => { onTabChange?.(tab) }, [tab, onTabChange])
  const [connectionEditorOpen, setConnectionEditorOpen] = useState(!initial.brokers)
  const [readMode, setReadMode] = useState<'inspect' | 'consume'>('inspect')
  const [produceMode, setProduceMode] = useState<ProduceMode>('single')
  const { reconnect, profileId: _savedProfileId, ...settings } = initial
  const [cfg, setCfg] = useState<BrokerConfig>({
    brokers: 'localhost:19092',
    topic: 'adomnia.lab.events',
    groupId: '',
    clientId: 'adomnia-ui',
    tls: false,
    saslEnabled: false,
    saslMechanism: 'PLAIN',
    saslUsername: '',
    saslPassword: '',
    ...settings,
  })

  useEntityHandoff('broker', (ref, _intent, payload) => {
    const kind = ref.kind === 'topic' ? ref.attrs.broker : ref.attrs.type
    if (kind && kind !== 'kafka') return false // another protocol: Broker Studio switches first
    if (ref.kind === 'datasource') setCfg((c) => ({ ...c, brokers: `${ref.attrs.host}:${ref.attrs.port}` }))
    if (ref.kind === 'topic') {
      setCfg((c) => ({ ...c, topic: ref.label }))
      setTab('messages')
      // A message produced by a live request keeps the way back to that request.
      const back = payload.back as { label: string; run: () => void } | undefined
      if (ref.attrs.offset) showEntityNotice(`${ref.label} · partition ${ref.attrs.partition} · offset ${ref.attrs.offset}`, back)
    }
    return true
  })
  const [key, setKey] = useState('order-created')
  const [value, setValue] = useState('{\n  "event": "order.created",\n  "sequence": 1,\n  "source": "adomnia"\n}')
  const [headers, setHeaders] = useState<KVRow[]>([{ key: 'content-type', value: 'application/json' }])
  const applyTemplate = (template: KafkaTopicFormat) => {
    setCfg((current) => ({ ...current, topic: template.name }))
    setKey(template.key ?? '')
    if (template.value !== undefined) setValue(template.value)
    const rows = Object.entries(template.headers ?? {}).map(([name, headerValue]) => ({ key: name, value: headerValue }))
    if (template.contentType && !rows.some((row) => row.key.toLowerCase() === 'content-type')) rows.unshift({ key: 'content-type', value: template.contentType })
    setHeaders(rows.length ? rows : [{ key: '', value: '' }])
  }
  // A connection prepared or saved by an agent (adomnia mcp): fill the form and show what arrived.
  useEffect(() => {
    const onDraft = (event: Event) => {
      const { name, saved, config } = (event as CustomEvent<{ name: string; saved: boolean; config: Partial<BrokerConfig> }>).detail
      setCfg((current) => ({ ...current, ...config }))
      setConnectionEditorOpen(true)
      const first = config.templates?.[0]
      if (first) applyTemplate(first)
      showEntityNotice(saved ? `Connection "${name}" saved by the agent` : `Connection "${name}" prepared by the agent: review it, then ask to save it or use Save`)
    }
    document.addEventListener(BROKER_AGENT_DRAFT, onDraft)
    return () => document.removeEventListener(BROKER_AGENT_DRAFT, onDraft)
  // eslint-disable-next-line react-hooks/exhaustive-deps -- applyTemplate only uses state setters
  }, [])
  const [partition, setPartition] = useState('')
  const [bulkCount, setBulkCount] = useState(10)
  const [bulkDelayMs, setBulkDelayMs] = useState(0)
  const [varyField, setVaryField] = useState('sequence')
  const [producerPlan, setProducerPlan] = useState<ProducerPlan>({ concurrency: 8, messages: 1000, timed: false, duration: 15, ramp: 1000 })
  const [loadResult, setLoadResult] = useState<KafkaLoadResult | null>(null)
  const [maxWait, setMaxWait] = useState(5)
  const [maxMsgs, setMaxMsgs] = useState(25)
  const [fromStart, setFromStart] = useState(false)

  const [overview, setOverview] = useState<ClusterOverview | null>(null)
  const [topicsResult, setTopicsResult] = useState<KafkaResult | null>(null)
  const [topicDetail, setTopicDetail] = useState<TopicDetail | null>(null)
  const [topicFilter, setTopicFilter] = useState('')
  const [newTopic, setNewTopic] = useState('')
  const [newPartitions, setNewPartitions] = useState(3)
  const [newReplication, setNewReplication] = useState(1)
  const [configRows, setConfigRows] = useState<KVRow[]>([{ key: 'retention.ms', value: '604800000' }])
  const [deleteConfigName, setDeleteConfigName] = useState('')
  const [groupResult, setGroupResult] = useState<ConsumerGroupsResult | null>(null)
  const [selectedGroup, setSelectedGroup] = useState('')
  const [resetMode, setResetMode] = useState('latest')
  const [resetOffset, setResetOffset] = useState(0)
  const [browsePartition, setBrowsePartition] = useState('')
  const [browseOffset, setBrowseOffset] = useState('')
  const [browseTimestamp, setBrowseTimestamp] = useState('')
  const [tail, setTail] = useState(false)
  const [keyFilter, setKeyFilter] = useState('')
  const [valueFilter, setValueFilter] = useState('')
  const [headerKeyFilter, setHeaderKeyFilter] = useState('')
  const [headerValueFilter, setHeaderValueFilter] = useState('')
  const [browseResult, setBrowseResult] = useState<KafkaResult | null>(null)
  const [actionResult, setActionResult] = useState<unknown>(null)
  const [loading, setLoading] = useState('')
  const [error, setError] = useState('')

  useEffect(() => {
    if (requestedTab) setTab(requestedTab)
  }, [requestedTab])

  useEffect(() => {
    const raw = sessionStorage.getItem('adomnia.broker.pending') ?? localStorage.getItem('adomnia.broker.pending')
    if (!raw) return
    try {
      const pending = JSON.parse(raw) as { protocol?: string; kafka?: Partial<BrokerConfig> }
      if (pending.protocol !== 'kafka' || !pending.kafka) return
      autoCheck.current = false
      setCfg((current) => ({ ...current, ...pending.kafka }))
      sessionStorage.removeItem('adomnia.broker.pending')
      localStorage.removeItem('adomnia.broker.pending')
    } catch {
      sessionStorage.removeItem('adomnia.broker.pending')
      localStorage.removeItem('adomnia.broker.pending')
    }
  }, [])

  const brokers = useMemo(() => cfg.brokers.split(',').map((broker) => broker.trim()).filter(Boolean), [cfg.brokers])
  const connectionKey = JSON.stringify([cfg.brokers, cfg.clientId, cfg.tls, cfg.caFile, cfg.certFile, cfg.keyFile, cfg.insecureSkipVerify, cfg.saslEnabled, cfg.saslMechanism, cfg.saslUsername, cfg.saslPassword])
  const firstConfig = useRef(cfg)
  const currentConnection = useRef(connectionKey)
  const currentTopic = useRef(cfg.topic)
  useEffect(() => {
    currentTopic.current = cfg.topic
    if (currentConnection.current === connectionKey) return
    currentConnection.current = connectionKey
    setOverview(null)
    setTopicsResult(null)
    setTopicDetail(null)
    setGroupResult(null)
    onConnectionState?.('idle', 'Connection settings changed')
  }, [cfg.topic, connectionKey, onConnectionState])
  const [verified, setVerified] = useState(() => reconnect ? connectionKey : '')
  const [saveError, setSaveError] = useState(false)
  const shouldReconnect = verified === connectionKey
  const autoCheck = useRef(!!reconnect && (!cfg.saslEnabled || !!cfg.saslPassword))
  const mounted = useRef(false)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])
  useEffect(() => {
    if (!initial.brokers && !shouldReconnect && cfg === firstConfig.current) return
    const save = () => {
      void saveLastBrokerConnection('kafka', { ...cfg, profileId, reconnect: shouldReconnect })
        .then(() => setSaveError(false), () => setSaveError(true))
    }
    if (shouldReconnect) { save(); return }
    let pending = true
    const timer = window.setTimeout(() => { pending = false; save() }, 220)
    return () => {
      window.clearTimeout(timer)
      if (pending && !mounted.current) save()
    }
  }, [cfg, profileId, shouldReconnect, connectionKey, initial.brokers])
  useEffect(() => { setBrowseResult(null) }, [cfg.topic, connectionKey])
  const payloadJson = useMemo(() => jsonPayloadState(value), [value])
  const headerPayload = useMemo(() => Object.fromEntries(headers.filter((header) => header.key).map((header) => [header.key, header.value])), [headers])
  const configPayload = useMemo(() => ({
    brokers,
    topic: cfg.topic,
    groupId: cfg.groupId || undefined,
    clientId: cfg.clientId || undefined,
    tls: cfg.tls,
    caFile: cfg.tls ? cfg.caFile || undefined : undefined,
    certFile: cfg.tls ? cfg.certFile || undefined : undefined,
    keyFile: cfg.tls ? cfg.keyFile || undefined : undefined,
    insecureSkipVerify: cfg.tls ? cfg.insecureSkipVerify || undefined : undefined,
    sasl: cfg.saslEnabled ? {
      enabled: true,
      mechanism: cfg.saslMechanism,
      username: cfg.saslUsername,
      password: cfg.saslPassword,
    } : undefined,
  }), [brokers, cfg])
  const producePayload = useMemo(() => ({
    config: configPayload,
    key,
    value,
    headers: headerPayload,
    partition: partition === '' ? undefined : Number(partition),
  }), [configPayload, headerPayload, key, partition, value])
  const filteredTopics = useMemo(() => (topicsResult?.topics ?? overview?.topics ?? []).filter((topic) => topic.toLowerCase().includes(topicFilter.toLowerCase())), [overview?.topics, topicFilter, topicsResult?.topics])
  const selectedGroupInfo = useMemo(() => groupResult?.groups?.find((group) => group.groupId === selectedGroup) ?? groupResult?.groups?.[0], [groupResult?.groups, selectedGroup])

  const post = async <T extends KafkaBaseResult>(path: string, body: unknown, label: string): Promise<T | null> => {
    const url = serverUrl(port, path)
    if (!url) {
      setError('Backend not ready')
      onConnectionState?.('error', 'Backend not ready')
      return null
    }
    setLoading(label)
    setError('')
    try {
      const response = await sidecarFetch(url, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(await resolveBrokerPayload(body)),
      })
      const data = await response.json() as T
      if (!mounted.current || currentConnection.current !== connectionKey || currentTopic.current !== cfg.topic && label !== 'overview') return null
      setActionResult(data)
      if (!response.ok || data.ok === false) {
        setError(data.error || (label === 'load' ? 'Some messages failed. Check the producer report.' : 'Request failed'))
        onConnectionState?.('error', data.error || 'Request failed')
      } else {
        setVerified(connectionKey)
        setConnectionEditorOpen(false)
        onConnectionState?.('connected', 'Kafka reachable')
      }
      return data
    } catch (err) {
      if (!mounted.current || currentConnection.current !== connectionKey) return null
      setError(String(err))
      onConnectionState?.('error', String(err))
      return null
    } finally {
      setLoading('')
    }
  }

  const refreshOverview = async () => {
    const data = await post<ClusterOverview>('/kafka/cluster-overview', { config: configPayload }, 'overview')
    if (data?.ok) setOverview(data)
  }

  useEffect(() => {
    if (!port || (!connectNonce && !(autoCheck.current && shouldReconnect))) return
    autoCheck.current = false
    onConnectionState?.('connecting', 'Checking broker connection…')
    void refreshOverview()
  // Only restore once when the sidecar is ready. Editing fields must never trigger a request.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connectNonce, port])

  const listTopics = async () => {
    const data = await post<KafkaResult>('/kafka/topics', configPayload, 'topics')
    if (data?.ok) setTopicsResult(data)
  }

  const loadTopicDetail = async (topic = cfg.topic) => {
    if (!topic) return
    setCfg((current) => ({ ...current, topic }))
    const data = await post<TopicDetail>('/kafka/topic-detail', { config: configPayload, topic }, 'topic-detail')
    if (data?.ok) setTopicDetail(data)
  }

  const createTopic = async () => {
    const name = newTopic.trim()
    if (!name) return
    const configs = Object.fromEntries(configRows.filter((row) => row.key && row.value).map((row) => [row.key, row.value]))
    const data = await post<KafkaResult>('/kafka/topic-create', {
      config: configPayload,
      topic: name,
      partitions: newPartitions,
      replicationFactor: newReplication,
      configs,
    }, 'topic-create')
    if (data?.ok) {
      setCfg((current) => ({ ...current, topic: name }))
      setNewTopic('')
      await listTopics()
      await loadTopicDetail(name)
    }
  }

  const updateTopic = async () => {
    const configs = Object.fromEntries(configRows.filter((row) => row.key && row.value).map((row) => [row.key, row.value]))
    const deleteConfigs = deleteConfigName.trim() ? [deleteConfigName.trim()] : []
    const data = await post<KafkaResult>('/kafka/topic-update', { config: configPayload, topic: cfg.topic, configs, deleteConfigs }, 'topic-update')
    if (data?.ok) await loadTopicDetail(cfg.topic)
  }

  const deleteTopic = async () => {
    if (!cfg.topic) return
    const ok = await confirm({
      title: 'Delete topic',
      message: `Delete topic "${cfg.topic}"? This cannot be undone from adOmnia.`,
      confirmLabel: 'Delete topic',
      variant: 'danger',
    })
    if (!ok) return
    const data = await post<KafkaResult>('/kafka/topic-delete', { config: configPayload, topic: cfg.topic }, 'topic-delete')
    if (data?.ok) {
      setTopicDetail(null)
      await listTopics()
    }
  }

  const listGroups = async () => {
    const data = await post<ConsumerGroupsResult>('/kafka/consumer-groups', { config: configPayload, topic: cfg.topic }, 'groups')
    if (data?.ok) {
      setGroupResult(data)
      setSelectedGroup((current) => current || data.groups?.[0]?.groupId || '')
    }
  }

  const resetGroupOffset = async (partitionId: number) => {
    const groupId = selectedGroupInfo?.groupId
    if (!groupId || !cfg.topic) return
    const body = { config: configPayload, group: groupId, topic: cfg.topic, partition: partitionId, mode: resetMode, offset: resetOffset }
    const data = await post<KafkaResult>('/kafka/reset-offset', body, 'reset-offset')
    if (data?.ok) await listGroups()
  }

  const browseMessages = async () => {
    const timestampMs = browseTimestamp ? new Date(browseTimestamp).getTime() : undefined
    const data = await post<KafkaResult>('/kafka/browse', {
      config: configPayload,
      topic: cfg.topic,
      partition: browsePartition === '' ? undefined : Number(browsePartition),
      offset: browseOffset === '' ? undefined : Number(browseOffset),
      timestampMs: Number.isFinite(timestampMs) ? timestampMs : undefined,
      maxMsgs,
      maxWait,
      tail,
      keyContains: keyFilter || undefined,
      valueContains: valueFilter || undefined,
      headerKey: headerKeyFilter || undefined,
      headerValue: headerValueFilter || undefined,
    }, 'browse')
    if (data?.ok) {
      setBrowseResult(data)
      if (data.messages?.length && onMessages) {
        onMessages(data.messages.map((message) => ({
          id: crypto.randomUUID(),
          timestamp: message.timestamp ?? new Date().toISOString(),
          topic: cfg.topic,
          content: message.value ?? '',
          headers: message.headers,
          metadata: {
            partition: String(message.partition ?? ''),
            offset: String(message.offset ?? ''),
            key: message.key ?? '',
          },
        })))
      }
    }
  }

  const runProduce = async () => {
    const path = produceMode === 'bulk' ? '/kafka/bulk-produce' : '/kafka/produce'
    const body = produceMode === 'bulk' ? { ...producePayload, count: bulkCount, delayMs: bulkDelayMs, varyField } : producePayload
    await post<KafkaResult>(path, body, 'produce')
  }

  const runLoad = async () => {
    const { concurrency, timed, messages, duration, ramp } = producerPlan
    setLoadResult(null)
    const data = await post<KafkaLoadResult>('/kafka/loadtest', {
      ...producePayload, concurrency, totalMsgs: timed ? undefined : messages,
      durationS: timed ? duration : undefined, rampUpMs: ramp, varyField,
    }, 'load')
    if (data && typeof data.totalMessages === 'number') setLoadResult(data)
  }

  const runConsume = async () => {
    if (!cfg.groupId.trim()) {
      setError('Enter a consumer group to consume with group coordination.')
      return
    }
    const data = await post<KafkaResult>('/kafka/consume', { config: configPayload, maxWait, maxMsgs, fromStart }, 'consume')
    if (data?.ok) setBrowseResult(data)
    if (data?.messages?.length && onMessages) {
      onMessages(data.messages.map((message) => ({
        id: crypto.randomUUID(),
        timestamp: message.timestamp ?? new Date().toISOString(),
        topic: cfg.topic,
        content: message.value ?? '',
        headers: message.headers,
        metadata: {
          partition: String(message.partition ?? ''),
          offset: String(message.offset ?? ''),
          key: message.key ?? '',
        },
      })))
    }
  }

  const tabClass = (item: Tab) => cn(
    'inline-flex items-center gap-2 border-b-2 px-3 py-2 text-xs transition-colors',
    tab === item ? 'border-text-1 text-text-1 font-semibold' : 'border-transparent text-text-3 hover:bg-surface-2 hover:text-text-1'
  )

  const busy = (label: string) => loading === label

  return (
    <div className={cn('flex-1 min-h-0 bg-surface-0', embedded ? '' : 'overflow-auto')}>
      <div className={cn('grid min-h-full', !embedded && 'grid-cols-[minmax(760px,1fr)_360px]')}>
        <section className={cn('min-w-0', !embedded && 'p-5')}>
          {!embedded && (
            <div className="mb-5 flex items-center justify-between border-b border-border-1 pb-4">
              <div>
                <p className="text-[10px] font-semibold uppercase tracking-wider text-accent">Kafka Studio</p>
                <h2 className="mt-1 text-lg font-semibold text-text-1">Cluster, topics, groups and messages</h2>
                <p className="mt-1 text-xs text-text-4">Kafka UI-style administration with adOmnia's local-first broker tooling.</p>
              </div>
              <div className="flex items-center gap-2">
                <span className={cn('h-2 w-2 rounded-full', port ? 'bg-success' : 'bg-error')} />
                <span className="text-[11px] text-text-4">{port ? `Backend :${port}` : 'Backend offline'}</span>
              </div>
            </div>
          )}

          {saveError && <p role="alert" className="text-xs text-error">Could not save this connection locally.</p>}
          <nav aria-label="Kafka views" className="kld-navigation kafka-nav mb-3 flex flex-wrap gap-1 border-b border-border-1">
            <button aria-pressed={tab === 'messages'} className={tabClass('messages')} onClick={() => setTab('messages')}><Search size={14} /> Messages</button>
            <button aria-pressed={tab === 'produce'} className={tabClass('produce')} onClick={() => setTab('produce')}><Send size={14} /> Publish</button>
            <button aria-pressed={tab === 'topics'} className={tabClass('topics')} onClick={() => setTab('topics')}><ListTree size={14} /> Topics</button>
            <button aria-pressed={tab === 'groups'} className={tabClass('groups')} onClick={() => setTab('groups')}><Users size={14} /> Consumer groups</button>
            <button aria-pressed={tab === 'overview'} className={tabClass('overview')} onClick={() => setTab('overview')}><Gauge size={14} /> Cluster</button>
            <button aria-pressed={tab === 'load'} className={tabClass('load')} onClick={() => setTab('load')}><Activity size={14} /> Load test</button>
            <button type="button" className="kafka-settings" title="Connection settings" aria-label="Connection settings" aria-expanded={connectionEditorOpen} onClick={() => setConnectionEditorOpen(open => !open)}>
              <Settings size={14} /><span>{brokers.join(', ') || 'Connection settings'}</span>
            </button>
          </nav>
          {connectionEditorOpen && <div className="mb-3 rounded-lg border border-border-1 bg-surface-1 p-3"><ConnectionCard cfg={cfg} setCfg={setCfg} compact /></div>}

          {tab === 'overview' && (
            <section className="space-y-4">
              <div className="flex items-center justify-between border-b border-border-1 py-4">
                <div>
                  <h3 className="text-sm font-semibold text-text-1">Cluster</h3>
                  <p className="mt-1 text-[11px] text-text-4">Broker inventory, controller, topic/partition counts and basic partition health.</p>
                </div>
                <button onClick={refreshOverview} disabled={!!loading || brokers.length === 0} className="inline-flex items-center gap-2 rounded bg-accent px-3 py-2 text-xs font-semibold text-white disabled:opacity-50">
                  <RefreshCcw size={14} /> {busy('overview') ? 'Refreshing...' : 'Refresh'}
                </button>
              </div>
              <div className="kld-cluster-metrics">
                <Metric icon={CheckCircle2} label="Health" value={overview?.health ?? '-'} tone={!overview ? 'default' : overview.health === 'healthy' ? 'good' : overview?.health === 'critical' ? 'bad' : 'warn'} />
                <Metric icon={Database} label="Brokers" value={String(overview?.brokerCount ?? '-')} />
                <Metric icon={ListTree} label="Topics" value={`${overview?.topicCount ?? '-'} (${overview?.internalTopicCount ?? '-'} internal)`} />
                <Metric icon={Split} label="Partitions" value={String(overview?.partitionCount ?? '-')} />
                <Metric icon={HardDrive} label="Storage" value={overview?.totalBytes != null ? formatBytes(overview.totalBytes) : '-'} />
              </div>
              <div className="kld-cluster-metrics">
                <Metric icon={Gauge} label="Controller" value={String(overview?.controllerId ?? '-')} />
                <Metric icon={AlertTriangle} label="Under replicated" value={String(overview?.underReplicated ?? '-')} tone={!overview ? 'default' : (overview?.underReplicated ?? 0) > 0 ? 'warn' : 'good'} />
                <Metric icon={AlertTriangle} label="Offline partitions" value={String(overview?.offlinePartitions ?? '-')} tone={!overview ? 'default' : (overview?.offlinePartitions ?? 0) > 0 ? 'bad' : 'good'} />
              </div>
              <BrokerTable brokers={overview?.brokers ?? []} />
            </section>
          )}

          {tab === 'topics' && (
            <section className="grid grid-cols-1 xl:grid-cols-[260px_minmax(0,1fr)] gap-4">
              <div className="border-b border-border-1 py-4">
                <div className="mb-3 flex items-center justify-between">
                  <h3 className="text-sm font-semibold text-text-1">Topic Explorer</h3>
                  <button onClick={listTopics} disabled={!!loading || brokers.length === 0} title="List topics" className="grid h-8 w-8 place-items-center rounded bg-surface-2 text-text-3 hover:text-accent disabled:opacity-50">
                    <RefreshCcw size={14} className={busy('topics') ? 'animate-spin' : ''} />
                  </button>
                </div>
                <input value={topicFilter} onChange={(event) => setTopicFilter(event.target.value)} className={cn(inputClass, 'mb-2 w-full')} placeholder="Filter topics" />
                <div className="max-h-[420px] overflow-auto rounded border border-border-1 bg-surface-0">
                  {filteredTopics.length === 0 ? (
                    <p className="px-3 py-4 text-xs text-text-4">No topics loaded.</p>
                  ) : filteredTopics.map((topic) => (
                    <button key={topic} onClick={() => void loadTopicDetail(topic)} className={cn('flex w-full items-center justify-between gap-2 border-b border-border-1/50 px-3 py-2 text-left text-xs last:border-b-0 hover:bg-surface-2', cfg.topic === topic && 'bg-accent/10 text-accent')}>
                      <span className="truncate font-mono">{topic}</span>
                      {overview?.topicSizes?.[topic] != null
                        ? <span className="shrink-0 font-mono text-[10.5px] tabular-nums text-text-4" title="Size on disk (largest replica of each partition)">{formatBytes(overview.topicSizes[topic])}</span>
                        : <Eye size={12} />}
                    </button>
                  ))}
                </div>
              </div>

              <div className="space-y-4">
                <div className="border-b border-border-1 py-4">
                  <h3 className="text-sm font-semibold text-text-1">Create / edit topic</h3>
                  <div className="mt-3 grid grid-cols-[1fr_110px_110px] gap-3">
                    <Field label="New topic"><input value={newTopic} onChange={(event) => setNewTopic(event.target.value)} className={inputClass} placeholder="payments.events" /></Field>
                    <Field label="Partitions"><input type="number" min={1} value={newPartitions} onChange={(event) => setNewPartitions(Number(event.target.value))} className={inputClass} /></Field>
                    <Field label="Replication"><input type="number" min={1} value={newReplication} onChange={(event) => setNewReplication(Number(event.target.value))} className={inputClass} /></Field>
                  </div>
                  <div className="mt-3">
                    <span className={labelClass}>Config changes</span>
                    <div className="mt-1"><HeadersEditor rows={configRows} onChange={setConfigRows} /></div>
                  </div>
                  <div className="mt-3 grid grid-cols-[1fr_auto_auto_auto] gap-2">
                    <input value={deleteConfigName} onChange={(event) => setDeleteConfigName(event.target.value)} className={inputClass} placeholder="Config key to delete/reset" />
                    <button onClick={createTopic} disabled={!!loading || !newTopic.trim()} className="inline-flex items-center gap-2 rounded bg-accent px-3 py-2 text-xs font-semibold text-white disabled:opacity-50"><Plus size={14} /> Create</button>
                    <button onClick={updateTopic} disabled={!!loading || !cfg.topic} className="inline-flex items-center gap-2 rounded border border-border-2 px-3 py-2 text-xs font-semibold text-text-2 hover:text-accent disabled:opacity-50"><Pencil size={14} /> Update</button>
                    <button onClick={deleteTopic} disabled={!!loading || !cfg.topic} className="inline-flex items-center gap-2 rounded border border-error/40 px-3 py-2 text-xs font-semibold text-error disabled:opacity-50"><Trash2 size={14} /> Delete</button>
                  </div>
                </div>

                <TopicDetailView detail={topicDetail} onRefresh={() => void loadTopicDetail(cfg.topic)} />
              </div>
            </section>
          )}

          {tab === 'groups' && (
            <section className="grid grid-cols-1 xl:grid-cols-[260px_minmax(0,1fr)] gap-4">
              <div className="border-b border-border-1 py-4">
                <div className="mb-3 flex items-center justify-between">
                  <h3 className="text-sm font-semibold text-text-1">Consumer Groups</h3>
                  <button onClick={listGroups} disabled={!!loading || brokers.length === 0} className="grid h-8 w-8 place-items-center rounded bg-surface-2 text-text-3 hover:text-accent disabled:opacity-50">
                    <RefreshCcw size={14} className={busy('groups') ? 'animate-spin' : ''} />
                  </button>
                </div>
                <p className="mb-3 text-[11px] text-text-4">Lag is calculated against committed offsets for the selected topic when possible.</p>
                <div className="max-h-[460px] overflow-auto rounded border border-border-1 bg-surface-0">
                  {(groupResult?.groups ?? []).length === 0 ? (
                    <p className="px-3 py-4 text-xs text-text-4">No groups loaded.</p>
                  ) : groupResult?.groups?.map((group) => (
                    <button key={group.groupId} onClick={() => setSelectedGroup(group.groupId)} className={cn('w-full border-b border-border-1/50 px-3 py-2 text-left last:border-b-0 hover:bg-surface-2', selectedGroupInfo?.groupId === group.groupId && 'bg-accent/10')}>
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate font-mono text-xs text-text-1">{group.groupId}</span>
                        <span className={cn('text-[10px]', group.totalLag > 0 ? 'text-warning' : 'text-success')}>{group.totalLag} lag</span>
                      </div>
                      <p className="mt-1 text-[10px] text-text-4">{group.state || 'unknown'} / {group.memberCount} members</p>
                    </button>
                  ))}
                </div>
              </div>
              <ConsumerGroupDetail group={selectedGroupInfo} topic={cfg.topic} resetMode={resetMode} setResetMode={setResetMode} resetOffset={resetOffset} setResetOffset={setResetOffset} onReset={resetGroupOffset} />
            </section>
          )}

          {tab === 'messages' && (
            <section className="broker-browser">
              <div className="broker-query">
                <div className="kafka-topic-row">
                  <div className="min-w-0 flex-1">
                    <label className="flex items-center gap-2 text-xs font-semibold"><Radio size={15} /> Topic
                      <input aria-label="Message topic" list="broker-read-topics" value={cfg.topic} onChange={event => setCfg(current => ({ ...current, topic: event.target.value }))} className={cn(inputClass, 'min-w-0 flex-1 font-mono')} />
                    </label>
                    <datalist id="broker-read-topics">{(topicsResult?.topics ?? overview?.topics ?? []).map(name => <option key={name} value={name} />)}</datalist>

                  </div>
                  <div className="inline-flex rounded border border-border-1 bg-surface-0 p-0.5 text-[10px]">
                    <button type="button" title="Read only. Consumer group offsets stay unchanged." onClick={() => setReadMode('inspect')} className={cn('rounded px-2 py-1', readMode === 'inspect' ? 'bg-accent text-white' : 'text-text-3')}>Inspect</button>
                    <button type="button" title="Join the named consumer group" onClick={() => setReadMode('consume')} className={cn('rounded px-2 py-1', readMode === 'consume' ? 'bg-warning/80 text-surface-0' : 'text-text-3')}>Consume with group</button>
                  </div>
                  {readMode === 'inspect' && <button onClick={browseMessages} disabled={!!loading || !cfg.topic || brokers.length === 0} className="kafka-read inline-flex items-center gap-2 rounded bg-accent px-3 py-2 text-xs font-semibold text-white disabled:opacity-50"><Search size={14} /> {busy('browse') ? 'Reading…' : 'Read messages'}</button>}
                </div>
                {readMode === 'inspect' ? <div className="kafka-filters">
                  <details ><summary className="cursor-pointer text-xs text-text-2">Read options · {browsePartition || 'All partitions'} · {maxMsgs} messages · {maxWait}s</summary>
                  <div className="broker-options">
                    <Field label="Partitions"><input value={browsePartition} onChange={(event) => setBrowsePartition(event.target.value)} className={inputClass} placeholder="all" /></Field>
                    <Field label="From offset"><input value={browseOffset} onChange={(event) => setBrowseOffset(event.target.value)} className={inputClass} placeholder="oldest" /></Field>
                    <Field label="From timestamp"><input type="datetime-local" value={browseTimestamp} onChange={(event) => setBrowseTimestamp(event.target.value)} className={inputClass} /></Field>
                    <Field label="Limit"><input type="number" min={1} max={500} value={maxMsgs} onChange={(event) => setMaxMsgs(Number(event.target.value))} className={inputClass} /></Field>
                    <Field label="Scan timeout"><input type="number" min={1} max={30} value={maxWait} onChange={(event) => setMaxWait(Number(event.target.value))} className={inputClass} /></Field>
                  </div></details>
                  <details >
                    <summary className="cursor-pointer py-1 text-xs text-text-2">Message filters{[keyFilter, valueFilter, headerKeyFilter, headerValueFilter].some(Boolean) ? ' · active' : ''}</summary>
                  <div className="broker-options">
                    <Field label="Key contains"><input value={keyFilter} onChange={(event) => setKeyFilter(event.target.value)} className={inputClass} /></Field>
                    <Field label="Payload contains"><input value={valueFilter} onChange={(event) => setValueFilter(event.target.value)} className={inputClass} /></Field>
                    <Field label="Header key"><input value={headerKeyFilter} onChange={(event) => setHeaderKeyFilter(event.target.value)} className={inputClass} /></Field>
                    <Field label="Header value"><input value={headerValueFilter} onChange={(event) => setHeaderValueFilter(event.target.value)} className={inputClass} /></Field>
                  </div>
                  </details>
                    <label className="inline-flex items-center gap-2 text-xs text-text-2"><input type="checkbox" checked={tail} onChange={(event) => setTail(event.target.checked)} className="accent-accent" /> Live from latest offset</label>
                </div> : <div className="mt-3 flex flex-wrap items-end gap-3">
                  <Field label="Consumer group"><input value={cfg.groupId} onChange={(event) => setCfg((current) => ({ ...current, groupId: event.target.value }))} className={inputClass} placeholder="orders-worker" /></Field>
                  <Field label="Limit"><input type="number" min={1} max={100} value={maxMsgs} onChange={(event) => setMaxMsgs(Number(event.target.value))} className={inputClass} /></Field>
                  <Field label="Wait seconds"><input type="number" min={1} max={30} value={maxWait} onChange={(event) => setMaxWait(Number(event.target.value))} className={inputClass} /></Field>
                  <label className="flex h-8 items-center gap-2 text-xs text-text-2"><input type="checkbox" checked={fromStart} onChange={(event) => setFromStart(event.target.checked)} className="accent-accent" /> Start at earliest when no offset exists</label>
                  <button onClick={runConsume} disabled={!!loading || !cfg.topic || !cfg.groupId.trim() || brokers.length === 0} className="inline-flex h-8 items-center gap-2 rounded bg-warning px-3 text-xs font-semibold text-surface-0 disabled:opacity-50"><Timer size={14} /> {busy('consume') ? 'Consuming…' : 'Consume with group'}</button>
                </div>}
              </div>
              <MessageList
                messages={browseResult?.messages ?? []}
                empty={!browseResult ? 'Choose a topic and read messages to inspect the payload, key and headers.' : readMode === 'inspect' ? 'No messages returned for this bounded broker scan.' : 'No messages delivered to this consumer group in the selected window.'}
                topic={cfg.topic}
                onReplay={async (message) => {
                  const data = await post<KafkaResult>('/kafka/produce', { ...producePayload, key: message.key ?? '', value: message.value ?? '', headers: message.headers ?? {}, partition: undefined }, 'replay')
                  return data?.ok ? `Replayed to ${data.topic ?? cfg.topic} · partition ${data.partition ?? '-'} · offset ${data.offset ?? '-'}` : null
                }}
                onRepublish={(message) => {
                  setKey(message.key ?? '')
                  setValue(message.value ?? '')
                  setHeaders(Object.entries(message.headers ?? {}).map(([headerKey, headerValue]) => ({ key: headerKey, value: headerValue })))
                  setTab('produce')
                }}
              />
            </section>
          )}

          {tab === 'produce' && (
            <section className="space-y-4">
              <div className="border-b border-border-1 py-4">
                <div className="mb-3 flex items-center justify-between">
                  <h3 className="text-sm font-semibold text-text-1">Producer</h3>
                  {(cfg.templates?.length ?? 0) > 0 && (
                    <select
                      aria-label="Message format"
                      value=""
                      onChange={(event) => { const template = cfg.templates?.find((item) => item.name === event.target.value); if (template) applyTemplate(template) }}
                      className="ml-3 h-7 rounded border border-border-2 bg-surface-2 px-2 text-[11px] text-text-2 outline-none focus:border-accent"
                      title="Fill topic, key, headers and body from a topic format"
                    >
                      <option value="">Topic format…</option>
                      {cfg.templates?.map((template) => <option key={template.name} value={template.name}>{template.name}</option>)}
                    </select>
                  )}
                  <label className="ml-auto mr-2 inline-flex h-7 cursor-pointer items-center gap-1.5 rounded border border-border-2 px-2 text-[11px] text-text-2 hover:border-accent hover:text-accent" title="Load a message saved with Save fixture">
                    <Upload size={12} /> Load fixture
                    <input
                      type="file"
                      accept=".json,application/json"
                      className="hidden"
                      onChange={async (event) => {
                        const file = event.target.files?.[0]
                        event.target.value = ''
                        if (!file) return
                        try {
                          const fixture = parseFixture(await file.text())
                          setKey(fixture.key)
                          setValue(fixture.value)
                          setHeaders(Object.entries(fixture.headers).map(([headerKey, headerValue]) => ({ key: headerKey, value: headerValue })))
                          if (fixture.topic) setCfg((current) => ({ ...current, topic: fixture.topic }))
                          setError('')
                        } catch (err) {
                          setError(err instanceof Error ? err.message : String(err))
                        }
                      }}
                    />
                  </label>
                  <div className="inline-flex rounded border border-border-1 bg-surface-0 p-1">
                    <button onClick={() => setProduceMode('single')} className={cn('rounded px-3 py-1 text-xs', produceMode === 'single' ? 'bg-accent text-white' : 'text-text-3')}>Single</button>
                    <button onClick={() => setProduceMode('bulk')} className={cn('rounded px-3 py-1 text-xs', produceMode === 'bulk' ? 'bg-accent text-white' : 'text-text-3')}>Bulk</button>
                  </div>
                </div>
                <div className="grid grid-cols-[1fr_1fr_120px] gap-3">
                  <Field label="Topic">
                    <input value={cfg.topic} onChange={(event) => setCfg((current) => ({ ...current, topic: event.target.value }))} list="kafka-produce-topics" className={inputClass} placeholder="orders" />
                    <datalist id="kafka-produce-topics">{(topicsResult?.topics ?? overview?.topics ?? []).map((topic) => <option key={topic} value={topic} />)}</datalist>
                  </Field>
                  <Field label="Message key"><input value={key} onChange={(event) => setKey(event.target.value)} className={inputClass} placeholder="optional" /></Field>
                  <Field label="Partition"><input value={partition} onChange={(event) => setPartition(event.target.value)} className={inputClass} placeholder="optional" /></Field>
                </div>
                <div className="mt-3 flex items-center gap-2">
                  <span className={labelClass}>Value</span>
                  {payloadJson.kind === 'json' && <span className="text-[10px] text-success">valid JSON</span>}
                  {payloadJson.kind === 'invalid' && <span className="text-[10px] text-warning" title={payloadJson.error}>not valid JSON: sent as text</span>}
                  <button type="button" disabled={payloadJson.kind !== 'json'} onClick={() => { if (payloadJson.kind === 'json') setValue(JSON.stringify(payloadJson.value, null, 2)) }} className="ml-auto rounded border border-border-2 px-2 py-0.5 text-[10px] text-text-2 hover:text-accent disabled:opacity-40">Format JSON</button>
                </div>
                <textarea aria-label="Message value" value={value} onChange={(event) => setValue(event.target.value)} onKeyDown={(event) => { if ((event.ctrlKey || event.metaKey) && event.key === 'Enter' && !loading && cfg.topic && brokers.length > 0) { event.preventDefault(); void runProduce() } }} rows={9} spellCheck={false} className={cn(textAreaClass, 'mt-1 font-mono')} />
                <div className="mt-3">
                  <span className={labelClass}>Headers</span>
                  <div className="mt-1"><HeadersEditor rows={headers} onChange={setHeaders} /></div>
                </div>
                {produceMode === 'bulk' && (
                  <div className="mt-3 grid grid-cols-3 gap-3 border-t border-border-1 pt-3">
                    <Field label="Count"><input type="number" min={1} max={10000} value={bulkCount} onChange={(event) => setBulkCount(Number(event.target.value))} className={inputClass} /></Field>
                    <Field label="Delay ms"><input type="number" min={0} value={bulkDelayMs} onChange={(event) => setBulkDelayMs(Number(event.target.value))} className={inputClass} /></Field>
                    <Field label="JSON vary field"><input value={varyField} onChange={(event) => setVaryField(event.target.value)} className={inputClass} /></Field>
                  </div>
                )}
                <button onClick={runProduce} disabled={!!loading || !cfg.topic || brokers.length === 0} className="mt-4 inline-flex items-center gap-2 rounded bg-accent px-4 py-2 text-xs font-semibold text-white disabled:opacity-50">
                  <Send size={14} /> {busy('produce') ? 'Sending...' : produceMode === 'bulk' ? 'Bulk produce' : 'Produce'}
                </button>
                <span className="ml-2 text-[10px] text-text-4">Ctrl+Enter in the value sends it</span>
              </div>
            </section>
          )}

          {tab === 'load' && (
            <KafkaLoadDashboard topic={cfg.topic} connectedConfig={brokers.length > 0}
              topics={topicsResult?.topics ?? overview?.topics ?? []} onTopic={topic => setCfg(current => ({ ...current, topic }))}
              plan={producerPlan} update={patch => setProducerPlan(current => ({ ...current, ...patch }))}
              varyField={varyField} setVaryField={setVaryField} payload={value} busy={!!loading} running={busy('load')}
              run={runLoad} edit={() => setTab('produce')} result={loadResult} />
          )}

          {embedded && error && <div className="mt-4 rounded border border-error/30 bg-error/10 px-3 py-2 text-xs text-error">{error}</div>}
        </section>

        {!embedded && (
          <aside className="border-l border-border-1 bg-surface-0 p-5">
            <div className="mb-4">
              <p className="text-[10px] font-semibold uppercase tracking-wider text-accent">Activity</p>
              <h3 className="mt-1 text-sm font-semibold text-text-1">Kafka result</h3>
              <p className="mt-1 text-[11px] leading-relaxed text-text-4">Raw responses, admin mutations and message browser output appear here.</p>
            </div>
            {error && <div className="mb-4 rounded border border-error/30 bg-error/10 px-3 py-2 text-xs text-error">{error}</div>}
            <JsonResult result={actionResult} />
            <details className="mt-4 border-b border-border-1 py-4">
              <summary className="flex cursor-pointer items-center gap-2 text-xs font-semibold text-text-2">
                <Lock size={13} className="text-accent" />
                Connection security details
              </summary>
              <div className="mt-3 space-y-2 text-[11px] text-text-4">
                <p><span className="font-mono text-text-2">TLS</span> encrypts the transport to the configured broker.</p>
                <p><span className="font-mono text-text-2">SASL</span> supports PLAIN and SCRAM authentication mechanisms.</p>
                <p>Credentials remain local; save secrets to Vault when reuse is needed.</p>
              </div>
            </details>
          </aside>
        )}
      </div>
    </div>
  )
}

function ConnectionCard({ cfg, setCfg, compact = false }: { cfg: BrokerConfig; setCfg: Dispatch<SetStateAction<BrokerConfig>>; compact?: boolean }) {
  return (
    <div className="border-b border-border-1 py-4">
      <div className="mb-3 flex items-center gap-2">
        <Radio size={14} className="text-accent" />
        <h3 className="text-xs font-semibold text-text-1">Kafka connection</h3>
      </div>
      <ConnectionProfiles protocol="kafka" config={cfg} onLoad={(saved) => setCfg((current) => ({ ...current, ...saved }))} />
      <div className={cn('grid gap-3', compact ? 'grid-cols-3' : 'grid-cols-4')}>
        <Field label="Brokers"><input value={cfg.brokers} onChange={(event) => setCfg({ ...cfg, brokers: event.target.value })} className={inputClass} /></Field>
        {!compact && <Field label="Topic"><input value={cfg.topic} onChange={(event) => setCfg({ ...cfg, topic: event.target.value })} className={inputClass} /></Field>}
        <Field label="Consumer group (only consume mode)"><input value={cfg.groupId} onChange={(event) => setCfg({ ...cfg, groupId: event.target.value })} className={inputClass} placeholder="optional" /></Field>
        <Field label="Client ID"><input value={cfg.clientId} onChange={(event) => setCfg({ ...cfg, clientId: event.target.value })} className={inputClass} /></Field>
      </div>
      <div className="mt-3 flex gap-3">
        <label className="flex h-8 items-center gap-2 rounded border border-border-2 bg-surface-2 px-2 text-xs text-text-2">
          <input type="checkbox" checked={cfg.tls} onChange={(event) => setCfg({ ...cfg, tls: event.target.checked })} className="accent-accent" />
          TLS
        </label>
        <label className="flex h-8 items-center gap-2 rounded border border-border-2 bg-surface-2 px-2 text-xs text-text-2">
          <input type="checkbox" checked={cfg.saslEnabled} onChange={(event) => setCfg({ ...cfg, saslEnabled: event.target.checked })} className="accent-accent" />
          SASL
        </label>
      </div>
      {cfg.tls && (
        <div className="mt-3 grid grid-cols-3 gap-3">
          <Field label="CA file (PEM)"><input value={cfg.caFile ?? ''} onChange={(event) => setCfg({ ...cfg, caFile: event.target.value })} placeholder="system roots" className={inputClass} spellCheck={false} /></Field>
          <Field label="Client certificate (PEM, mTLS)"><input value={cfg.certFile ?? ''} onChange={(event) => setCfg({ ...cfg, certFile: event.target.value })} placeholder="optional" className={inputClass} spellCheck={false} /></Field>
          <Field label="Client key (PEM, mTLS)"><input value={cfg.keyFile ?? ''} onChange={(event) => setCfg({ ...cfg, keyFile: event.target.value })} placeholder="optional" className={inputClass} spellCheck={false} /></Field>
          <label className="col-span-3 flex items-center gap-2 text-[11px] text-text-3">
            <input type="checkbox" checked={cfg.insecureSkipVerify ?? false} onChange={(event) => setCfg({ ...cfg, insecureSkipVerify: event.target.checked })} className="accent-accent" />
            Skip certificate verification (local test clusters only)
          </label>
        </div>
      )}
      {cfg.saslEnabled && (
        <>
          <div className="mt-3 grid grid-cols-3 gap-3">
            <select value={cfg.saslMechanism} onChange={(event) => setCfg({ ...cfg, saslMechanism: event.target.value })} className={inputClass}>{mechanisms.map((item) => <option key={item}>{item}</option>)}</select>
            <input value={cfg.saslUsername} onChange={(event) => setCfg({ ...cfg, saslUsername: event.target.value })} placeholder="username" className={inputClass} />
            <input type="password" value={cfg.saslPassword} onChange={(event) => setCfg({ ...cfg, saslPassword: event.target.value })} placeholder="password" className={inputClass} />
          </div>
        </>
      )}
    </div>
  )
}

function BrokerTable({ brokers }: { brokers: Array<{ id?: number; addr?: string; controller?: boolean }> }) {
  return (
    <div className="overflow-x-auto rounded-xl border border-border-1 bg-surface-1">
      <div className="flex items-center justify-between border-b border-border-1 px-3 py-3 text-xs text-text-1"><h3 className="font-semibold">Brokers</h3><span className="font-mono text-text-3">{brokers.length}</span></div>
      {brokers.length === 0 ? (
        <p className="px-3 py-4 text-xs text-text-4">Check the connection or refresh the cluster to load brokers.</p>
      ) : brokers.map((broker) => (
        <div key={`${broker.id}-${broker.addr}`} className="grid min-w-[360px] grid-cols-[64px_minmax(0,1fr)_90px] gap-3 border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
          <span className="font-mono text-text-3">#{broker.id ?? '-'}</span>
          <span className="break-all font-mono text-text-1">{broker.addr}</span>
          <span className={cn('text-[11px]', broker.controller ? 'text-success' : 'text-text-4')}>{broker.controller ? 'controller' : 'broker'}</span>
        </div>
      ))}
    </div>
  )
}

// Same read-out as the Mongo collection header: bold value, muted label.
function TopicStat({ label, value }: { label: string; value: string | undefined }) {
  if (value == null) return null
  return <span className="whitespace-nowrap"><b className="font-semibold tabular-nums text-text-2">{value}</b> {label}</span>
}

function TopicDetailView({ detail, onRefresh }: { detail: TopicDetail | null; onRefresh: () => void }) {
  if (!detail) {
    return (
      <div className="rounded border border-dashed border-border-2 bg-surface-1/60 p-8 text-center">
        <ListTree size={24} className="mx-auto mb-2 text-text-4" />
        <p className="text-xs font-semibold text-text-2">Select a topic to inspect partitions and configs.</p>
      </div>
    )
  }
  const messages = (detail.partitions ?? []).reduce((total, partition) => total + partition.messages, 0)
  return (
    <div className="space-y-4">
      <div className="border-b border-border-1 py-4">
        <div className="mb-3 flex items-center justify-between">
          <div>
            <h3 className="font-mono text-sm font-semibold text-text-1">{detail.topic}</h3>
            <div className="mt-1 flex flex-wrap items-center gap-3 text-[11px] text-text-3">
              <span>{detail.isInternal ? 'Internal topic' : 'User topic'}</span>
              <TopicStat label="messages" value={messages.toLocaleString()} />
              <TopicStat label="storage" value={detail.sizeBytes != null ? formatBytes(detail.sizeBytes) : undefined} />
              <TopicStat label="avg msg" value={detail.sizeBytes != null && messages > 0 ? formatBytes(detail.sizeBytes / messages) : undefined} />
              <TopicStat label={detail.partitions?.length === 1 ? 'partition' : 'partitions'} value={String(detail.partitions?.length ?? 0)} />
            </div>
          </div>
          <button onClick={onRefresh} className="grid h-8 w-8 place-items-center rounded bg-surface-2 text-text-3 hover:text-accent"><RefreshCcw size={14} /></button>
        </div>
        <div className="max-h-64 overflow-auto rounded border border-border-1 bg-surface-0">
          {(detail.partitions ?? []).map((partition) => (
            <div key={partition.id} className="grid grid-cols-[56px_70px_1fr_1fr_110px_72px] gap-3 border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
              <span className="font-mono text-accent">p{partition.id}</span>
              <span className="font-mono text-text-3">L{partition.leader}</span>
              <span className="truncate text-text-3">replicas {partition.replicas.join(', ')}</span>
              <span className="truncate text-text-3">ISR {partition.isr.join(', ')}</span>
              <span className="font-mono text-text-2">{partition.oldestOffset} - {partition.latestOffset}</span>
              <span className="text-right font-mono tabular-nums text-text-3">{partition.sizeBytes != null ? formatBytes(partition.sizeBytes) : '—'}</span>
            </div>
          ))}
        </div>
      </div>
      <div className="border-b border-border-1 py-4">
        <div className="mb-2 flex items-center gap-2"><Settings size={14} className="text-accent" /><h3 className="text-xs font-semibold text-text-1">Topic configs</h3></div>
        <div className="max-h-72 overflow-auto rounded border border-border-1 bg-surface-0">
          {(detail.configs ?? []).slice(0, 80).map((config) => (
            <div key={config.name} className="grid grid-cols-[220px_1fr_90px] gap-3 border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
              <span className="font-mono text-text-2">{config.name}</span>
              <span className="truncate font-mono text-text-3">{config.sensitive ? '(sensitive)' : config.value}</span>
              <span className={cn('text-[10px]', config.readOnly ? 'text-text-4' : 'text-accent')}>{config.readOnly ? 'read-only' : config.source}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

function ConsumerGroupDetail({
  group,
  topic,
  resetMode,
  setResetMode,
  resetOffset,
  setResetOffset,
  onReset,
}: {
  group?: ConsumerGroupInfo
  topic: string
  resetMode: string
  setResetMode: (mode: string) => void
  resetOffset: number
  setResetOffset: (offset: number) => void
  onReset: (partition: number) => void
}) {
  if (!group) {
    return (
      <div className="rounded border border-dashed border-border-2 bg-surface-1/60 p-8 text-center">
        <Users size={24} className="mx-auto mb-2 text-text-4" />
        <p className="text-xs font-semibold text-text-2">Load consumer groups to inspect lag and members.</p>
      </div>
    )
  }
  return (
    <div className="space-y-4">
      <div className="kld-cluster-metrics">
        <Metric icon={Users} label="Group" value={group.groupId} />
        <Metric icon={Activity} label="State" value={group.state || '-'} />
        <Metric icon={Database} label="Members" value={String(group.memberCount)} />
        <Metric icon={AlertTriangle} label="Lag" value={String(group.totalLag)} tone={group.totalLag > 0 ? 'warn' : 'good'} />
      </div>
      <div className="border-b border-border-1 py-4">
        <div className="mb-3 grid grid-cols-[140px_160px_1fr] gap-3">
          <Field label="Reset mode">
            <select value={resetMode} onChange={(event) => setResetMode(event.target.value)} className={inputClass}>
              <option value="latest">Latest</option>
              <option value="earliest">Earliest</option>
              <option value="custom">Custom offset</option>
            </select>
          </Field>
          <Field label="Custom offset"><input type="number" value={resetOffset} onChange={(event) => setResetOffset(Number(event.target.value))} className={inputClass} disabled={resetMode !== 'custom'} /></Field>
          <p className="self-end pb-2 text-[11px] text-text-4">Offset reset applies per partition for topic <span className="font-mono text-text-2">{topic}</span>.</p>
        </div>
        <div className="max-h-64 overflow-auto rounded border border-border-1 bg-surface-0">
          {group.partitions.length === 0 ? (
            <p className="px-3 py-4 text-xs text-text-4">No committed offsets found for this topic/group.</p>
          ) : group.partitions.map((partition) => (
            <div key={`${partition.topic}-${partition.partition}`} className="grid grid-cols-[1fr_70px_90px_90px_70px_80px] gap-3 border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
              <span className="truncate font-mono text-text-2">{partition.topic}</span>
              <span className="font-mono text-accent">p{partition.partition}</span>
              <span className="font-mono text-text-3">{partition.offset}</span>
              <span className="font-mono text-text-3">{partition.latestOffset}</span>
              <span className={cn(partition.lag > 0 ? 'text-warning' : 'text-success')}>{partition.lag}</span>
              <button onClick={() => onReset(partition.partition)} className="text-accent hover:text-accent/80">Reset</button>
            </div>
          ))}
        </div>
      </div>
      <div className="border-b border-border-1 py-4">
        <h3 className="mb-2 text-xs font-semibold text-text-1">Members</h3>
        <div className="max-h-48 overflow-auto rounded border border-border-1 bg-surface-0">
          {group.members.length === 0 ? <p className="px-3 py-4 text-xs text-text-4">No active members.</p> : group.members.map((member) => (
            <div key={member.memberId} className="border-b border-border-1/50 px-3 py-2 text-xs last:border-b-0">
              <p className="truncate font-mono text-text-2">{member.memberId}</p>
              <p className="mt-1 text-[10px] text-text-4">{member.clientId} / {member.clientHost}</p>
            </div>
          ))}
        </div>
      </div>
    </div>
  )
}

interface MessageListProps {
  messages: KafkaMessage[]
  empty: string
  topic: string
  onRepublish: (message: KafkaMessage) => void
  /** Produces the message again on the current topic; resolves to a status line, or null on failure. */
  onReplay: (message: KafkaMessage) => Promise<string | null>
}

function MessageList({ messages, empty, topic, onRepublish, onReplay }: MessageListProps) {
  const [replayState, setReplayState] = useState<{ busy: boolean; text: string }>({ busy: false, text: '' })
  const [showGo, setShowGo] = useState(false)
  const [copyStatus, setCopyStatus] = useState('')
  const [detailView, setDetailView] = useState<'Payload' | 'Raw' | 'Metadata'>('Payload')
  const [search, setSearch] = useState('')
  const needle = search.toLowerCase().trim()
  const records = useMemo(() => withContentKeys(messages, message => `${message.partition}-${message.offset}-${message.timestamp}-${message.key}`).map((row, index) => ({ ...row, index })), [messages])
  const matches = needle ? records.filter(({ item }) => [item.value, item.key, String(item.offset)].some(value => value?.toLowerCase().includes(needle))) : records
  const [pickedIndex, setPickedIndex] = useState<number | null>(null)
  useEffect(() => {
    setPickedIndex(null)
    setSearch('')
    setCopyStatus('')
    setShowGo(false)
  }, [messages])
  // A selection past the end of the list (messages cleared or trimmed) means nothing is selected.
  const selectedIndex = pickedIndex !== null && pickedIndex < messages.length ? pickedIndex : null
  const selected = selectedIndex === null ? null : messages[selectedIndex]
  const setSelectedIndex = (index: number | null) => {
    setPickedIndex(index)
    setReplayState({ busy: false, text: '' })
    setShowGo(false)
  }

  const payloadPreview = (value?: string) => (value ?? '').replace(/\s+/g, ' ').slice(0, 110) || '(empty payload)'
  const selectedValue = selected?.value
  const goStruct = useMemo(() => {
    if (!selectedValue || selectedValue.length > 500000) return null
    try { return jsonToGo(selectedValue, goName(topic || 'Message')) } catch { return null }
  }, [selectedValue, topic])
  // Debug consumer: breakpoint where the Go consumer has the message, project under Delve, then replay.
  const debugConsumer = async (message: KafkaMessage) => {
    setReplayState({ busy: true, text: 'Looking for the Go consumer of this topic…' })
    try {
      const { findKafkaFunction, debugGoAt } = await import('@/lib/devsession/debugMessage')
      const target = await findKafkaFunction(topic, 'kafka-consumer')
      if (!target) {
        setReplayState({ busy: false, text: `No trusted project open in Code Studio consumes ${topic}. Open it there (Architecture Explorer finds consumers) and try again.` })
        return
      }
      const where = `${target.entry.name} (${target.relativePath}:${target.line})`
      setReplayState({ busy: true, text: `Breakpoint in ${where} · starting ${target.projectName} under Delve…` })
      await debugGoAt(target)
      const replayed = await onReplay(message)
      if (!replayed) {
        setReplayState({ busy: false, text: 'Replay failed: see the error above.' })
        return
      }
      setReplayState({ busy: false, text: `Replayed under the debugger: Code Studio stops in ${where}.` })
      showModule('codestudio')
    } catch (error) {
      setReplayState({ busy: false, text: `Debug failed: ${error instanceof Error ? error.message : String(error)}` })
    }
  }
  const copyPayload = async (value: string) => {
    try {
      try { await navigator.clipboard.writeText(value) }
      catch { await Clipboard.SetText(value) }
      setCopyStatus('Payload copied')
    } catch { setCopyStatus('Copy failed. Select the payload and press Ctrl+C.') }
  }
  const pretty = useMemo(() => {
    if (!selectedValue) return ''
    if (selectedValue.length > 500000) return selectedValue
    try { return formatJsonViewerContent(selectedValue) }
    catch { return selectedValue }
  }, [selectedValue])

  return (
    <div className="broker-results">
      <div className="flex flex-wrap items-center gap-2 py-2">
        <Layers size={14} className="text-accent" />
        <h3 className="text-xs font-semibold text-text-1">Messages · {needle && `${matches.length} / `}{messages.length}</h3>
        {messages.length > 0 && <input type="search" aria-label="Search loaded messages" placeholder="Search messages" value={search} onChange={event => setSearch(event.target.value)} className="h-7 w-60 rounded border border-border-1 bg-surface-1 px-2 text-xs text-text-1" />}
        <span role="status" className="text-xs text-text-2">{copyStatus}</span>
        {selected && <button onClick={() => setSelectedIndex(null)} className="ml-auto text-xs text-text-2 hover:text-accent">Close detail ×</button>}
      </div>
      <div className={cn('broker-reader', selected && 'has-detail')}>
      <div className="broker-records">
        {messages.length === 0 ? <p className="p-5 text-xs text-text-3">{empty}</p> : <>
          <div className="broker-record broker-columns"><span>Time</span><span>Key</span><span>Payload</span><span>Part.</span><span>Offset</span><span>Size</span></div>
          {!matches.length && <p className="p-4 text-xs text-text-3">No matches in the loaded messages.</p>}
          {matches.map(({ key, item: message, index }) => (
            <div className="broker-record-line" key={key}>
              <button type="button" className="broker-record" aria-pressed={selectedIndex === index}
                aria-label={`Open message at partition ${message.partition ?? 'unknown'}, offset ${message.offset ?? 'unknown'}`}
                onClick={() => { setSelectedIndex(index); setCopyStatus('') }}>
                <span title={message.timestamp}>{message.timestamp?.match(/\d{2}:\d{2}:\d{2}/)?.[0] ?? message.timestamp ?? '—'}</span>
                <span title={message.key}>{message.key || '—'}</span>
                <span>{payloadPreview(message.value)}</span>
                <span>{message.partition ?? '—'}</span><span>{message.offset ?? '—'}</span>
                <span className="tabular-nums" title="Key + value + headers">{message.size != null ? formatBytes(message.size) : '—'}</span>
              </button>
              <button type="button" className="broker-copy" title="Copy full payload" aria-label={`Copy payload at partition ${message.partition}, offset ${message.offset}`} onClick={() => void copyPayload(message.value ?? '')}><Copy size={14} /></button>
            </div>
          ))}
        </>}
      </div>
      {selected && (
        <section className="broker-inspector">
          <div className="flex flex-col gap-2 border-b border-border-1 px-3 py-2">
            <div className="kafka-detail-heading">
              <strong>Offset {selected.offset ?? '—'}</strong>
              <span>Partition {selected.partition ?? '—'}</span>
              <button type="button" onClick={() => void copyPayload(selected.value ?? '')}><Copy size={13} /> Copy payload</button>
            </div>
            <div className="kafka-detail-tabs">
              {(['Payload', 'Raw', 'Metadata'] as const).map(mode => <button key={mode} type="button" aria-pressed={detailView === mode} onClick={() => setDetailView(mode)}>{mode}</button>)}
            </div>
          </div>
          <div className="min-w-0 p-3">
            {detailView === 'Metadata' ? <div className="space-y-3 select-text text-xs text-text-2">
              <p>{selected.timestamp}</p>
              <p className="break-all">Key · {selected.key || '(no key)'}</p>
              <p>Headers</p><pre className="whitespace-pre-wrap break-all">{Object.keys(selected.headers ?? {}).length ? JSON.stringify(selected.headers, null, 2) : '(none)'}</pre>
            </div> : <pre className="kafka-payload">{detailView === 'Raw' ? selected.value || '(empty payload)' : <PayloadCode text={pretty} />}</pre>}
          </div>
          <div className="border-t border-border-1 px-3 py-2">
            <details><summary className="cursor-pointer text-xs text-text-3">More actions</summary><div className="mt-2 flex flex-wrap gap-2"><button onClick={() => setShowGo((v) => !v)} disabled={!goStruct} title={goStruct ? 'Go types for this payload, with json tags' : 'The payload is not a JSON document'} className={cn('rounded border px-2 py-1 text-[11px] disabled:opacity-40', showGo ? 'border-accent text-accent' : 'border-border-2 text-text-2 hover:border-accent hover:text-accent')}>Go struct</button><button onClick={() => downloadText(fixtureFileName(toFixture(topic, selected)), `${JSON.stringify(toFixture(topic, selected), null, 2)}\n`, 'application/json')} title="Save key, headers and payload as a JSON fixture you can commit and load back in the producer" className="rounded border border-border-2 px-2 py-1 text-[11px] text-text-2 hover:border-accent hover:text-accent">Save fixture</button><button onClick={() => onRepublish(selected)} className="rounded border border-border-2 px-2 py-1 text-[11px] text-text-2 hover:border-accent hover:text-accent">Open in composer</button><button
                disabled={replayState.busy || !topic}
                title={`Produce this message again on ${topic || 'the selected topic'} with the same key and headers`}
                onClick={async () => {
                  setReplayState({ busy: true, text: '' })
                  const text = await onReplay(selected)
                  setReplayState({ busy: false, text: text ?? 'Replay failed: see the error above.' })
                }}
                className="inline-flex items-center gap-1 rounded bg-accent px-2 py-1 text-[11px] font-semibold text-white hover:bg-accent/90 disabled:opacity-50"
              ><RotateCcw size={11} /> {replayState.busy ? 'Working…' : 'Replay'}</button><button
                disabled={replayState.busy || !topic}
                title="Put a breakpoint where your Go consumer has read this message, run the project under Delve, and replay the message"
                onClick={() => void debugConsumer(selected)}
                className="inline-flex items-center gap-1 rounded border border-accent/60 px-2 py-1 text-[11px] font-semibold text-accent hover:bg-accent/10 disabled:opacity-50"
              ><Bug size={11} /> Debug consumer</button></div></details>
          </div>
          {replayState.text && <p className={cn('border-b border-border-1 px-3 py-1.5 text-[11px]', /^Replayed/.test(replayState.text) ? 'text-success' : !replayState.busy && /fail|No trusted/i.test(replayState.text) ? 'text-error' : 'text-text-3')}>{replayState.text}</p>}
          {showGo && goStruct && (
            <div className="border-b border-border-1 p-3">
              <div className="mb-1.5 flex items-center justify-between">
                <p className="text-[10px] uppercase tracking-wider text-text-4">Go types inferred from this message</p>
                <button onClick={() => void navigator.clipboard?.writeText(goStruct)} className="rounded border border-border-2 px-2 py-0.5 text-[11px] text-text-2 hover:border-accent hover:text-accent">Copy Go</button>
              </div>
              <pre className="max-h-72 overflow-auto border-b border-border-1 py-4 font-mono text-[11px] leading-relaxed text-text-2">{goStruct}</pre>
            </div>
          )}
        </section>
      )}
      </div>
    </div>
  )
}

function PayloadCode({ text }: { text: string }) {
  if (!text) return <span>(empty payload)</span>
  if (text.length > 50000 || !/^[{[]/.test(text.trimStart())) return <>{text}</>
  return <>{text.split('\n').map((line, index) => (
    <span className="kafka-code-line" key={index}>
      {line.split(/("(?:[^"\\]|\\.)*"|\b(?:true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g).map((token, i, parts) => {
        if (i % 2 === 0) return token
        const kind = token.startsWith('"') ? (parts[i + 1]?.trimStart().startsWith(':') ? 'key' : 'string')
          : /^(true|false|null)$/.test(token) ? 'bool' : 'number'
        return <span key={i} data-token={kind}>{token}</span>
      })}
    </span>
  ))}</>
}
