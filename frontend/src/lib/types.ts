export interface KVRow {
  id: string
  key: string
  value: string
  enabled: boolean
}

export interface RequestBody {
  id: string
  name: string
  type: 'none' | 'raw' | 'urlencoded' | 'formdata' | 'graphql'
  raw: string
  lang: 'json' | 'xml' | 'text' | 'html' | 'javascript'
  form: KVRow[]
  graphqlVariables?: string
}

export interface RequestAuth {
  type: 'none' | 'bearer' | 'basic' | 'apikey' | 'oauth2' | 'aws4' | 'digest'
  token: string
  username: string
  password: string
  oauth2GrantType?: string
  oauth2TokenUrl?: string
  oauth2AuthUrl?: string
  oauth2ClientId?: string
  oauth2ClientSecret?: string
  oauth2Scope?: string
  oauth2RedirectUri?: string
  oauth2AuthCode?: string
  oauth2CodeVerifier?: string
  oauth2RefreshToken?: string
  oauth2ExpiresAt?: number | null
  oidcIssuerUrl?: string
  oidcDiscoveryStatus?: 'idle' | 'loading' | 'success' | 'error'
  oidcDiscoveryError?: string
  oidcDiscovery?: {
    issuer: string
    authorizationEndpoint: string
    tokenEndpoint: string
    userinfoEndpoint?: string
    jwksUri: string
    endSessionEndpoint?: string
    scopesSupported?: string[]
    responseTypesSupported?: string[]
    codeChallengeMethodsSupported?: string[]
  }
  oidcIdToken?: string
  oidcNonce?: string
  oidcSessionExpiresAt?: number | null
  oidcUserClaims?: Record<string, unknown>
  oidcValidationError?: string
  awsAccessKeyId?: string
  awsSecretKey?: string
  awsRegion?: string
  awsService?: string
  awsSessionToken?: string
}

/** A documented response header captured from an OpenAPI spec on import. */
export interface OpenAPIResponseHeader {
  name: string
  description?: string
  example?: string
}

/** A documented response body example captured from an OpenAPI spec on import. */
export interface OpenAPIResponseExample {
  name: string
  lang: RequestBody['lang']
  raw: string
}

/** Documented response for one status code, preserved from an OpenAPI import. */
export interface OpenAPIResponseDoc {
  status: string
  description?: string
  contentType?: string
  headers?: OpenAPIResponseHeader[]
  examples?: OpenAPIResponseExample[]
}

/**
 * The full security context of an imported operation. A request only *sends* one
 * `auth`, but specs often allow alternatives (e.g. OAuth2 OR ApiKey) with several
 * flows and scopes — this keeps all of them so nothing is lost on round-trip.
 */
export interface OpenAPISecurityDoc {
  schemes: Record<string, unknown>
  requirements?: Array<Record<string, string[]>>
}

export type HttpMethod = 'GET' | 'QUERY' | 'POST' | 'PUT' | 'PATCH' | 'DELETE' | 'HEAD' | 'OPTIONS' | 'CONNECT' | 'TRACE' | 'WS' | 'SOAP' | 'GRPC'

export interface RequestItem {
  id: string
  name: string
  description?: string
  type: 'request'
  method: HttpMethod
  url: string
  params: KVRow[]
  pathParams?: KVRow[]
  headers: KVRow[]
  bodies: RequestBody[]
  activeBodyIdx: number
  auth: RequestAuth
  cookies?: KVRow[]
  scripts?: { pre?: string; post?: string; tests?: string }
  timeout?: number
  followRedirects?: boolean
  _openapiPath?: string
  _xExtensions?: Record<string, unknown>
  _openapiResponses?: OpenAPIResponseDoc[]
  _openapiSecurity?: OpenAPISecurityDoc
  assertions?: RequestAssertion[]
  psd2?: PSD2RequestConfig
  /** WebSocket settings of a `method: 'WS'` request; its saved messages are its body variants. */
  ws?: WebSocketSettings
  /** gRPC call of a `method: 'GRPC'` request: `url` is host:port, the body variants are the messages. */
  grpc?: GrpcSettings
}

/** Where a gRPC call takes its schema from: server reflection, .proto files on disk, or a compiled protoset. */
export type GrpcDescriptorKind = 'reflection' | 'proto' | 'protoset'

/** A rule of the gRPC mock: how one method answers. */
export interface GrpcMockRuleSetting {
  id: string
  name: string
  enabled: boolean
  method: string
  match: string
  /** Reply JSON; `{{request.field}}`, `{{$uuid}}` and `{{$now}}` are filled per call. A server stream takes an array. */
  response: string
  status: string
  message: string
  delayMs: number
}

/** What a gRPC request adds to a request. Paths are of this machine, like certificate paths. */
export interface GrpcSettings {
  service: string
  method: string
  /** The rpc shape of the method, saved when it is picked: Invoke knows unary from stream without the schema. */
  kind?: 'unary' | 'server' | 'client' | 'bidi'
  source: GrpcDescriptorKind
  protoFiles: string[]
  importPaths: string[]
  protosetPath: string
  /** .proto sources kept inline (an upload from the old gRPC panel, a contract opened from code). */
  inlineProtos?: Record<string, string>
  tls: boolean
  caCertPath: string
  clientCertPath: string
  clientKeyPath: string
  /** Deadline of the call in ms; 0 is the default (30 s). */
  timeoutMs: number
  mockPort?: number
  mockRules?: GrpcMockRuleSetting[]
}

/** How a WebSocket message is sent: text as typed, JSON validated and formatted, or binary (base64/hex). */
export type WebSocketPayloadMode = 'text' | 'json' | 'binary'

/** What a WebSocket request adds to a request: the handshake options, the client behaviour and its tools. */
export interface WebSocketSettings {
  /** Comma-separated subprotocols offered in the handshake. */
  subprotocols: string
  autoReconnect: boolean
  /** Seconds between reconnect attempts. */
  reconnectDelay: number
  payloadMode: WebSocketPayloadMode
  /** JavaScript run on every inbound message, with `msg` in scope. */
  onMessageScript?: string
  /** Copies of each command sent at once by the parallel send. */
  parallelCopies?: number
  /** Extra clients the parallel tab opens to the same URL. */
  parallelClients?: number
}

export type PSD2Operation = 'ais-consent' | 'pis-payment' | 'fcs-confirmation'

export interface PSD2RequestConfig {
  enabled: boolean
  operation: PSD2Operation
  qwacPath: string
  qwacPasswordRef: string
  qsealPath: string
  qsealPasswordRef: string
  keyId: string
  sign: boolean
}

export type AssertionOperator = 'eq' | 'neq' | 'gt' | 'lt' | 'gte' | 'lte' | 'contains' | 'not_contains' | 'regex' | 'exists' | 'type'

export interface RequestAssertion {
  id: string
  enabled: boolean
  target: 'statusCode' | 'responseTime' | 'header' | 'bodyText' | 'jsonPath' | 'xmlPath' | 'contentType' | 'schema' | 'arrayLength'
  operator: AssertionOperator
  path?: string
  headerName?: string
  expected?: string
  type?: 'string' | 'number' | 'boolean' | 'object' | 'array'
}

export interface AssertionResult {
  assertionId: string
  passed: boolean
  label: string
  actual: string
  expected: string
}

export interface ScriptTestResult {
  name: string
  passed: boolean
  error?: string
}

export interface ScriptRunResult {
  phase: 'pre' | 'post' | 'tests'
  passed: boolean
  durationMs: number
  tests: ScriptTestResult[]
  logs: string[]
  error?: string
}

export interface ScriptRunSummary {
  runs: ScriptRunResult[]
  mutations: Record<string, string | null>
}

export interface FolderItem {
  id: string
  name: string
  type: 'folder'
  children: TreeNode[]
}

export type TreeNode = RequestItem | FolderItem

export interface Collection {
  id: string
  name: string
  color?: string
  children: TreeNode[]
  /** Dedicated to a protocol module (WebSocket, gRPC): never shown in the API workspace. Absent for API collections. */
  scope?: 'websocket' | 'grpc'
  _openapiSpec?: string
}

export interface CollectionWorkspace {
  id: string
  name: string
  collections: Collection[]
  createdAt: string
  updatedAt: string
}

export interface EnvVariable {
  id: string
  key: string
  value: string
  enabled: boolean
  type?: 'text' | 'secret'
}

export interface Environment {
  id: string
  name: string
  private?: boolean
  variables: EnvVariable[]
}

export interface ResponseData {
  status: number
  statusText: string
  headers: Record<string, string>
  body: string
  /** When set, `body` is a preview and the full text lives in local storage under this key. */
  bodyRef?: string
  bodyBase64?: string
  contentType: string
  ms: number
  size: number
  error?: { code: string; message: string }
  scripts?: ScriptRunSummary
}

export interface RequestHistoryEntry {
  id: string
  recordedAt: string | null
  request?: RequestItem
  response: ResponseData
}

/**
 * Rail panels that can also live as a workspace tab, so a tool can be opened
 * alongside requests instead of replacing the whole main area.
 */
/** `performance` is the Performance Lab of one API: its tab carries a copy of that request. */
export type ToolTabId = 'jsonviewer' | 'apidocs' | 'performance' | 'ai'

export const TOOL_TAB_LABELS: Record<ToolTabId, string> = {
  jsonviewer: 'JSON Studio',
  apidocs: 'API Docs',
  performance: 'Performance Lab',
  ai: 'AI Studio',
}

export interface Tab {
  id: string
  /**
   * Set when this tab hosts a tool panel rather than an HTTP request.
   *
   * `request` stays required and holds a blank placeholder for tool tabs. That
   * keeps every existing `tab.request` reader working and needs no bump of the
   * persisted session schema — an older build just reads a tool tab back as an
   * empty request instead of failing to load the session.
   */
  tool?: ToolTabId
  request: RequestItem
  collectionId?: string
  workspaceId?: string
  pinned?: boolean
  /** Temporary preview; editing or explicitly keeping the tab promotes it. */
  preview?: boolean
  dirty: boolean
  response: ResponseData | null
  loading: boolean
}

export interface ContractValidationResult {
  valid: boolean
  errors: ContractError[]
  warnings: ContractWarning[]
  hasSpec: boolean
}

export interface ContractError {
  category: 'status' | 'contentType' | 'header' | 'body'
  message: string
  detail?: string
}

export interface ContractWarning {
  category: 'unknownStatus' | 'unexpectedHeader'
  message: string
}

// ─── Visual Test Orchestration (P16) ───────────────────────────────────────

export interface MockCondition {
  source: 'query' | 'header' | 'path_param' | 'body_jsonpath'
  field: string
  operator: 'eq' | 'neq' | 'contains' | 'not_contains' | 'regex' | 'exists' | 'not_exists'
  value: string
}

export function uid(): string {
  // Entropia crittografica (non Math.random): gli id finiscono in DOM, chiavi e confronti e non
  // devono essere prevedibili (S2245). getRandomValues funziona anche fuori dai contesti sicuri.
  return Array.from(crypto.getRandomValues(new Uint8Array(8)), (byte) => byte.toString(16).padStart(2, '0')).join('')
}

export function blankKVRow(): KVRow {
  return { id: uid(), key: '', value: '', enabled: true }
}

export function blankEnvVar(): EnvVariable {
  return { id: uid(), key: '', value: '', enabled: true, type: 'text' }
}

export interface HostEntry {
  id: string
  host: string     // "hostname" o "hostname:porta"
  ip: string
  enabled: boolean
  note: string
}

export interface HostsProfile {
  id: string
  name: string
  entries: HostEntry[]
}

export function blankHostEntry(): HostEntry {
  return { id: uid(), host: '', ip: '', enabled: true, note: '' }
}

export function blankBody(name = 'Body 1'): RequestBody {
  return { id: uid(), name, type: 'none', raw: '', lang: 'json', form: [] }
}

export function blankAuth(): RequestAuth {
  return { type: 'none', token: '', username: '', password: '' }
}

export function blankRequest(method: HttpMethod = 'GET', name = 'New Request'): RequestItem {
  return {
    id: uid(),
    name,
    description: '',
    type: 'request',
    method,
    url: '',
    params: [blankKVRow()],
    headers: [blankKVRow()],
    cookies: [blankKVRow()],
    bodies: [blankBody()],
    activeBodyIdx: 0,
    auth: blankAuth(),
    timeout: 0,
    followRedirects: true,
  }
}
