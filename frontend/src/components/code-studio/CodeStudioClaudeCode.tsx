import { localSessions } from '@/lib/code-studio/remoteSession'
import { Fragment, useEffect, useState } from 'react'
import { AlertCircle, Download, ExternalLink } from 'lucide-react'
import { Browser } from '@wailsio/runtime'
import type { GoIDESession } from '@/lib/code-studio-api'
import type { MilkSettings } from '@/lib/milk-api'
import * as ClaudeBindings from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/claudecode'
import { BRAND_ICONS } from '@/lib/brandIcons.generated'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { diagnoseClaudeCode, getClaudeCodeLog, installClaudeCodeAdapter, inspectClaudeCode, useClaudeCodeStore, type ClaudeCodeConfig, type ClaudeCodeDiagnosis } from '@/stores/claudeCode'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { CodeStudioAgentChat, type ChatAgent } from './CodeStudioAgentChat'
import { CodeStudioAlert, CodeStudioButton, CodeStudioModal } from './CodeStudioModal'
import { AgentPermissionRules } from './AgentPermissionRules'

const ADAPTER_URL = 'https://github.com/agentclientprotocol/claude-agent-acp'
const BUTTON = 'gs-btn gs-btn-secondary gs-btn-sm'

function formatEnvironment(env: Record<string, string | undefined> | undefined): string {
  return Object.entries(env ?? {}).filter((entry): entry is [string, string] => entry[1] !== undefined).sort(([left], [right]) => left.localeCompare(right)).map(([name, value]) => `${name}=${value}`).join('\n')
}

function parseEnvironment(value: string): Record<string, string> {
  return Object.fromEntries(value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean).map((line) => {
    const separator = line.indexOf('=')
    return separator < 0 ? [line, ''] : [line.slice(0, separator).trim(), line.slice(separator + 1)]
  }))
}

function diagnosisLog(diagnosis: ClaudeCodeDiagnosis): string[] {
  const lines = diagnosis.steps.map((step) => `[${step.status.toUpperCase()}] ${step.name}: ${step.detail}`)
  if (diagnosis.command) lines.push(`Command: ${diagnosis.command} ${(diagnosis.arguments ?? []).join(' ')}`.trim())
  for (const [name, path] of Object.entries(diagnosis.paths ?? {})) lines.push(`${name}: ${path}`)
  lines.push(`Proxy: ${diagnosis.proxy || 'system/default'}`, `CA: ${diagnosis.caFile || 'system trust store'}`)
  return [...lines, ...(diagnosis.lastStderr ?? [])]
}

/** Claude's mark in its brand color (Simple Icons): readable on light and dark themes. */
export function ClaudeLogo({ size = 16, className = '' }: { size?: number; className?: string }) {
  return (
    <svg viewBox="0 0 24 24" width={size} height={size} fill={`#${BRAND_ICONS.claude.hex}`} aria-hidden="true" className={`shrink-0 ${className}`}>
      <path d={BRAND_ICONS.claude.path} />
    </svg>
  )
}

const CLAUDE: ChatAgent = {
  sessionControls: root => ClaudeBindings.SessionControls(root),
  setSessionControl: (root, id, value) => ClaudeBindings.SetSessionControl(root, id, value),
  tool: 'claude',
  name: 'Claude Code',
  store: useClaudeCodeStore,
  Logo: ClaudeLogo,
  suggestions: ['What does this project do?', 'Find possible bugs in the open file', 'Write tests for the open file'],
  intro: 'Claude Code works in this folder with its own tools; it asks before editing files or running commands.',
  setupHint: 'Enable Claude Code in its settings. It uses your `claude` login and needs Node.js.',
  setupTitle: (status) => status?.state === 'not-installed' ? 'Claude Code needs Node.js'
    : status?.state === 'starting' ? 'Starting Claude Code…'
      : 'Claude Code is not running',
  setupAction: () => 'Open Claude Code settings',
}

export function CodeStudioClaudeChat(props: { session: GoIDESession; document?: GoIDEEditorDocument | null }) {
  return <CodeStudioAgentChat agent={CLAUDE} {...props} />
}

/**
 * What Claude Code will use in the active project, read from the same settings files it reads
 * (managed, ~/.claude/settings.json, .claude/settings.json, .claude/settings.local.json).
 * Enterprise backends (Bedrock, Vertex AI, Foundry, gateways) are configured there, not in adOmnia.
 */
function ConfigurationSection({ config }: { config: ClaudeCodeConfig }) {
  const facts = [
    ['Model', config.model || 'Claude Code default'],
    ['Region', config.region],
    ['AWS profile', config.profile],
    ['Endpoint', config.endpoint],
  ].filter(([, value]) => value)
  return (
    <section className="flex flex-col gap-2.5">
      <h3 className="gs-section-title">Configuration</h3>
      <p className="text-[12.5px] text-text-1"><span className="font-semibold">{config.providerLabel}</span> <span className="text-text-3">· read from Claude Code&apos;s own settings, as Claude Code will see them in this project</span></p>
      {(config.warnings ?? []).map((warning) => <CodeStudioAlert key={warning} icon={AlertCircle}>{warning}</CodeStudioAlert>)}
      <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-[12px]">
        {facts.map(([label, value]) => <Fragment key={label}><dt className="text-text-3">{label}</dt><dd className="gs-mono min-w-0 truncate text-text-1">{value}</dd></Fragment>)}
        {!!config.helpers?.length && <><dt className="text-text-3">Credential helpers</dt><dd className="gs-mono min-w-0 truncate text-text-1">{config.helpers.join(', ')}</dd></>}
      </dl>
      {!!config.variables?.length && (
        <table className="gs-surface w-full text-[11.5px]">
          <tbody>
            {config.variables.map((variable) => (
              <tr key={variable.name} className="border-b border-border-1 last:border-0">
                <td className="gs-mono px-2 py-1 text-text-2">{variable.name}</td>
                <td className="gs-mono max-w-[200px] truncate px-2 py-1 text-text-1">{variable.value}</td>
                <td className="px-2 py-1 text-text-4">{variable.source}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <ul className="flex flex-col gap-0.5 text-[11px] text-text-4">
        {(config.files ?? []).map((file) => <li key={file.path} className="gs-mono truncate" title={file.error || undefined}>{file.found ? (file.error ? '✗' : '✓') : '·'} {file.scope}: {file.path}</li>)}
      </ul>
    </section>
  )
}

/** Claude Code settings in Code Studio: enable, adapter path, login vs API key, permissions, logs. */
export function CodeStudioClaudeDialog() {
  const open = useClaudeCodeStore((state) => state.dialogOpen)
  const settings = useClaudeCodeStore((state) => state.settings)
  useEffect(() => {
    if (open) void useClaudeCodeStore.getState().ensure()
  }, [open])
  // The form is mounted per opening, so the draft starts from the stored settings without a sync effect.
  return open && settings ? <ClaudeDialogForm settings={settings} /> : null
}

function ClaudeDialogForm({ settings }: { settings: MilkSettings }) {
  const open = true
  const status = useClaudeCodeStore((state) => state.status)
  const busy = useClaudeCodeStore((state) => state.busy)
  const error = useClaudeCodeStore((state) => state.error)
  const [draft, setDraft] = useState<MilkSettings>(() => ({ ...settings }))
  const [log, setLog] = useState<string[] | null>(null)
  const [config, setConfig] = useState<ClaudeCodeConfig | null>(null)
  const [diagnosis, setDiagnosis] = useState<ClaudeCodeDiagnosis | null>(null)
  const [actionBusy, setActionBusy] = useState(false)
  const root = useCodeStudioStore((state) => localSessions(state.sessions).find((session) => session.id === state.activeSessionId)?.project.realPath ?? '')
  const close = () => useClaudeCodeStore.getState().setDialogOpen(false)

  useEffect(() => {
    let active = true
    void inspectClaudeCode(root).then((next) => { if (active) setConfig(next) }, () => { if (active) setConfig(null) })
    return () => { active = false }
  }, [root])

  const save = async () => {
    if (await useClaudeCodeStore.getState().saveSettings(draft)) close()
  }

  const diagnose = async () => {
    setActionBusy(true)
    try {
      const result = await diagnoseClaudeCode(root)
      setDiagnosis(result)
      setLog(diagnosisLog(result))
    } finally {
      setActionBusy(false)
    }
  }

  const installAdapter = async () => {
    setActionBusy(true)
    try {
      await installClaudeCodeAdapter()
      await useClaudeCodeStore.getState().ensure()
    } finally {
      setActionBusy(false)
    }
  }

  return (
    <CodeStudioModal
      open={open}
      onClose={close}
      size="md"
      divided
      icon={ClaudeLogo}
      title="Claude Code"
      subtitle={<span className="text-text-3">{status?.message || status?.state || 'disabled'}{status?.version ? ` · adapter ${status.version}` : ''}</span>}
      actions={<label className="gs-check mr-1 text-[12.5px]"><input type="checkbox" checked={draft.enabled} onChange={(event) => setDraft({ ...draft, enabled: event.target.checked })} /> Enabled</label>}
      footer={<>
        <CodeStudioButton variant="ghost" onClick={close}>Cancel</CodeStudioButton>
        <CodeStudioButton variant="primary" loading={busy} onClick={() => void save()}>Save</CodeStudioButton>
      </>}
    >
      {error && <CodeStudioAlert icon={AlertCircle}>{error}</CodeStudioAlert>}

      <section className="flex flex-col gap-2.5">
        <h3 className="gs-section-title">Agent</h3>
        <p className="text-[12.5px] text-text-2">
          adOmnia talks to Claude Code through its official ACP adapter. It uses an installed adapter or the existing offline npm cache and never downloads during startup.
          It uses the account you logged in with <span className="gs-mono">claude</span>; run <span className="gs-mono">claude</span> once in a terminal if you never did.
        </p>
        <div className="flex flex-wrap gap-2">
          <button type="button" onClick={() => void Browser.OpenURL(ADAPTER_URL)} className={BUTTON}><ExternalLink size={12} /> claude-agent-acp</button>
          <CodeStudioButton small variant={status?.state === 'not-installed' ? 'primary' : 'secondary'} icon={Download} loading={actionBusy} disabled={busy || actionBusy} onClick={() => void installAdapter()}>Install adapter</CodeStudioButton>
          <button type="button" disabled={busy || !settings.enabled} onClick={() => void useClaudeCodeStore.getState().restart()} className={BUTTON}>Restart</button>
          <button type="button" disabled={actionBusy} onClick={() => void diagnose()} className={BUTTON}>Test connection</button>
          <button type="button" onClick={() => void getClaudeCodeLog().then(setLog)} className={BUTTON}>Show logs</button>
        </div>
        {log && <pre className="gs-surface gs-mono max-h-44 overflow-auto p-3 text-[11px] leading-5 text-text-3">{log.length ? log.join('\n') : 'No log lines yet.'}</pre>}
      </section>

      {config && <ConfigurationSection config={config} />}

      <section className="flex flex-col gap-2.5">
        <h3 className="gs-section-title">Account</h3>
        <label className="gs-check">
          <input type="checkbox" checked={!!draft.ignoreApiKey} onChange={(event) => setDraft({ ...draft, ignoreApiKey: event.target.checked })} />
          Use my Claude login, ignore <span className="gs-mono">ANTHROPIC_API_KEY</span>
        </label>
        <p className="text-[11.5px] text-text-4">When that variable is set, Claude Code bills the API key instead of your Pro/Max plan.</p>
      </section>

      <section className="flex flex-col gap-2.5">
        <h3 className="gs-section-title">Adapter</h3>
        <input
          value={draft.binaryPath}
          onChange={(event) => setDraft({ ...draft, binaryPath: event.target.value })}
          placeholder="Found on PATH, npm global folders or adOmnia's managed tools"
          className="gs-input gs-mono text-[12px]"
          aria-label="Claude Code adapter path"
        />
        {status?.binary && <p className="text-[11.5px] text-text-4">In use: <span className="gs-mono">{status.binary}</span></p>}
      </section>

      <section className="flex flex-col gap-2.5">
        <h3 className="gs-section-title">Environment and arguments</h3>
        <textarea
          value={formatEnvironment(draft.env)}
          onChange={(event) => setDraft({ ...draft, env: parseEnvironment(event.target.value) })}
          placeholder={'CLAUDE_CODE_USE_BEDROCK=1\nAWS_REGION=eu-west-1'}
          className="gs-input gs-mono min-h-20 text-[12px]"
          aria-label="Claude Code environment variables"
        />
        <textarea
          value={(draft.extraArgs ?? []).join('\n')}
          onChange={(event) => setDraft({ ...draft, extraArgs: event.target.value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean) })}
          placeholder="One extra adapter argument per line"
          className="gs-input gs-mono min-h-16 text-[12px]"
          aria-label="Claude Code adapter arguments"
        />
        <p className="text-[11.5px] text-text-4">Project and managed Claude settings override the process environment; values remain in the local settings file and are redacted from diagnostics.</p>
        {diagnosis && <p className="text-[11.5px] text-text-4">Effective network: proxy <span className="gs-mono">{diagnosis.proxy || 'system/default'}</span> · CA <span className="gs-mono">{diagnosis.caFile || 'system trust store'}</span></p>}
      </section>

      <section className="flex flex-col gap-2.5">
        <h3 className="gs-section-title">Tool permissions</h3>
        <label className="gs-check">
          <input type="checkbox" checked={draft.skipPermissions} onChange={(event) => setDraft({ ...draft, skipPermissions: event.target.checked })} />
          Approve every tool call without asking
        </label>
        {draft.skipPermissions && <CodeStudioAlert icon={AlertCircle}>Claude Code will run shell commands and edit files in the project without confirmation.</CodeStudioAlert>}
        <AgentPermissionRules rules={draft.permissionRules} onChange={(permissionRules) => setDraft({ ...draft, permissionRules })} />
        <label className="gs-check">
          <input type="checkbox" checked={!draft.disableBuiltinMcp} onChange={(event) => setDraft({ ...draft, disableBuiltinMcp: !event.target.checked })} />
          Give the agent adOmnia's collections and mock server (MCP)
        </label>
      </section>
    </CodeStudioModal>
  )
}
