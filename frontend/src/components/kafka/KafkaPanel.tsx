import './kafkaStudio.css'
import { KafkaLoadDashboard, type KafkaLoadResult, type ProducerPlan } from './KafkaLoadDashboard'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useSessionViewState } from '@/lib/sessionViewState'
import { formatBytes } from '@/components/database/mongo/ui'
import { Activity, AlertTriangle, CheckCircle2, Database, Layers, Gauge, HardDrive, ListTree, Lock, Pencil, Plus, Radio, RefreshCcw, Search, Send, Settings, Split, Timer, Trash2, Upload, Users } from 'lucide-react'
import { useServerPort, serverUrl, sidecarFetch } from '@/lib/useServerPort'
import { confirm } from '@/lib/confirmDialog'
import { cn } from '@/lib/utils'
import { resolveBrokerPayload, saveLastBrokerConnection } from '@/lib/brokerConnections'
import { useEntityHandoff } from '@/lib/entities/dispatch'
import { showEntityNotice } from '@/lib/entities/notice'
import { BROKER_AGENT_DRAFT, type KafkaTopicFormat } from '@/lib/agentAppSync'
import { parseFixture } from '@/lib/kafkaFixture'
import { inputClass, labelClass, textAreaClass, type BrokerConfig, type BrokerMessage, type ClusterOverview, type ConsumerGroupsResult, type KafkaBaseResult, type KafkaDraft, type KafkaResult, type KVRow, type ProduceMode, type Tab, type TopicDetail } from './kafkaPanelTypes'

export type { KafkaDraft } from './kafkaPanelTypes'
import { Field, HeadersEditor, JsonResult, Metric, jsonPayloadState } from './kafkaPanelUi'
import { ConnectionCard } from './ConnectionCard'
import { BrokerTable, TopicDetailView } from './TopicDetailView'
import { ConsumerGroupDetail } from './ConsumerGroupDetail'
import { MessageList } from './MessageList'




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
  const [maxMsgs, setMaxMsgs] = useSessionViewState('kafka.maxMsgs', 25)
  const [fromStart, setFromStart] = useSessionViewState('kafka.fromStart', false)

  const [overview, setOverview] = useState<ClusterOverview | null>(null)
  const [topicsResult, setTopicsResult] = useState<KafkaResult | null>(null)
  const [topicDetail, setTopicDetail] = useState<TopicDetail | null>(null)
  const [topicFilter, setTopicFilter] = useSessionViewState('kafka.topicFilter', '')
  const [newTopic, setNewTopic] = useState('')
  const [newPartitions, setNewPartitions] = useState(3)
  const [newReplication, setNewReplication] = useState(1)
  const [configRows, setConfigRows] = useState<KVRow[]>([{ key: 'retention.ms', value: '604800000' }])
  const [deleteConfigName, setDeleteConfigName] = useState('')
  const [groupResult, setGroupResult] = useState<ConsumerGroupsResult | null>(null)
  const [selectedGroup, setSelectedGroup] = useState('')
  const [resetMode, setResetMode] = useState('latest')
  const [resetOffset, setResetOffset] = useState(0)
  const [browsePartition, setBrowsePartition] = useSessionViewState('kafka.browsePartition', '')
  const [browseOffset, setBrowseOffset] = useSessionViewState('kafka.browseOffset', '')
  const [browseTimestamp, setBrowseTimestamp] = useSessionViewState('kafka.browseTimestamp', '')
  const [tail, setTail] = useState(false)
  const [keyFilter, setKeyFilter] = useSessionViewState('kafka.keyFilter', '')
  const [valueFilter, setValueFilter] = useSessionViewState('kafka.valueFilter', '')
  const [headerKeyFilter, setHeaderKeyFilter] = useSessionViewState('kafka.headerKeyFilter', '')
  const [headerValueFilter, setHeaderValueFilter] = useSessionViewState('kafka.headerValueFilter', '')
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
  const [scope, setScope] = useState<'All' | 'User' | 'Internal'>('All')
  const inventory = topicsResult?.topics ?? overview?.topics
  const filteredTopics = useMemo(() => (inventory ?? []).filter(name =>
    (scope === 'All' || name.startsWith('__') === (scope === 'Internal')) &&
    name.toLowerCase().includes(topicFilter.trim().toLowerCase())
  ), [inventory, scope, topicFilter])
  const selectedGroupInfo = useMemo(() => groupResult?.groups?.find((group) => group.groupId === selectedGroup) ?? groupResult?.groups?.[0], [groupResult?.groups, selectedGroup])

  const post = async <T extends KafkaBaseResult>(path: string, body: unknown, label: string, expectedTopic = cfg.topic): Promise<T | null> => {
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
      if (!mounted.current || currentConnection.current !== connectionKey || currentTopic.current !== expectedTopic && label !== 'overview') return null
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
    currentTopic.current = topic
    setTopicDetail(null)
    setCfg((current) => ({ ...current, topic }))
    const data = await post<TopicDetail>('/kafka/topic-detail', { config: configPayload, topic }, 'topic-detail', topic)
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
        <section className={cn('ks min-w-0', !embedded && 'p-5')}>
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
              <Settings size={14} /><span>Settings</span>
            </button>
          </nav>
          <div className="ks-context">
            <Database size={14} className="text-info" /><strong title={brokers.join(', ')}>{brokers[0] || 'No broker configured'}</strong>
            {brokers.length > 1 && <span>+{brokers.length - 1}</span>}
            <button onClick={() => setTab('topics')} title={cfg.topic || 'Topic Explorer'}><Layers size={13} />{cfg.topic || 'Choose topic'}</button>
            <button className="ks-security" onClick={() => setConnectionEditorOpen(v => !v)} data-warn={!cfg.tls || cfg.insecureSkipVerify}>
              <Lock size={12} />{!cfg.tls ? 'Plaintext' : cfg.insecureSkipVerify ? 'TLS · unverified' : 'TLS'} · {cfg.saslEnabled ? cfg.saslMechanism : 'SASL off'}
            </button>
          </div>
          {connectionEditorOpen && <div className="ks-options mb-3 rounded-lg border border-border-1 bg-surface-1 p-3"><ConnectionCard cfg={cfg} setCfg={setCfg} compact /></div>}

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
            <section className="ks-browser">
              <aside>
                <header><ListTree size={15} /> Topic Explorer <small>{filteredTopics.length} / {inventory?.length ?? '—'}</small>
                  <button onClick={listTopics} disabled={!!loading || !brokers.length} title="List topics" aria-label="List topics"><RefreshCcw size={14} className={busy('topics') ? 'animate-spin' : ''} /></button>
                </header>
                <input aria-label="Filter topics" value={topicFilter} onChange={event => setTopicFilter(event.target.value)} className={inputClass} placeholder="Filter topics" />
                <div className="ks-scope">{(['All', 'User', 'Internal'] as const).map(item =>
                  <button key={item} aria-pressed={scope === item} onClick={() => setScope(item)}>{item}</button>)}</div>
                <div className="ks-list">
                  {!filteredTopics.length && <div className="ks-empty">{inventory ? inventory.length ? 'No matching topics' : 'No topics found' :
                    <button disabled={!!loading || !brokers.length} onClick={listTopics}>{busy('topics') ? 'Loading…' : 'Load topics'}</button>}</div>}
                  {filteredTopics.map(topic => <button key={topic} disabled={!!loading} aria-pressed={cfg.topic === topic} title={topic}
                    data-system={topic.startsWith('__')} onClick={() => void loadTopicDetail(topic)}>
                    {topic.startsWith('__') ? <Settings size={14} /> : <Layers size={14} />}
                    <span>{topic}</span>
                    {overview?.topicSizes?.[topic] != null && <small>{formatBytes(overview.topicSizes[topic])}</small>}
                  </button>)}
                </div>
              </aside>
              <div className="min-w-0">
                <header className="ks-actions">
                  <button disabled={!cfg.topic} onClick={() => { setReadMode('inspect'); setTab('messages') }}><Search size={13} /> Inspect</button>
                  <button disabled={!cfg.topic} onClick={() => setTab('produce')}><Send size={13} /> Publish</button>
                </header>
                <details className="ks-edit">
                  <summary> Create / edit topic</summary>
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
                </details>

                {busy('topic-detail') && <p role="status" className="py-3 text-xs text-text-3">Loading partitions…</p>}
                <TopicDetailView detail={topicDetail?.topic === cfg.topic ? topicDetail : null} onRefresh={() => void loadTopicDetail(cfg.topic)} />
              </div>
            </section>
          )}

          {tab === 'groups' && (
            <section className="ks-browser">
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
                  {readMode === 'inspect' && <button onClick={browseMessages} disabled={!!loading || !cfg.topic || brokers.length === 0} className="kafka-read inline-flex items-center gap-2 rounded px-3 py-2 text-xs font-semibold disabled:opacity-50"><Search size={14} /> {busy('browse') ? 'Reading…' : 'Read messages'}</button>}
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








