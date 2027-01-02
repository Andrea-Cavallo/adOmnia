import type { RailItem } from '@/stores/app'

export type FeatureMaturity = 'core' | 'advanced' | 'lab' | 'deprecated'

export interface FeatureDef {
  id: RailItem
  title: string
  group: string
  keywords: string
  maturity: FeatureMaturity
  description?: string
  railLabel?: string
}

export interface FeatureRailItem {
  id: RailItem
  label?: string
}

export interface FeatureRailGroup {
  title: string
  items: FeatureRailItem[]
}

export interface FeatureRailCategory {
  key: string
  label: string
  code: string
  directItem?: RailItem
  groups: FeatureRailGroup[]
}

export const FEATURE_REGISTRY: FeatureDef[] = [
  { id: 'welcome', title: 'Home', group: 'Navigation', keywords: 'welcome onboarding start', maturity: 'core' },
  { id: 'collections', title: 'API Workspace', group: 'API Core', keywords: 'collections requests http rest graphql auth tests', maturity: 'core', railLabel: 'API Workspace' },
  { id: 'scenarios', title: 'Daily Scenarios', group: 'API Core', keywords: 'daily workbench quick access custom steps kafka mongodb rest mock consumer verification', maturity: 'advanced' },
  { id: 'history', title: 'Request History', group: 'API Core', keywords: 'responses history saved previous reopen search', maturity: 'core' },
  // Flows is a first-class companion to the REST Composer (including Record),
  // so it must not disappear behind the optional advanced-tools visibility gate.
  { id: 'flows', title: 'API Flows', group: 'API Core', keywords: 'workflow sequence auth extract script wait condition executable mermaid record replay', maturity: 'core', railLabel: 'Flows' },
  { id: 'apidocs', title: 'Swagger Editor', group: 'API Core', keywords: 'swagger openapi oas docs documentation reference redoc viewer spec editor collection api', maturity: 'core' },

  { id: 'websocket', title: 'WebSocket', group: 'Protocols', keywords: 'ws realtime socket frames', maturity: 'core' },
  { id: 'sse', title: 'SSE Client', group: 'Protocols', keywords: 'events stream server sent', maturity: 'advanced' },
  { id: 'broker', title: 'Broker Studio', group: 'Protocols', keywords: 'kafka topic producer consumer mqtt amqp redis nats messaging', maturity: 'core' },
  { id: 'grpc', title: 'gRPC Client', group: 'Protocols', keywords: 'protobuf rpc reflection streaming tls metadata', maturity: 'core' },
  { id: 'soap', title: 'SOAP Studio', group: 'Protocols', keywords: 'wsdl xml legacy enterprise ws-security', maturity: 'core' },

  { id: 'mock', title: 'Mock Server', group: 'API Core', keywords: 'stub simulate response replay local server', maturity: 'core' },
  { id: 'proxy', title: 'Proxy Interceptor', group: 'API Core', keywords: 'traffic intercept breakpoint ca certificate rewrite capture', maturity: 'core' },
  // Docker Lab is a Power Tools Studio workspace. Keeping it there avoids a
  // second, redundant Infrastructure entry in the primary rail.
  { id: 'dockerlab', title: 'Docker Lab', group: 'Power Tools', keywords: 'containers compose local lab dependencies kafka postgres redis', maturity: 'advanced' },
  { id: 'ssh', title: 'SSH Studio', group: 'Remote', keywords: 'ssh sftp terminal server remote host tunnel port forward socks upload download files bastion', maturity: 'advanced' },
  { id: 'kube', title: 'Kubernetes', group: 'Remote', keywords: 'kubernetes k8s cluster pod namespace context deployment logs exec', maturity: 'advanced' },

  { id: 'browser', title: 'Browser Debug', group: 'Debugging', keywords: 'cdp chrome network page debug console dom storage headers security', maturity: 'advanced', railLabel: 'Browser Debug' },
  { id: 'har', title: 'HAR Viewer', group: 'Debugging', keywords: 'archive waterfall import network capture replay', maturity: 'advanced' },
  { id: 'observe', title: 'Observability', group: 'Debugging', keywords: 'metrics logs traces local jsonl waterfall correlated request activity', maturity: 'advanced' },

  { id: 'database', title: 'Database Studio', group: 'Local Data', keywords: 'sql query db sqlite postgres mysql mongo database', maturity: 'advanced' },
  { id: 'storage', title: 'Storage Explorer', group: 'Local Data', keywords: 'bbolt persistence key value local repair raw app storage', maturity: 'advanced' },
  { id: 'vault', title: 'Vault', group: 'Local Data', keywords: 'secret credentials local vault certificate password', maturity: 'advanced' },

  { id: 'jsonviewer', title: 'JSON Studio', group: 'Power Tools', keywords: 'json tree raw graph fullscreen format validate inspect diff sort repair diagnostics', maturity: 'core', railLabel: 'JSON Studio' },
  { id: 'loginspector', title: 'Log Inspector', group: 'Power Tools', keywords: 'log logs openshift oc pod jsonl ndjson stack trace correlation trace id inspect viewer', maturity: 'core' },
  { id: 'xmltools', title: 'XML Tools', group: 'Power Tools', keywords: 'xml format validate xpath diff soap envelope', maturity: 'advanced' },
  { id: 'powertools', title: 'Power Tools', group: 'Power Tools', keywords: 'encode decode jwt uuid toolbox hash hmac regex yaml pem folder diff', maturity: 'core', railLabel: 'Extra Tools' },
  { id: 'secretscanner', title: 'Secret Scanner', group: 'Power Tools', keywords: 'credential scan security token api key private key', maturity: 'advanced' },

  { id: 'security', title: 'Security Center', group: 'Security', keywords: 'security vulnerability cve ghsa osv epss kev sbom cyclonedx spdx sarif dependency dependencies maven pom.xml go.mod reachability remediation upgrade', maturity: 'core' },

  { id: 'latex', title: 'LaTeX Studio', group: 'Diagram Studio', keywords: 'tex latex cv resume curriculum pdf document template preset', maturity: 'lab' },
  { id: 'diagrams', title: 'Diagram Studio', group: 'Diagram Studio', keywords: 'diagram flowchart architecture uml c4 microservices saga camel kafka osgi draw canvas lucidchart whiteboard', maturity: 'core', description: 'Architectures, flows and UML on an infinite canvas.' },
  { id: 'mdreader', title: 'Markdown Reader', group: 'Diagram Studio', keywords: 'markdown md readme docs documentation reader viewer preview', maturity: 'core' },
  { id: 'pdfeditor', title: 'PDF Editor & Sign', group: 'Diagram Studio', keywords: 'pdf edit annotate sign signature form fill text highlight document viewer', maturity: 'core' },

  { id: 'collab', title: 'Live Collaboration', group: 'Workspace', keywords: 'collaboration share invite lan team pair live session collection request environment', maturity: 'advanced' },
  { id: 'codestudio', title: 'Code Studio', group: 'Workspace', keywords: 'code studio ide editor project module workspace development run debug test go golang java python rust node typescript', maturity: 'core', railLabel: 'Code Studio' },
  { id: 'agents', title: 'Agent Workspace', group: 'Workspace', keywords: 'agents agent ai claude codex opencode local model ollama session project terminal parallel mcp', maturity: 'core', railLabel: 'Agents' },
  { id: 'workspace', title: 'Workspace Settings', group: 'Workspace', keywords: 'workspace import export settings local file', maturity: 'advanced' },
  { id: 'themes', title: 'Themes', group: 'Workspace', keywords: 'theme skin appearance colors design', maturity: 'advanced' },
  { id: 'templates', title: 'Templates', group: 'Workspace', keywords: 'templates snippets reusable workspace', maturity: 'advanced' },
  { id: 'plugins', title: 'Plugins', group: 'Workspace', keywords: 'extensions wasm js plugins', maturity: 'advanced' },
  { id: 'settings', title: 'Settings', group: 'Navigation', keywords: 'preferences configuration appearance', maturity: 'core' },
]

export const FEATURE_BY_ID = Object.fromEntries(
  FEATURE_REGISTRY.map((feature) => [feature.id, feature]),
) as Record<RailItem, FeatureDef>

// Log Inspector and Live Collaboration are left out on purpose: other panels and the command palette still open them.
export const RAIL_CATEGORIES: FeatureRailCategory[] = [
  {
    key: 'development', label: 'Code Studio', code: 'IDE',
    directItem: 'codestudio',
    groups: [{ title: 'Development', items: [{ id: 'codestudio' }] }],
  },
  {
    key: 'api', label: 'API Core', code: 'API',
    groups: [
      { title: 'Requests', items: ['collections', 'history', 'scenarios'].map((id) => ({ id: id as RailItem })) },
      { title: 'Design', items: ['apidocs', 'flows'].map((id) => ({ id: id as RailItem })) },
      { title: 'Mock & Intercept', items: ['mock', 'proxy'].map((id) => ({ id: id as RailItem })) },
    ],
  },
  {
    key: 'protocols', label: 'Protocols', code: 'PROTO',
    groups: [
      { title: 'Streaming', items: ['websocket', 'broker', 'sse'].map((id) => ({ id: id as RailItem })) },
      { title: 'Enterprise', items: ['grpc', 'soap'].map((id) => ({ id: id as RailItem })) },
    ],
  },
  {
    key: 'data', label: 'Local Data', code: 'DATA',
    groups: [
      { title: 'Data', items: ['database', 'vault', 'storage'].map((id) => ({ id: id as RailItem })) },
    ],
  },
  {
    key: 'docs', label: 'Diagram Studio', code: 'DIAG',
    groups: [
      { title: 'Documents', items: ['diagrams', 'mdreader', 'pdfeditor', 'latex'].map((id) => ({ id: id as RailItem })) },
    ],
  },
  {
    key: 'tools', label: 'Power Tools', code: 'TOOLS',
    groups: [
      { title: 'Focused Tools', items: ['jsonviewer', 'powertools'].map((id) => ({ id: id as RailItem })) },
      { title: 'Debugging', items: [{ id: 'browser' }] },
      { title: 'Remote', items: [{ id: 'ssh' }] },
    ],
  },
  {
    key: 'security', label: 'Security', code: 'SEC',
    groups: [
      { title: 'Security', items: ['security'].map((id) => ({ id: id as RailItem })) },
    ],
  },
  {
    key: 'workspace', label: 'Workspace', code: 'WORK',
    groups: [
      { title: 'Agents', items: [{ id: 'agents' }] },
    ],
  },
]

export const COMMAND_PALETTE_PANEL_FEATURES = FEATURE_REGISTRY.filter(
  (feature) => feature.maturity !== 'deprecated',
)

// Discovery gate only: file imports and existing workspace data keep their openers.
export const V1_HIDDEN_FEATURES: ReadonlySet<RailItem> = new Set(['latex', 'kube', 'plugins'])

export function isFeatureVisible(
  id: RailItem,
  flags: { showAdvancedFeatures: boolean; showLabFeatures: boolean },
): boolean {
  if (V1_HIDDEN_FEATURES.has(id)) return false
  if (id === 'collab') return flags.showLabFeatures
  const maturity = FEATURE_BY_ID[id]?.maturity ?? 'core'
  if (maturity === 'deprecated') return false
  if (maturity === 'lab') return flags.showLabFeatures
  if (maturity === 'advanced') return flags.showAdvancedFeatures
  return true
}

/** Rail categories with only the tools the current settings show; empty groups and categories drop out. */
export function visibleRailCategories(
  flags: { showAdvancedFeatures: boolean; showLabFeatures: boolean; pluginsEnabled?: boolean; dailyScenariosEnabled?: boolean },
): FeatureRailCategory[] {
  const shown = (id: RailItem) => {
    if (id === 'plugins' && !flags.pluginsEnabled) return false
    if (id === 'scenarios' && !flags.dailyScenariosEnabled) return false
    return isFeatureVisible(id, flags)
  }
  return RAIL_CATEGORIES.map((cat) => ({
    ...cat,
    groups: cat.groups
      .map((group) => ({ ...group, items: group.items.filter((item) => shown(item.id)) }))
      .filter((group) => group.items.length > 0),
  })).filter((cat) => cat.groups.length > 0)
}

export function getFeatureLabel(id: RailItem): string {
  const feature = FEATURE_BY_ID[id]
  return feature?.railLabel ?? feature?.title ?? id
}
