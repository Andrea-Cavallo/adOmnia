import * as AIRequestsBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/airequests'

/**
 * Facade over the generated AIRequests Wails bindings. The Go service speaks
 * JSON strings on purpose (credentials never appear in a DTO), so this module
 * owns the wire shapes and the parse/stringify boundary.
 */

export interface AiConnectionInfo {
  id: string
  kind: string
  label: string
  baseUrl: string
  model: string
  hasKey: boolean
  default: boolean
  provider: string
}

export interface AiConnectionInput {
  id?: string
  kind: string
  label: string
  baseUrl: string
  /** Write-only: stored in the OS keyring by the Go service, never read back. */
  key?: string
  model: string
}

export interface AiKindMetadata {
  kind: string
  label: string
  baseUrl?: string
  provider: string
  needsKey: boolean
}

export interface AiConnectionMetadata {
  kinds: AiKindMetadata[]
  limit: number
}

export interface AiModel {
  id: string
  name: string
  recommended: boolean
  weakTools: boolean
  contextWindow?: number
}

export interface AiLocalServer {
  name: string
  baseUrl: string
  models: AiModel[]
}

export interface AiDiscovery {
  servers: AiLocalServer[]
}

export interface AiBlock {
  mediaType?: string
  type: string
  text?: string
  id?: string
  name?: string
  input?: string
  isError?: boolean
  signature?: string
  data?: string
}

export interface AiMessage {
  role: string
  blocks: AiBlock[]
}

export interface AiSettings {
  temperature?: number
  topP?: number
  maxTokens?: number
  stream: boolean
  thinking?: string
  cachePrompt?: boolean
}

export interface AiHeader {
  key: string
  value: string
  enabled: boolean
}

export interface AiVariable {
  key: string
  value: string
  enabled: boolean
}

export interface AiSavedRequest {
  id: string
  name: string
  connectionId?: string
  provider?: string
  model?: string
  system?: string
  messages: AiMessage[]
  settings: AiSettings
  headers?: AiHeader[]
  variables?: AiVariable[]
  timeoutSec?: number
}

export interface AiUsage {
  input: number
  output: number
  cacheRead: number
  cacheWrite: number
  reasoning: number
  cost?: number
}

export interface AiCompletion {
  blocks: AiBlock[]
  text: string
  stop: string
  rawStop?: string
  model?: string
  usage: AiUsage
  hasUsage: boolean
  connectionId: string
  durationMs: number
}

export interface AiLatencyStats {
  min: number
  max: number
  mean: number
  p50: number
  p90: number
  p95: number
  p99: number
}

export interface AiTokenTotals {
  input: number
  output: number
  cacheRead: number
  reasoning: number
  cost?: number
  hasCost: boolean
}

export interface AiStressError {
  message: string
  count: number
}

export interface AiStressResult {
  state: string
  runs: number
  succeeded: number
  failed: number
  durationMs: number
  latencyMs: AiLatencyStats
  tokens: AiTokenTotals
  errors: AiStressError[]
}

export interface AiStressStatus {
  runId: string
  state: 'running' | 'done' | 'cancelled' | 'failed'
  completed: number
  total: number
  succeeded: number
  failed: number
  result?: AiStressResult
}

export interface AiStressPlan {
  requestId: string
  workspaceId?: string
  environmentId?: string
  runs: number
  concurrency: number
}

function parse<T>(raw: string): T {
  return JSON.parse(raw) as T
}

export async function listConnections(): Promise<AiConnectionInfo[]> {
  return parse<AiConnectionInfo[]>(await AIRequestsBindings.ListConnections())
}

export async function saveConnection(input: AiConnectionInput): Promise<AiConnectionInfo[]> {
  return parse<AiConnectionInfo[]>(await AIRequestsBindings.SaveConnection(JSON.stringify(input)))
}

export async function deleteConnection(id: string): Promise<AiConnectionInfo[]> {
  return parse<AiConnectionInfo[]>(await AIRequestsBindings.DeleteConnection(id))
}

export async function setDefaultConnection(id: string): Promise<AiConnectionInfo[]> {
  return parse<AiConnectionInfo[]>(await AIRequestsBindings.SetDefaultConnection(id))
}

export async function getConnectionMetadata(): Promise<AiConnectionMetadata> {
  return parse<AiConnectionMetadata>(await AIRequestsBindings.GetConnectionMetadata())
}

export async function getConnectionModels(id: string): Promise<AiModel[]> {
  return parse<AiModel[]>(await AIRequestsBindings.GetConnectionModels(id))
}

export async function discoverLocalModels(): Promise<AiDiscovery> {
  return parse<AiDiscovery>(await AIRequestsBindings.DiscoverLocalModels())
}

export async function listRequests(): Promise<AiSavedRequest[]> {
  return parse<AiSavedRequest[]>(await AIRequestsBindings.ListRequests())
}

export async function saveRequest(input: AiSavedRequest): Promise<AiSavedRequest[]> {
  return parse<AiSavedRequest[]>(await AIRequestsBindings.SaveRequest(JSON.stringify(input)))
}

export async function deleteRequest(id: string): Promise<AiSavedRequest[]> {
  return parse<AiSavedRequest[]>(await AIRequestsBindings.DeleteRequest(id))
}

export interface AiExecutionTarget {
  requestId: string
  workspaceId?: string
  environmentId?: string
}

export async function executeRequest(target: AiExecutionTarget): Promise<AiCompletion> {
  return parse<AiCompletion>(await AIRequestsBindings.ExecuteRequest(JSON.stringify(target)))
}

export async function startStress(plan: AiStressPlan): Promise<string> {
  const raw = await AIRequestsBindings.StartStress(JSON.stringify(plan))
  return parse<{ runId: string }>(raw).runId
}

export async function getStress(runId: string): Promise<AiStressStatus> {
  return parse<AiStressStatus>(await AIRequestsBindings.GetStress(runId))
}

export async function cancelStress(runId: string): Promise<boolean> {
  return AIRequestsBindings.CancelStress(runId)
}
