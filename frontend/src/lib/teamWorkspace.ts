import type { Collection, Environment, RequestBody, RequestItem, TreeNode } from '@/lib/types'
import type { DbConnection } from '@/components/database/dbShared'
import type { BrokerConnectionProfile } from '@/lib/brokerConnections'
import { redactSensitiveData } from '@/lib/secretRedaction'
import { maskSecretValues } from '@/lib/secretScanner'
import { createAIRedactor } from '@/lib/aiRedaction'

/**
 * Workspace da passare a un collega in un file: API Workspace (collection), environment condivisibili,
 * connessioni database e broker (Kafka, RabbitMQ, MQTT, Redis, NATS). Le credenziali non viaggiano mai:
 * password, DSN sigillati, token e riferimenti `vault:` (cifrati con la chiave di chi esporta) restano
 * vuoti e il collega li inserisce alla prima connessione.
 */
export const TEAM_WORKSPACE_FORMAT = 'adomnia-workspace'
export const TEAM_WORKSPACE_VERSION = '1.1'

export interface TeamWorkspace {
  format: typeof TEAM_WORKSPACE_FORMAT
  version: string
  exportedAt: string
  collections: Collection[]
  environments: Environment[]
  databaseConnections: DbConnection[]
  brokerConnections: BrokerConnectionProfile[]
}

export interface TeamWorkspaceSources {
  collections: Collection[]
  environments: Environment[]
  databaseConnections: DbConnection[]
  brokerConnections: BrokerConnectionProfile[]
}

const SECRET_KEY = /(password|passwd|passphrase|token|secret|api[-_]?key|dsn)/i

/** Svuota ogni campo segreto, a qualunque profondità (config broker, tunnel SSH…). */
function blankSecrets<T>(value: T): T {
  if (Array.isArray(value)) return value.map((item) => blankSecrets(item)) as T
  if (!value || typeof value !== 'object') return value
  return Object.fromEntries(Object.entries(value).map(([key, child]) => [
    key,
    typeof child === 'string' && SECRET_KEY.test(key) ? '' : blankSecrets(child),
  ])) as T
}

function shareableDatabase(connection: DbConnection): DbConnection {
  const { credentialWarning: _warning, ...rest } = blankSecrets(connection)
  return { ...rest, savedInVault: false, extraProtected: false, autoConnect: false }
}

/** Variabili segrete e riferimenti vault: restano le chiavi, sparisce il valore. */
function shareableEnvironment(environment: Environment): Environment {
  return {
    ...environment,
    variables: environment.variables.map((variable) =>
      variable.type === 'secret' || variable.value.startsWith('vault:') ? { ...variable, value: '' } : variable),
  }
}

/** Testo libero (raw body, variabili GraphQL) non ha nomi chiave da filtrare: viene svuotato
 *  quando contiene un pattern di segreto, riconosciuto dallo scanner o dal redactor AI. */
function freeTextHasSecret(text: string): boolean {
  if (!text.trim()) return false
  return maskSecretValues(text) !== text || createAIRedactor().redact(text) !== text
}

function shareableBody(body: RequestBody): RequestBody {
  return {
    ...body,
    raw: freeTextHasSecret(body.raw) ? '' : body.raw,
    graphqlVariables: body.graphqlVariables && freeTextHasSecret(body.graphqlVariables) ? '' : body.graphqlVariables,
  }
}

function shareableNode(node: TreeNode): TreeNode {
  if (node.type === 'folder') return { ...node, children: node.children.map(shareableNode) }
  if (node.type === 'request') {
    const request = node as RequestItem
    return { ...request, bodies: (request.bodies ?? []).map(shareableBody) }
  }
  return node
}

function shareableCollection(collection: Collection): Collection {
  return { ...collection, children: collection.children.map(shareableNode) }
}

export function buildTeamWorkspace(sources: TeamWorkspaceSources, now = new Date()): TeamWorkspace {
  return redactSensitiveData({
    format: TEAM_WORKSPACE_FORMAT,
    version: TEAM_WORKSPACE_VERSION,
    exportedAt: now.toISOString(),
    collections: sources.collections.map(shareableCollection),
    environments: sources.environments.filter((environment) => !environment.private).map((environment) => shareableEnvironment(environment)),
    databaseConnections: sources.databaseConnections.filter((connection) => connection.name && (connection.host || connection.sqlitePath || connection.database || connection.dsn)).map((connection) => shareableDatabase(connection)),
    brokerConnections: sources.brokerConnections.map((profile) => ({ ...profile, config: blankSecrets(profile.config) })),
  })
}

export interface TeamWorkspaceMerge {
  databaseConnections: DbConnection[]
  brokerConnections: BrokerConnectionProfile[]
  added: { databases: number; brokers: number }
}

/**
 * Connessioni del file aggiunte a quelle locali: una con lo stesso nome e driver/protocollo esiste già
 * e resta com'è (con le sue credenziali), le nuove prendono un id nuovo.
 */
export function mergeTeamConnections(
  current: { databaseConnections: DbConnection[]; brokerConnections: BrokerConnectionProfile[] },
  incoming: Pick<TeamWorkspace, 'databaseConnections' | 'brokerConnections'>,
  newId: () => string = () => crypto.randomUUID(),
): TeamWorkspaceMerge {
  const dbKeys = new Set(current.databaseConnections.map((connection) => `${connection.driver}|${connection.name}`))
  const databases = (incoming.databaseConnections ?? []).filter((connection) => !dbKeys.has(`${connection.driver}|${connection.name}`))
    .map((connection) => ({ ...connection, id: newId() }))
  const brokerKeys = new Set(current.brokerConnections.map((profile) => `${profile.protocol}|${profile.name}`))
  const brokers = (incoming.brokerConnections ?? []).filter((profile) => !brokerKeys.has(`${profile.protocol}|${profile.name}`))
    .map((profile) => ({ ...profile, id: newId(), updatedAt: new Date().toISOString() }))
  return {
    databaseConnections: [...current.databaseConnections, ...databases],
    brokerConnections: [...brokers, ...current.brokerConnections],
    added: { databases: databases.length, brokers: brokers.length },
  }
}

/** Il file è un workspace adOmnia con connessioni (le versioni precedenti hanno solo collection ed environment). */
export function parseTeamWorkspace(text: string): TeamWorkspace {
  const parsed = JSON.parse(text) as Partial<TeamWorkspace>
  if (parsed.format !== TEAM_WORKSPACE_FORMAT) throw new Error('Not an adOmnia workspace file')
  return {
    format: TEAM_WORKSPACE_FORMAT,
    version: parsed.version ?? '1.0',
    exportedAt: parsed.exportedAt ?? '',
    collections: Array.isArray(parsed.collections) ? parsed.collections : [],
    environments: Array.isArray(parsed.environments) ? parsed.environments : [],
    databaseConnections: Array.isArray(parsed.databaseConnections) ? parsed.databaseConnections : [],
    brokerConnections: Array.isArray(parsed.brokerConnections) ? parsed.brokerConnections : [],
  }
}
