import { useState, useEffect, useRef } from 'react'
import { Check, ChevronsRight, Circle, MoreHorizontal, Save, Square, Trash2, Wrench } from 'lucide-react'
import { type HttpMethod, type RequestItem } from '@/lib/types'
import { VarHighlightInput } from '@/components/ui/VarHighlightInput'
import { cn } from '@/lib/utils'
import { requestWithUrlInput, resolvedRequestUrl } from '@/lib/requestUrl'
import { useUiTranslation } from '@/lib/uiI18n'
import { usePanelActiveRef } from '@/components/layout/PanelActivity'
import { RequestCodeLinkButton } from '@/components/devsession/RequestCodeLinkButton'
import { DebugRequestButton } from '@/components/devsession/DebugRequestButton'
import { DebugScenariosButton } from '@/components/devsession/DebugScenariosButton'

import { METHODS, METHOD_COLORS } from './requestWorkspaceLayout'
export function ActiveRequestBar({
  tabId,
  request,
  isDirty,
  loading,
  vars,
  hasActiveEnv,
  onChange,
  onSend,
  onDebug,
  onCancel,
  onSave,
  onDelete,
  apiToolsOpen,
  onToggleApiTools,
  recording,
  recordingCount,
  onToggleRecording,
}: {
  tabId: string
  request: RequestItem
  isDirty: boolean
  loading?: boolean
  vars: Record<string, string>
  hasActiveEnv: boolean
  onChange: (request: RequestItem) => void
  onSend: () => void
  onDebug: () => void
  onCancel: () => void
  onSave: () => void
  onDelete: () => void
  apiToolsOpen: boolean
  onToggleApiTools: () => void
  recording: boolean
  recordingCount: number
  onToggleRecording: () => void
}) {
  const tr = useUiTranslation()
  const [savedFlash, setSavedFlash] = useState(false)
  const urlInputRef = useRef<HTMLInputElement>(null)
  const actionsRef = useRef<HTMLDetailsElement>(null)
  const liveUrl = resolvedRequestUrl(request)
  const panelActive = usePanelActiveRef()


  useEffect(() => {
    const closeActions = (event: PointerEvent | KeyboardEvent) => {
      const menu = actionsRef.current
      if (!menu?.open) return
      if (event instanceof KeyboardEvent) {
        if (event.key !== 'Escape') return
        menu.open = false
        menu.querySelector('summary')?.focus()
      } else if (!menu.contains(event.target as Node)) menu.open = false
    }
    document.addEventListener('pointerdown', closeActions)
    document.addEventListener('keydown', closeActions)
    return () => {
      document.removeEventListener('pointerdown', closeActions)
      document.removeEventListener('keydown', closeActions)
    }
  }, [])

  useEffect(() => {
    const focusUrl = () => { if (panelActive.current) urlInputRef.current?.focus() }
    document.addEventListener('adomnia:focus-url', focusUrl)
    return () => document.removeEventListener('adomnia:focus-url', focusUrl)
  }, [])

  const handleSave = () => {
    onSave()
    setSavedFlash(true)
    window.setTimeout(() => setSavedFlash(false), 1000)
  }

  return (
    <div className="api-request-bar border-b border-border-1">
      <span className="sr-only">{request.name}</span>
      <div className="api-command flex min-w-0 items-center gap-2">
        <div className="api-address flex min-w-0 flex-1 items-center">
          <select
            value={request.method}
            onChange={(e) => onChange({ ...request, method: e.target.value as HttpMethod })}
            className={cn(
              'api-method h-[var(--ui-control-h)] w-[90px] rounded-md border border-border-2 bg-surface-2 px-2 text-[12px] font-mono font-bold outline-none transition-colors focus:border-accent',
              METHOD_COLORS[request.method] ?? 'text-text-1',
            )}
            title={tr('HTTP method')}
          >
            {METHODS.map((method) => (
              <option key={method} value={method}>{method}</option>
            ))}
          </select>

          <div className="api-url h-[var(--ui-control-h)] min-w-0 flex-1 overflow-hidden rounded-md border border-border-2 bg-surface-2 transition-colors focus-within:border-accent">
            <VarHighlightInput
              value={liveUrl}
              onChange={(url) => onChange(requestWithUrlInput(request, url))}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.nativeEvent.isComposing && !e.repeat) {
                  e.preventDefault()
                  e.stopPropagation()
                  if (request.url && !loading) onSend()
                }
              }}
              resolvedVars={vars}
              hasActiveEnv={hasActiveEnv}
              placeholder="https://api.your-domain.com/v1/users or {{base_url}}/health"
              className="h-full"
              inputRef={urlInputRef}
            />
          </div>

          <RequestCodeLinkButton tabId={tabId} request={request} />
        </div>

        <details ref={actionsRef} className="api-actions">
          <summary aria-label={tr('Request actions')} title={tr('Request actions')}><MoreHorizontal size={18} /></summary>
          <div className="api-actions-menu" data-a11y-click-exempt role="presentation" onClick={() => {
            if (actionsRef.current) actionsRef.current.open = false
            actionsRef.current?.querySelector('summary')?.focus()
          }}>
        <button
          onClick={onToggleApiTools}
          title={apiToolsOpen ? tr('Hide API tools') : tr('Show API tools (redirects, timeout, cURL, encode…)')}
          aria-label={apiToolsOpen ? tr('Hide API tools') : tr('Show API tools (redirects, timeout, cURL, encode…)')}
          className={cn(
            'grid h-[var(--ui-control-h)] w-[var(--ui-control-h)] place-items-center rounded-md transition-colors',
            apiToolsOpen
              ? 'border border-accent/40 bg-accent/15 text-accent'
              : 'text-text-3 hover:bg-surface-2 hover:text-text-1',
          )}
        >
          <Wrench size={14} aria-hidden="true" />
          <span>{tr('API Tools')}</span>
        </button>

        <button
          onClick={handleSave}
          title={isDirty ? tr('Unsaved changes - Save to collection (Ctrl+S)') : tr('Save to collection (Ctrl+S)')}
          className={cn(
            'grid h-[var(--ui-control-h)] w-[var(--ui-control-h)] place-items-center rounded-md transition-all',
            savedFlash
              ? 'bg-success/10 text-success'
              : isDirty
                ? 'border border-warning/30 bg-warning/15 text-warning hover:bg-warning/25'
                : 'text-text-3 hover:bg-surface-2 hover:text-text-1',
          )}
        >
          {savedFlash ? <Check size={15} /> : <Save size={15} />}
          <span>{tr('Save to collection (Ctrl+S)')}</span>
        </button>

        <button
          onClick={onDelete}
          title={tr('Delete request')}
          className="grid h-[var(--ui-control-h)] w-[var(--ui-control-h)] place-items-center rounded-md text-text-3 transition-colors hover:bg-error/10 hover:text-error"
        >
          <Trash2 size={14} />
          <span>{tr('Delete request')}</span>
        </button>
        <button
          type="button"
          onClick={onToggleRecording}
          title={recording ? 'Stop recording API calls' : 'Record API calls into a Flow'}
          aria-label={recording ? `Stop recording API calls (${recordingCount} captured)` : 'Record API calls into a Flow'}
          aria-pressed={recording}
          className={cn(
            'api-record-action flex h-[var(--ui-control-h)] min-w-[92px] items-center justify-center gap-2 px-3 text-[11px] font-semibold',
            recording && 'is-recording',
          )}
        >
          <span className="api-record-action__indicator" aria-hidden="true">
            {recording ? <Square size={8} fill="currentColor" /> : <Circle size={9} fill="currentColor" />}
          </span>
          <span>{recording ? `Stop · ${recordingCount}` : 'Record'}</span>
        </button>

          <DebugRequestButton url={request.url} onDebug={onDebug} />
          <DebugScenariosButton tabId={tabId} request={request} />
          </div>
        </details>

        {isDirty && <button onClick={handleSave} title={tr('Save to collection (Ctrl+S)')} aria-label={tr('Save to collection (Ctrl+S)')} className="api-quick-save"><Save size={15} /><span className="api-dirty-dot" /></button>}
        {recording && <button onClick={onToggleRecording} className="api-recording-status text-error" title={tr('Stop recording API calls')}><span className="h-1.5 w-1.5 rounded-full bg-error" />{recordingCount}<Square size={10} /></button>}

        <button
          type="button"
          onClick={loading ? onCancel : onSend}
          disabled={!loading && !request.url}
          title={loading ? tr('Cancel request') : tr('Send')}
          aria-label={loading ? tr('Cancel request') : tr('Send')}
          aria-busy={loading}
          className="api-send-action api-send-nothing flex h-[var(--ui-control-h)] min-w-[132px] items-center justify-center gap-2 px-5 disabled:cursor-not-allowed disabled:opacity-40"
        >
          <span className="api-send-icon" aria-hidden="true">{loading ? <Square size={9} fill="currentColor" /> : <ChevronsRight size={14} strokeWidth={2.25} />}</span>
          <span className="api-send-label">{tr('Send')}</span>
          <span className="api-send-status" data-running={loading} aria-hidden="true" />
        </button>

      </div>
    </div>
  )
}
