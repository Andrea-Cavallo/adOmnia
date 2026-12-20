import { type KafkaTopicFormat } from '@/lib/agentAppSync'

export type Tab = 'overview' | 'topics' | 'groups' | 'messages' | 'produce' | 'load'

export type ProduceMode = 'single' | 'bulk'

export interface BrokerConfig {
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

export interface KVRow {
  key: string
  value: string
}

export interface KafkaMessage {
  key?: string
  value?: string
  partition?: number
  offset?: number
  timestamp?: string
  headers?: Record<string, string>
  size?: number
}

export interface KafkaBaseResult {
  ok?: boolean
  error?: string
}

export interface KafkaResult extends KafkaBaseResult {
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

export interface ClusterOverview extends KafkaBaseResult {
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

export interface TopicPartition {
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

export interface TopicConfig {
  name: string
  value: string
  readOnly: boolean
  default: boolean
  source: string
  sensitive: boolean
}

export interface TopicDetail extends KafkaBaseResult {
  topic?: string
  isInternal?: boolean
  partitions?: TopicPartition[]
  configs?: TopicConfig[]
  sizeBytes?: number
}

export interface ConsumerGroupPartition {
  topic: string
  partition: number
  offset: number
  latestOffset: number
  lag: number
  metadata?: string
  error?: string
}

export interface ConsumerGroupMember {
  memberId: string
  clientId: string
  clientHost: string
  assignments?: Record<string, number[]>
}

export interface ConsumerGroupInfo {
  groupId: string
  state: string
  protocol?: string
  memberCount: number
  totalLag: number
  members: ConsumerGroupMember[]
  partitions: ConsumerGroupPartition[]
}

export interface ConsumerGroupsResult extends KafkaBaseResult {
  groups?: ConsumerGroupInfo[]
}

export interface BrokerMessage {
  id: string
  timestamp: string
  topic: string
  content: string
  headers?: Record<string, string>
  metadata?: Record<string, string>
}

export const mechanisms = ['PLAIN', 'SCRAM-SHA-256', 'SCRAM-SHA-512']

export const inputClass = 'h-8 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 outline-none focus:border-accent'

export const textAreaClass = 'px-3 py-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono outline-none focus:border-accent resize-y'

export const labelClass = 'text-[11px] font-medium text-text-2'

export type KafkaDraft = Partial<BrokerConfig> & { reconnect?: boolean; profileId?: string | null }
