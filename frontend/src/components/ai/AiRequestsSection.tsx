import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { useKnownUiTranslation } from '@/lib/uiI18n'
import { useAiStudioStore } from '@/stores/aiStudio'
import type { AiSavedRequest, AiVariable } from '@/lib/aiRequests-api'

const blankRequest = (): AiSavedRequest => ({
  id: '',
  name: '',
  connectionId: '',
  model: '',
  system: '',
  messages: [{ role: 'user', blocks: [{ type: 'text', text: '' }] }],
  settings: { stream: false },
  variables: [],
})

function promptOf(request: AiSavedRequest): string {
  const first = request.messages.find((m) => m.role === 'user')
  return first?.blocks.map((b) => b.text ?? '').join('') ?? ''
}

function withPrompt(request: AiSavedRequest, prompt: string): AiSavedRequest {
  const messages = request.messages.length > 0 ? request.messages : [{ role: 'user', blocks: [{ type: 'text', text: '' }] }]
  return {
    ...request,
    messages: messages.map((m, i) =>
      i === 0 && m.role === 'user' ? { ...m, blocks: [{ type: 'text', text: prompt }] } : m,
    ),
  }
}

/**
 * Saved AI requests: pick one, edit its prompt and variables, run it against
 * the selected connection. Template variables resolve from the request, the
 * active environment and the secret stores on the Go side.
 */
export function AiRequestsSection() {
  const tr = useKnownUiTranslation()
  const requests = useAiStudioStore((s) => s.requests)
  const loaded = useAiStudioStore((s) => s.requestsLoaded)
  const error = useAiStudioStore((s) => s.requestsError)
  const connections = useAiStudioStore((s) => s.connections)
  const saveRequestInput = useAiStudioStore((s) => s.saveRequestInput)
  const removeRequest = useAiStudioStore((s) => s.removeRequest)
  const executing = useAiStudioStore((s) => s.executing)
  const completion = useAiStudioStore((s) => s.completion)
  const executeError = useAiStudioStore((s) => s.executeError)
  const runRequest = useAiStudioStore((s) => s.runRequest)

  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [draft, setDraft] = useState<AiSavedRequest>(blankRequest)
  const [saving, setSaving] = useState(false)

  const selected = requests.find((r) => r.id === selectedId) ?? null

  useEffect(() => {
    if (selected) setDraft({ ...selected, messages: selected.messages.map((m) => ({ ...m, blocks: m.blocks.map((b) => ({ ...b })) })) })
    else setDraft(blankRequest())
  }, [selected])

  const update = (patch: Partial<AiSavedRequest>) => setDraft((prev) => ({ ...prev, ...patch }))

  const submit = async () => {
    setSaving(true)
    const savedId = await saveRequestInput(draft)
    setSaving(false)
    if (savedId) setSelectedId(savedId)
  }

  const setVariable = (index: number, patch: Partial<AiVariable>) => {
    const variables = [...(draft.variables ?? [])]
    variables[index] = { ...variables[index], ...patch }
    update({ variables })
  }

  return (
    <div className="grid h-full min-h-0 grid-cols-1 gap-4 overflow-y-auto p-4 lg:grid-cols-[280px_1fr]">
      <section className="flex min-h-0 flex-col gap-2">
        <div className="flex items-center justify-between">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-text-3">{tr('Saved AI requests')}</h3>
          <Button size="sm" variant="outline" onClick={() => { setSelectedId(null); setDraft(blankRequest()) }}>{tr('New request')}</Button>
        </div>
        {!loaded && <p className="text-xs text-text-3">{tr('Loading…')}</p>}
        {loaded && requests.length === 0 && (
          <p className="rounded-md border border-dashed border-border-2 p-4 text-xs text-text-3">
            {tr('No saved AI request yet. Write a prompt, pick a connection and save it.')}
          </p>
        )}
        <ul className="flex flex-col gap-1">
          {requests.map((request) => (
            <li key={request.id}>
              <button
                onClick={() => setSelectedId(request.id)}
                className={`w-full rounded-md border px-3 py-2 text-left text-sm transition-colors ${
                  selectedId === request.id ? 'border-accent bg-surface-2' : 'border-border-1 bg-surface-1 hover:bg-surface-2'
                }`}
              >
                <span className="block truncate font-medium">{request.name || tr('Untitled')}</span>
                <span className="block truncate text-xs text-text-3">{request.model || tr('connection default')}</span>
              </button>
            </li>
          ))}
        </ul>
        {error && <p className="text-xs text-danger">{error}</p>}
      </section>

      <section className="flex min-h-0 flex-col gap-3 rounded-md border border-border-1 bg-surface-1 p-4">
        <div className="flex flex-wrap items-end gap-3">
          <label className="flex min-w-40 flex-1 flex-col gap-1 text-xs">
            <span className="text-text-2">{tr('Name')}</span>
            <input
              className="rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
              value={draft.name}
              onChange={(e) => update({ name: e.target.value })}
              placeholder={tr('e.g. Release notes draft')}
            />
          </label>
          <label className="flex min-w-40 flex-col gap-1 text-xs">
            <span className="text-text-2">{tr('Connection')}</span>
            <select
              className="rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
              value={draft.connectionId ?? ''}
              onChange={(e) => update({ connectionId: e.target.value })}
            >
              <option value="">{tr('Default connection')}</option>
              {connections.map((c) => (
                <option key={c.id} value={c.id}>{c.label || c.kind}</option>
              ))}
            </select>
          </label>
          <label className="flex min-w-40 flex-col gap-1 text-xs">
            <span className="text-text-2">{tr('Model')}</span>
            <input
              className="rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
              value={draft.model ?? ''}
              onChange={(e) => update({ model: e.target.value })}
              placeholder={tr('connection default')}
            />
          </label>
        </div>

        <label className="flex flex-col gap-1 text-xs">
          <span className="text-text-2">{tr('System prompt')}</span>
          <textarea
            className="min-h-16 rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 font-mono text-xs"
            value={draft.system ?? ''}
            onChange={(e) => update({ system: e.target.value })}
          />
        </label>

        <label className="flex flex-col gap-1 text-xs">
          <span className="text-text-2">{tr('Prompt')}</span>
          <textarea
            className="min-h-32 rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 font-mono text-xs"
            value={promptOf(draft)}
            onChange={(e) => setDraft((prev) => withPrompt(prev, e.target.value))}
            placeholder={tr('Use {{variable}} to template values from the request or the active environment')}
          />
        </label>

        <div className="flex flex-col gap-1">
          <div className="flex items-center justify-between">
            <span className="text-xs text-text-2">{tr('Variables')}</span>
            <Button size="sm" variant="ghost" onClick={() => update({ variables: [...(draft.variables ?? []), { key: '', value: '', enabled: true }] })}>
              {tr('Add variable')}
            </Button>
          </div>
          {(draft.variables ?? []).map((variable, index) => (
            <div key={index} className="flex items-center gap-2">
              <input
                className="w-40 rounded-md border border-border-2 bg-surface-0 px-2 py-1 text-xs"
                value={variable.key}
                placeholder={tr('key')}
                onChange={(e) => setVariable(index, { key: e.target.value })}
              />
              <input
                className="flex-1 rounded-md border border-border-2 bg-surface-0 px-2 py-1 text-xs"
                value={variable.value}
                placeholder={tr('value')}
                onChange={(e) => setVariable(index, { value: e.target.value })}
              />
              <label className="flex items-center gap-1 text-xs text-text-3">
                <input type="checkbox" checked={variable.enabled} onChange={(e) => setVariable(index, { enabled: e.target.checked })} />
                {tr('on')}
              </label>
              <Button size="sm" variant="ghost" onClick={() => update({ variables: (draft.variables ?? []).filter((_, i) => i !== index) })}>
                {tr('Remove')}
              </Button>
            </div>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-4 text-xs">
          <label className="flex items-center gap-2">
            <span className="text-text-2">{tr('Temperature')}</span>
            <input
              type="number" step="0.1" min="0" max="2"
              className="w-20 rounded-md border border-border-2 bg-surface-0 px-2 py-1"
              value={draft.settings.temperature ?? ''}
              onChange={(e) => update({ settings: { ...draft.settings, temperature: e.target.value === '' ? undefined : Number(e.target.value) } })}
            />
          </label>
          <label className="flex items-center gap-2">
            <span className="text-text-2">{tr('Max tokens')}</span>
            <input
              type="number" min="1"
              className="w-24 rounded-md border border-border-2 bg-surface-0 px-2 py-1"
              value={draft.settings.maxTokens ?? ''}
              onChange={(e) => update({ settings: { ...draft.settings, maxTokens: e.target.value === '' ? undefined : Number(e.target.value) } })}
            />
          </label>
        </div>

        <div className="mt-auto flex items-center gap-2 border-t border-border-1 pt-3">
          <Button size="sm" disabled={saving || !draft.name.trim()} onClick={() => void submit()}>
            {saving ? tr('Saving…') : tr('Save request')}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={executing || !selected}
            onClick={() => selected && void runRequest(selected.id)}
          >
            {executing ? tr('Running…') : tr('Run')}
          </Button>
          {selected && (
            <Button size="sm" variant="ghost" onClick={() => void removeRequest(selected.id).then((ok) => ok && setSelectedId(null))}>
              {tr('Delete')}
            </Button>
          )}
        </div>

        {executeError && <p className="rounded-md border border-red-500/40 bg-red-500/10 p-2 text-xs text-danger">{executeError}</p>}
        {completion && (
          <div className="rounded-md border border-border-1 bg-surface-0 p-3">
            <div className="mb-2 flex flex-wrap gap-3 text-[11px] text-text-3">
              <span>{tr('Model')}: {completion.model || tr('(none)')}</span>
              <span>{tr('Latency')}: {completion.durationMs} ms</span>
              {completion.hasUsage && (
                <span>{tr('Tokens')}: {completion.usage.input} in / {completion.usage.output} out{completion.usage.cost ? ` · cost ${completion.usage.cost}` : ''}</span>
              )}
            </div>
            <pre className="max-h-64 overflow-auto whitespace-pre-wrap font-mono text-xs text-text-1">{completion.text || tr('(empty answer)')}</pre>
          </div>
        )}
      </section>
    </div>
  )
}
