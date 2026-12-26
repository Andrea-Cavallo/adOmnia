import { getGoIDEAIPolicy, getGoIDEToolchainSettings, type GoIDEToolchainSettings } from '@/lib/code-studio-api'
import { saveBase64File } from '@/lib/fileUtils'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useSettingsStore, type AppSettings } from '@/stores/settings'
import { networkModeOf, toolchainFormFromEnv } from './codeStudioToolchainEnv'

const SECRET_NAME = /TOKEN|SECRET|PASSW|PASS$|PAT|KEY|AUTH|CREDENTIAL|COOKIE/i
const TOKEN_VALUE = /(?:gh[pousr]_[A-Za-z0-9]{12,}|github_pat_[A-Za-z0-9_]{12,}|glpat-[A-Za-z0-9_-]{8,}|sk-(?:live|proj|ant)-[A-Za-z0-9_-]{6,}|AKIA[A-Z0-9]{12,}|AIza[A-Za-z0-9_-]{20,}|xox[baprs]-[A-Za-z0-9-]{10,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,})/i
const URL_VALUE = /\b[a-z][a-z0-9+.-]*:\/\/[^\s,;|]+/gi
const REPORTABLE_ENVIRONMENT = new Set([
  'GOPROXY', 'GOSUMDB', 'GOPRIVATE', 'GONOPROXY', 'GONOSUMDB', 'GOTOOLCHAIN',
  'GOOS', 'GOARCH', 'CGO_ENABLED', 'HTTP_PROXY', 'HTTPS_PROXY', 'ALL_PROXY', 'NO_PROXY',
])

export interface CodeStudioSettingsReportInput {
  projectName: string
  trusted: boolean
  /** .adomnia/ai-policy.json: allowed, local-only o off. */
  aiPolicy?: string
  toolchain: GoIDEToolchainSettings
  ai: Pick<AppSettings['ai'], 'enabled' | 'provider' | 'model' | 'baseURL' | 'apiKey' | 'credentialMode' | 'modelUpdatePolicy' | 'gatewayEnabled' | 'gatewayPort' | 'workspaceActionsEnabled'>
  linter: { kind?: string; available?: boolean; configPath?: string } | null
  exportedAt: string
}

/** Redact secret names and common token values; URLs retain only scheme, host and port. */
export function redactSetting(name: string, value: string): string {
  if (!value) return ''
  if (SECRET_NAME.test(name) || TOKEN_VALUE.test(value)) return '[redacted]'
  return value.replace(URL_VALUE, (candidate) => {
    try {
      const parsed = new URL(candidate)
      return `${parsed.protocol}//${parsed.host}`
    } catch {
      return '[redacted URL]'
    }
  })
}

function redactEnvironment(environment: Record<string, string | undefined> | undefined): Record<string, string> {
  return Object.fromEntries(Object.entries(environment ?? {})
    .filter((entry): entry is [string, string] => entry[1] !== undefined)
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([name, value]) => [name, REPORTABLE_ENVIRONMENT.has(name.toUpperCase()) ? redactSetting(name, value) : value ? '[redacted]' : '']))
}

function toolchainSection(config: GoIDEToolchainSettings['global'] | null | undefined) {
  if (!config) return null
  return {
    goBinary: config.goBinary || '(PATH)',
    networkMode: networkModeOf(toolchainFormFromEnv(config.environment)),
    environment: redactEnvironment(config.environment),
  }
}

/**
 * Stable JSON report of Code Studio network settings for privacy review.
 * Environment values are deny-by-default and URLs are reduced to their origin.
 */
export function codeStudioSettingsReport(input: CodeStudioSettingsReportInput): string {
  const { ai } = input
  const report = {
    format: 'adomnia-code-studio-settings',
    version: 1,
    exportedAt: input.exportedAt,
    project: { name: input.projectName, toolsTrusted: input.trusted, aiPolicy: input.aiPolicy ?? 'allowed' },
    telemetry: 'none: adOmnia sends no telemetry or analytics',
    toolchain: {
      effective: input.toolchain.project ? 'project' : 'global',
      project: toolchainSection(input.toolchain.project),
      global: toolchainSection(input.toolchain.global),
    },
    ai: {
      enabled: ai.enabled,
      provider: ai.provider,
      model: ai.model,
      baseURL: redactSetting('baseURL', ai.baseURL ?? ''),
      credentialMode: ai.credentialMode,
      apiKeyStored: !!ai.apiKey,
      modelUpdatePolicy: ai.modelUpdatePolicy,
      localGateway: ai.gatewayEnabled ? { enabled: true, port: ai.gatewayPort, bind: 'loopback' } : { enabled: false },
      workspaceActionsEnabled: ai.workspaceActionsEnabled,
    },
    linter: input.linter ? { kind: input.linter.kind ?? '', available: !!input.linter.available, projectConfig: !!input.linter.configPath } : null,
  }
  return `${JSON.stringify(report, null, 2)}\n`
}

function utf8Base64(text: string): string {
  let binary = ''
  for (const byte of new TextEncoder().encode(text)) binary += String.fromCharCode(byte)
  return btoa(binary)
}

/** Raccoglie le impostazioni della sessione e le salva con il dialogo nativo "Salva con nome". */
export async function exportCodeStudioSettingsReport(sessionId: string): Promise<void> {
  const session = useCodeStudioStore.getState().sessions.find((item) => item.id === sessionId)
  if (!session) return
  try {
    const projectName = session.project.rootPath.split(/[\\/]/).filter(Boolean).pop() ?? 'project'
    const text = codeStudioSettingsReport({
      projectName,
      trusted: session.project.authorization === 'tooling-permitted',
      aiPolicy: await getGoIDEAIPolicy(sessionId).catch(() => undefined),
      toolchain: await getGoIDEToolchainSettings(sessionId),
      ai: useSettingsStore.getState().settings.ai,
      linter: useCodeStudioLspStore.getState().linter[sessionId] ?? null,
      exportedAt: new Date().toISOString(),
    })
    const path = await saveBase64File(`${projectName}-code-studio-settings.json`, utf8Base64(text))
    if (path) useCodeStudioLspStore.setState({ message: `Settings report saved to ${path}. Name/value redaction applied; review it before sharing.` })
  } catch (error) {
    useCodeStudioLspStore.setState({ message: error instanceof Error ? error.message : String(error) })
  }
}
