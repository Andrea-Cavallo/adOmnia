import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/button'
import { PasswordInput, TextInput } from '@/components/settings/SettingsFields'
import { useKnownUiTranslation } from '@/lib/uiI18n'
import { useAiStudioStore } from '@/stores/aiStudio'
import type { AiConnectionInput } from '@/lib/aiRequests-api'

const EMPTY_FORM: AiConnectionInput = { kind: 'openai', label: '', baseUrl: '', key: '', model: '' }

/**
 * Saved AI connections: metadata lives in bbolt, API keys live in the OS
 * keyring and are write-only from this panel.
 */
export function AiConnectionsSection() {
  const tr = useKnownUiTranslation()
  const connections = useAiStudioStore((s) => s.connections)
  const metadata = useAiStudioStore((s) => s.connectionMetadata)
  const loaded = useAiStudioStore((s) => s.connectionsLoaded)
  const error = useAiStudioStore((s) => s.connectionsError)
  const modelsByConnection = useAiStudioStore((s) => s.modelsByConnection)
  const modelsError = useAiStudioStore((s) => s.modelsError)
  const discovery = useAiStudioStore((s) => s.discovery)
  const discovering = useAiStudioStore((s) => s.discovering)
  const saveConnectionInput = useAiStudioStore((s) => s.saveConnectionInput)
  const removeConnection = useAiStudioStore((s) => s.removeConnection)
  const makeDefaultConnection = useAiStudioStore((s) => s.makeDefaultConnection)
  const loadModels = useAiStudioStore((s) => s.loadModels)
  const discoverLocal = useAiStudioStore((s) => s.discoverLocal)

  const [editingId, setEditingId] = useState<string | null>(null)
  const [form, setForm] = useState<AiConnectionInput>(EMPTY_FORM)
  const [saving, setSaving] = useState(false)

  const kinds = metadata?.kinds ?? []
  const editing = connections.find((c) => c.id === editingId) ?? null

  useEffect(() => {
    if (editing) {
      setForm({ id: editing.id, kind: editing.kind, label: editing.label, baseUrl: editing.baseUrl, key: '', model: editing.model })
    } else {
      setForm(EMPTY_FORM)
    }
  }, [editing])

  const startNew = () => {
    setEditingId(null)
    const first = kinds[0]
    setForm({ ...EMPTY_FORM, kind: first?.kind ?? 'openai', baseUrl: first?.baseUrl ?? '' })
  }

  const pickKind = (kind: string) => {
    const meta = kinds.find((k) => k.kind === kind)
    setForm((prev) => ({ ...prev, kind, baseUrl: meta?.baseUrl ?? prev.baseUrl }))
  }

  const submit = async () => {
    setSaving(true)
    const ok = await saveConnectionInput(form)
    setSaving(false)
    if (ok) {
      setEditingId(null)
      setForm(EMPTY_FORM)
    }
  }

  return (
    <div className="grid h-full min-h-0 grid-cols-1 gap-4 overflow-y-auto p-4 lg:grid-cols-2">
      <section className="flex min-h-0 flex-col gap-2">
        <div className="flex items-center justify-between">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-text-3">{tr('Saved connections')}</h3>
          <Button size="sm" variant="outline" onClick={startNew}>{tr('New connection')}</Button>
        </div>
        {!loaded && <p className="text-xs text-text-3">{tr('Loading…')}</p>}
        {loaded && connections.length === 0 && (
          <p className="rounded-md border border-dashed border-border-2 p-4 text-xs text-text-3">
            {tr('No AI connection yet. Add one to run saved AI requests and the agent.')}
          </p>
        )}
        <ul className="flex flex-col gap-2">
          {connections.map((connection) => (
            <li key={connection.id} className="rounded-md border border-border-1 bg-surface-1 p-3">
              <div className="flex items-center justify-between gap-2">
                <div className="min-w-0">
                  <p className="truncate text-sm font-medium">
                    {connection.label || connection.kind}
                    {connection.default && <span className="ml-2 text-xs text-accent">{tr('Default')}</span>}
                  </p>
                  <p className="truncate text-xs text-text-3">{connection.baseUrl || connection.kind} · {connection.model || tr('no model')}</p>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  {!connection.default && (
                    <Button size="sm" variant="ghost" onClick={() => void makeDefaultConnection(connection.id)}>{tr('Make default')}</Button>
                  )}
                  <Button size="sm" variant="ghost" onClick={() => setEditingId(connection.id)}>{tr('Edit')}</Button>
                  <Button size="sm" variant="ghost" onClick={() => void loadModels(connection.id)}>{tr('Models')}</Button>
                  <Button size="sm" variant="ghost" onClick={() => void removeConnection(connection.id)}>{tr('Delete')}</Button>
                </div>
              </div>
              {!connection.hasKey && <p className="mt-1 text-xs text-amber-500">{tr('No API key stored for this connection.')}</p>}
              {(modelsByConnection[connection.id] ?? []).length > 0 && (
                <ul className="mt-2 flex flex-wrap gap-1">
                  {modelsByConnection[connection.id].map((model) => (
                    <li key={model.id} className="rounded border border-border-2 px-1.5 py-0.5 text-[11px] text-text-2">{model.id}</li>
                  ))}
                </ul>
              )}
            </li>
          ))}
        </ul>
        {modelsError && <p className="text-xs text-danger">{modelsError}</p>}
        <div className="mt-2">
          <Button size="sm" variant="outline" disabled={discovering} onClick={() => void discoverLocal()}>
            {discovering ? tr('Probing local runtimes…') : tr('Discover local models')}
          </Button>
          {discovery && discovery.servers.length === 0 && (
            <p className="mt-1 text-xs text-text-3">{tr('No local OpenAI-compatible runtime answered.')}</p>
          )}
          {discovery?.servers.map((server) => (
            <div key={server.baseUrl} className="mt-2 rounded-md border border-border-1 bg-surface-1 p-2 text-xs">
              <p className="font-medium">{server.name} <span className="text-text-3">{server.baseUrl}</span></p>
              <p className="text-text-3">{server.models.map((m) => m.id).join(', ') || tr('no models listed')}</p>
            </div>
          ))}
        </div>
      </section>

      <section className="flex min-h-0 flex-col gap-3 rounded-md border border-border-1 bg-surface-1 p-4">
        <h3 className="text-xs font-semibold uppercase tracking-wide text-text-3">
          {editing ? tr('Edit connection') : tr('New connection')}
        </h3>
        <label className="flex flex-col gap-1 text-xs">
          <span className="text-text-2">{tr('Provider kind')}</span>
          <select
            className="rounded-md border border-border-2 bg-surface-0 px-2 py-1.5 text-sm"
            value={form.kind}
            onChange={(e) => pickKind(e.target.value)}
          >
            {kinds.map((kind) => (
              <option key={kind.kind} value={kind.kind}>{kind.label}</option>
            ))}
          </select>
        </label>
        <TextInput label={tr('Label')} desc={tr('A name you recognize')} value={form.label} onChange={(v) => setForm((p) => ({ ...p, label: v }))} />
        <TextInput label={tr('Base URL')} desc={tr('The OpenAI-compatible or Anthropic API base')} value={form.baseUrl} onChange={(v) => setForm((p) => ({ ...p, baseUrl: v }))} />
        <PasswordInput
          label={tr('API key')}
          desc={editing ? tr('Leave empty to keep the stored key') : tr('Stored in the OS keyring, never shown again')}
          value={form.key ?? ''}
          onChange={(v) => setForm((p) => ({ ...p, key: v }))}
        />
        <TextInput label={tr('Model')} desc={tr('Default model for this connection')} value={form.model} onChange={(v) => setForm((p) => ({ ...p, model: v }))} />
        {error && <p className="text-xs text-danger">{error}</p>}
        <div className="mt-auto flex items-center gap-2">
          <Button size="sm" disabled={saving || !form.kind} onClick={() => void submit()}>
            {saving ? tr('Saving…') : tr('Save connection')}
          </Button>
          {editing && (
            <Button size="sm" variant="ghost" onClick={() => { setEditingId(null); setForm(EMPTY_FORM) }}>{tr('Cancel')}</Button>
          )}
        </div>
      </section>
    </div>
  )
}
