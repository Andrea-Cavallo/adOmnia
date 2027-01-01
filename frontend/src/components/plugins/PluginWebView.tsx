import { useEffect, useRef, useState } from 'react'
import { AlertTriangle, Loader2, X } from 'lucide-react'
import type { Contribution } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/plugins/models'
import {
  ExecuteAction,
  NotifyPlugin,
  PluginStorageDelete,
  PluginStorageGet,
  PluginStorageSet,
  ReadPluginAsset,
} from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/pluginmanager'
import { PluginHostProjects, PluginHostReadFile } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'
import { readPluginAssetText } from '@/lib/pluginAssets'
import { hasCapability } from '@/lib/capabilities'
import { usePluginsStore } from '@/stores/plugins'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { editorModelUri } from '@/components/code-studio/codeStudioModelUri'
import { cn } from '@/lib/utils'
import {
  buildPluginBridgeSource,
  buildPluginSrcdoc,
  isPluginBridgeCall,
  PLUGIN_BRIDGE_CHANNEL,
} from './pluginWebViewBridge'

interface PluginWebViewProps {
  contribution: Contribution
}

interface UIRequest {
  requestId: number
  kind: 'pick' | 'confirm' | 'input'
  title: string
  body?: string
  items?: { key: string; label: string; description?: string }[]
  value?: string
}

/**
 * Hosts a plugin's web view: the package HTML page in a sandboxed iframe
 * (opaque origin, no network, no storage) with the window.adomnia bridge to
 * the host. Data-access calls (asset, action, notify, storage, project.*) are
 * executed by the backend, which re-checks the plugin's capabilities; editor
 * and ui calls are interactive flows mediated by the user (editor writes go
 * through the pending-change review). Only messages from this iframe are
 * answered, and only about its own plugin.
 */
export function PluginWebView({ contribution }: PluginWebViewProps) {
  const pluginId = contribution.pluginId
  const iframeRef = useRef<HTMLIFrameElement>(null)
  const uiRespondRef = useRef<((ok: boolean, result?: unknown, error?: string) => void) | null>(null)
  const [srcdoc, setSrcdoc] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [uiRequest, setUIRequest] = useState<UIRequest | null>(null)

  useEffect(() => {
    let cancelled = false
    setSrcdoc(null)
    setError('')
    readPluginAssetText(pluginId, contribution.web ?? '')
      .then(html => {
        if (cancelled) return
        setSrcdoc(buildPluginSrcdoc(html, buildPluginBridgeSource(pluginId, contribution.id)))
      })
      .catch(err => {
        if (!cancelled) setError(err instanceof Error ? err.message : String(err))
      })
    return () => {
      cancelled = true
    }
  }, [pluginId, contribution.id, contribution.web])

  useEffect(() => {
    const permissions = () =>
      usePluginsStore.getState().plugins.find(p => p.manifest.id === pluginId)?.manifest.permissions

    const activeDocument = () => {
      const state = useCodeStudioStore.getState()
      const sessionId = state.activeSessionId
      if (!sessionId) return null
      const documentId = state.activeDocumentBySession[sessionId]
      const document = state.documents.find(d => d.document.id === documentId && d.document.sessionId === sessionId)
      return document ?? null
    }

    const onMessage = async (event: MessageEvent) => {
      if (event.source !== iframeRef.current?.contentWindow) return
      if (!isPluginBridgeCall(event.data)) return
      const msg = event.data
      const respond = (ok: boolean, result?: unknown, error?: string) => {
        iframeRef.current?.contentWindow?.postMessage(
          { channel: PLUGIN_BRIDGE_CHANNEL, direction: 'result', requestId: msg.requestId, ok, result, error },
          '*',
        )
      }
      const params = (msg.params ?? {}) as Record<string, unknown>
      const text = (key: string) => String(params[key] ?? '')
      try {
        switch (msg.method) {
          case 'asset':
            respond(true, await ReadPluginAsset(pluginId, text('path')))
            break
          case 'action': {
            const result = await ExecuteAction(pluginId, text('action'), (params.args ?? {}) as Record<string, unknown>)
            respond(result.success, result.data, result.success ? undefined : result.error)
            break
          }
          case 'notify':
            await NotifyPlugin(pluginId, text('title'), text('message'), text('kind') || 'info')
            respond(true, null)
            break
          case 'storage.get':
            respond(true, await PluginStorageGet(pluginId, text('key')))
            break
          case 'storage.set':
            await PluginStorageSet(pluginId, text('key'), text('value'))
            respond(true, null)
            break
          case 'storage.delete':
            await PluginStorageDelete(pluginId, text('key'))
            respond(true, null)
            break
          case 'project.list':
            respond(true, await PluginHostProjects(pluginId))
            break
          case 'project.readFile': {
            const sessionId = text('sessionId') || useCodeStudioStore.getState().activeSessionId || ''
            if (!sessionId) throw new Error('no active Code Studio session')
            respond(true, await PluginHostReadFile(pluginId, sessionId, text('path')))
            break
          }
          case 'editor.document': {
            if (!hasCapability(permissions(), 'editor.read')) throw new Error('permission denied: editor.document requires the editor.read capability')
            const document = activeDocument()
            if (!document) throw new Error('no active editor document')
            respond(true, {
              documentId: document.document.id,
              path: document.document.path,
              relativePath: document.document.relativePath,
              language: document.document.language,
              text: document.buffer ?? '',
            })
            break
          }
          case 'editor.replaceText': {
            if (!hasCapability(permissions(), 'editor.write')) throw new Error('permission denied: editor.replaceText requires the editor.write capability')
            const document = activeDocument()
            if (!document) throw new Error('no active editor document')
            if (useCodeStudioLspStore.getState().pendingChange) throw new Error('review or discard the pending change first')
            const buffer = document.buffer ?? ''
            const newText = text('text')
            if (newText === buffer) {
              respond(true, { changed: false })
              break
            }
            // Writes always go through the user-reviewed pending-change flow.
            const lines = buffer.split('\n')
            useCodeStudioLspStore.setState({
              pendingChange: {
                label: `${pluginId}: replace editor text`,
                files: [{
                  uri: editorModelUri(document.document),
                  path: document.document.path,
                  relativePath: document.document.relativePath,
                  documentId: document.document.id,
                  originalContent: buffer,
                  newContent: newText,
                  edits: [{
                    range: { startLine: 1, startColumn: 1, endLine: lines.length, endColumn: lines[lines.length - 1].length + 1 },
                    text: newText,
                  }],
                }],
              },
            })
            respond(true, { pending: true })
            break
          }
          case 'ui.pick':
          case 'ui.confirm':
          case 'ui.input': {
            // Interactive dialogs are mediated by the user: no capability needed.
            uiRespondRef.current = respond
            setUIRequest({
              requestId: msg.requestId,
              kind: msg.method === 'ui.pick' ? 'pick' : msg.method === 'ui.confirm' ? 'confirm' : 'input',
              title: text('title') || text('prompt') || pluginId,
              body: text('body') || undefined,
              items: Array.isArray(params.items) ? (params.items as UIRequest['items']) : undefined,
              value: params.value === undefined || params.value === null ? undefined : String(params.value),
            })
            break
          }
          default:
            respond(false, undefined, `unknown bridge method: ${msg.method}`)
        }
      } catch (err) {
        respond(false, undefined, err instanceof Error ? err.message : String(err))
      }
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [pluginId])

  const answerUI = (result: unknown) => {
    const respond = uiRespondRef.current
    uiRespondRef.current = null
    setUIRequest(null)
    respond?.(true, result)
  }

  if (error) {
    return (
      <div className="flex-1 flex flex-col items-center justify-center gap-3 text-text-3 p-6">
        <AlertTriangle size={28} className="text-error" />
        <p className="text-sm">Could not load the plugin view.</p>
        <p className="text-xs text-text-4 max-w-md text-center break-words">{error}</p>
      </div>
    )
  }

  return (
    <div className="flex-1 flex flex-col min-h-0 relative">
      {srcdoc ? (
        <iframe
          ref={iframeRef}
          title={contribution.title || contribution.id}
          srcDoc={srcdoc}
          sandbox="allow-scripts"
          className="flex-1 w-full h-full border-0 bg-surface-0"
        />
      ) : (
        <div className="flex-1 flex items-center justify-center text-text-3">
          <Loader2 size={20} className="animate-spin" />
        </div>
      )}
      {uiRequest && <UIRequestModal request={uiRequest} onAnswer={answerUI} />}
    </div>
  )
}

/** Modal host dialog for the bridge's ui.pick / ui.confirm / ui.input calls. */
function UIRequestModal({ request, onAnswer }: { request: UIRequest; onAnswer: (result: unknown) => void }) {
  const [value, setValue] = useState(request.value ?? '')

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      onAnswer(request.kind === 'confirm' ? false : null)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [request.kind, onAnswer])

  const dismiss = () => onAnswer(request.kind === 'confirm' ? false : null)

  return (
    <div className="absolute inset-0 z-10 flex items-start justify-center bg-black/50 pt-[10%]" onMouseDown={dismiss}>
      <div
        className="w-full max-w-md mx-4 rounded-lg border border-border-1 bg-surface-1 shadow-xl"
        role="dialog"
        aria-label={request.title}
        onMouseDown={event => event.stopPropagation()}
      >
        <div className="flex items-center justify-between px-4 py-3 border-b border-border-1">
          <h3 className="text-sm font-medium text-text-1 truncate">{request.title}</h3>
          <button onClick={dismiss} className="text-text-4 hover:text-text-1 transition-colors" aria-label="Close">
            <X size={14} />
          </button>
        </div>
        <div className="p-4 space-y-3">
          {request.body && <p className="text-xs text-text-2 whitespace-pre-wrap">{request.body}</p>}
          {request.kind === 'pick' && (
            <div className="max-h-64 overflow-y-auto space-y-1">
              {(request.items ?? []).map(item => (
                <button
                  key={item.key}
                  onClick={() => onAnswer(item.key)}
                  className="w-full text-left px-3 py-2 rounded-md hover:bg-surface-2 transition-colors"
                >
                  <div className="text-xs font-medium text-text-1">{item.label}</div>
                  {item.description && <div className="text-[10px] text-text-3 mt-0.5">{item.description}</div>}
                </button>
              ))}
              {(request.items ?? []).length === 0 && <p className="text-xs text-text-4">No items.</p>}
            </div>
          )}
          {request.kind === 'input' && (
            <input
              autoFocus
              value={value}
              onChange={event => setValue(event.target.value)}
              onKeyDown={event => {
                if (event.key === 'Enter') onAnswer(value)
              }}
              className="w-full px-3 py-2 text-xs rounded-md bg-surface-0 border border-border-1 text-text-1 focus:outline-none focus:border-accent"
            />
          )}
          {request.kind !== 'pick' && (
            <div className="flex justify-end gap-2 pt-1">
              <button
                onClick={dismiss}
                className="px-3 py-1.5 text-xs rounded-md bg-surface-2 text-text-2 hover:text-text-1 transition-colors"
              >
                Cancel
              </button>
              <button
                onClick={() => onAnswer(request.kind === 'confirm' ? true : value)}
                className={cn('px-3 py-1.5 text-xs rounded-md bg-accent text-white hover:opacity-90 transition-opacity')}
              >
                OK
              </button>
            </div>
          )}
        </div>
      </div>
    </div>
  )
}
