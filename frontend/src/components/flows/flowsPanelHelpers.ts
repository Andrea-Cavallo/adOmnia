import '@/styles/studioNothing.css'
import { type RunEntry } from '@/lib/flowRunner'
import { type FlowCondition, type FlowGraphDefinition, type FlowNodeDefinition, type FlowRunStatus } from '@/lib/flowStorage'
import { type RequestItem } from '@/lib/types'

export type InspectorTab = 'request' | 'response' | 'tests' | 'variables' | 'conditions'

export function normalizeName(text: string) {
  return text.trim().replace(/\s+/g, '_').replace(/[^\w.-]/g, '').toLowerCase()
}

export function nodeOverrideKey(node: FlowNodeDefinition) {
  return node.mermaidKey || normalizeName(node.label)
}

export function requestOverridesFromGraph(graph: FlowGraphDefinition): Record<string, RequestItem> {
  return Object.fromEntries(graph.nodes
    .filter((node) => node.type === 'request' && node.config.request)
    .map((node) => [nodeOverrideKey(node), node.config.request as RequestItem]))
}

export function conditionOverridesFromGraph(graph: FlowGraphDefinition): Record<string, FlowCondition> {
  return Object.fromEntries(graph.nodes
    .filter((node) => node.type === 'condition' && node.config.condition)
    .map((node) => [nodeOverrideKey(node), node.config.condition as FlowCondition]))
}

export function downloadBlob(content: string, filename: string, type: string) {
  const blob = new Blob([content], { type })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

export function exportRunMarkdown(flowName: string, run: RunEntry[]) {
  const lines = [`# Flow run: ${flowName}`, '', `Generated: ${new Date().toISOString()}`, '']
  lines.push('| Step | Status | HTTP | Duration | Error |')
  lines.push('| --- | --- | ---: | ---: | --- |')
  run.forEach((entry) => {
    lines.push(`| ${entry.nodeLabel} | ${entry.status.toUpperCase()} | ${entry.httpStatus ?? '-'} | ${Math.round(entry.durationMs)}ms | ${(entry.error ?? '').replace(/[\\|]/g, '\\$&')} |`)
  })
  return lines.join('\n')
}

export function methodTone(method?: string) {
  if (method === 'GET') return 'text-[var(--color-method-get)]'
  if (method === 'QUERY') return 'text-info'
  if (method === 'POST') return 'text-[var(--color-method-post)]'
  if (method === 'PUT') return 'text-[var(--color-method-put)]'
  if (method === 'PATCH') return 'text-[var(--color-method-patch)]'
  if (method === 'DELETE') return 'text-[var(--color-method-delete)]'
  return 'text-info'
}

export function statusTheme(status?: FlowRunStatus) {
  if (status === 'success') return 'border-success/45 bg-success/10 text-success'
  if (status === 'failed') return 'border-error/45 bg-error/10 text-error'
  if (status === 'running') return 'border-accent/60 bg-surface-2 text-text-2 ring-2 ring-accent/15'
  if (status === 'skipped') return 'border-warning/45 bg-warning/10 text-warning opacity-70'
  if (status === 'missing-binding') return 'border-warning/45 bg-warning/10 text-warning'
  if (status === 'broken') return 'border-error/45 bg-error/10 text-error'
  return 'border-border-2 bg-surface-1 text-text-2'
}

export function nodeStatusDot(status?: FlowRunStatus) {
  if (status === 'success') return 'bg-success'
  if (status === 'failed' || status === 'broken') return 'bg-error'
  if (status === 'running') return 'bg-accent'
  if (status === 'missing-binding') return 'bg-warning'
  return 'bg-border-3'
}

export function nodeFrame(status: FlowRunStatus | undefined, selected: boolean) {
  if (selected) return 'border-2 border-text-1 bg-surface-1'
  if (status === 'success') return 'border border-success/45 bg-surface-1'
  if (status === 'failed' || status === 'broken') return 'border border-error/45 bg-surface-1'
  if (status === 'running') return 'border border-accent/60 bg-surface-1'
  if (status === 'missing-binding') return 'border border-warning/45 bg-surface-1'
  return 'border border-border-2 bg-surface-1 hover:border-border-3'
}

export function graphStepLabel(node: FlowNodeDefinition) {
  if (node.type === 'start') return 'S'
  if (node.config.seq) return String(node.config.seq).padStart(2, '0')
  const raw = node.mermaidKey || node.id
  return raw.length <= 3 ? raw.toUpperCase() : raw.slice(0, 2).toUpperCase()
}

export const INSPECTOR_TABS: { id: InspectorTab; label: string }[] = [
  { id: 'request', label: 'Request' },
  { id: 'response', label: 'Response' },
  { id: 'tests', label: 'Tests' },
  { id: 'variables', label: 'Variables' },
  { id: 'conditions', label: 'Conditions' },
]
