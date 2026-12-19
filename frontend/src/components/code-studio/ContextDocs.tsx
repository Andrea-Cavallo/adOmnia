import { DocsAuthor } from './DocsAuthor'
import { useDeferredValue, useEffect, useMemo, useState, useSyncExternalStore } from 'react'
import { ArrowUpRight, BookOpen, Pin, X } from 'lucide-react'
import { usePanelVisible } from '../layout/PanelActivity'
import { MarkdownPreview } from '../markdown/MarkdownPreview'
import { renderMarkdown } from '@/lib/markdownDoc'
import { requestHover } from '@/lib/code-studio-lsp-api'
import { isServiceSuspended } from '@/lib/code-studio/pausedServices'
import { endpointCandidatesForHandler } from '@/lib/api-code-link/resolve'
import { useDevContextStore } from '@/stores/devcontext'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { activeCodeStudioEditor, subscribeCodeStudioEditor } from './codeStudioEditorRegistry'
import { documentForModel, prepareDocument } from './codeStudioLanguageFeatures'
import { currentCodeStudioDocumentVersion } from './codeStudioLspSync'
import { symbolPathAt, useCodeStudioSymbolServer, useCodeStudioSymbolsFor } from './codeStudioSymbols'
import { findHttpRoutes } from './codeStudioHttpRoutes'
import { fileSummary, sourceNotes } from './contextSource'
import './contextDocs.css'

interface Props { active: GoIDEEditorDocument; overlay: boolean; close: () => void }

export default function ContextDocs({ active, overlay, close }: Props) {
  const { id, sessionId, relativePath, language } = active.document
  const visible = usePanelVisible()
  const editor = useSyncExternalStore(subscribeCodeStudioEditor, activeCodeStudioEditor)
  const symbols = useCodeStudioSymbolsFor(id)
  const server = useCodeStudioSymbolServer(sessionId, language)
  const snapshot = useDevContextStore(state => state.snapshots[sessionId])
  const [caret, setCaret] = useState({ line: 1, column: 1 })
  const [pinned, pin] = useState(false)
  const [hover, setHover] = useState('')
  useEffect(() => {
    if (!editor || pinned || !visible) return
    function update() {
      const model = editor?.getModel()
      const pos = editor?.getPosition()
      if (model && pos && documentForModel(model)?.document.id === id) {
        setCaret({ line: pos.lineNumber, column: pos.column })
        setHover('')
      }
    }
    update()
    const move = editor.onDidChangeCursorPosition(update)
    const change = editor.onDidChangeModel(update)
    return () => { move.dispose(); change.dispose() }
  }, [editor, id, pinned, visible])

  const { line, column } = caret
  const source = useDeferredValue(active.buffer)
  const lines = useMemo(() => source.split(/\r?\n/), [source])
  const routes = useMemo(() => language === 'go' ? findHttpRoutes(source) : [], [language, source])
  const chain = symbolPathAt(symbols, line, column)
  const symbol = chain[chain.length - 1]
  const declaration = symbol?.selectionRange.startLine ?? line
  const endpoints = useMemo(() => {
    const matches = snapshot ? endpointCandidatesForHandler({ [sessionId]: snapshot }, sessionId, relativePath, line) : []
    if (matches.length) return matches.map(({ route }) => ({ method: route.attrs.method || 'ANY', path: route.attrs.path || '/', routeId: route.id, line }))
    return routes.filter(r => r.line === line).map(r => ({ method: r.anyMethod ? 'ANY' : r.method, path: r.path, routeId: undefined, line }))
  }, [routes, snapshot, sessionId, relativePath, line])

  useEffect(() => {
    if (!editor || !visible || pinned || server.state !== 'ready') return
    let stale = false
    let task: ReturnType<typeof requestHover> | undefined
    const timer = setTimeout(async () => {
      const model = editor.getModel()
      if (!model || isServiceSuspended('hover') || documentForModel(model)?.document.id !== id) return
      try {
        const prepared = await prepareDocument(model)
        if (!prepared || stale || prepared.documentId !== id) return
        task = requestHover(sessionId, id, line, column)
        const result = await task
        const version = currentCodeStudioDocumentVersion(id)
        if (!stale && (version === null || version === result.version)) setHover(result.markdown ?? '')
      } catch { /* Local notes remain available while the server restarts. */ }
    }, 230)
    return () => { stale = true; clearTimeout(timer); void task?.cancel() }
  }, [editor, visible, pinned, server.state, sessionId, id, line, column, active.buffer])

  const location = endpoints.length ? line : declaration
  const notes = sourceNotes(lines, location)
  const markdown = hover || notes || (!symbol && !endpoints.length ? fileSummary(lines) : '')
  const html = useMemo(() => renderMarkdown(markdown), [markdown])
  const jump = (at: number) => {
    pin(false)
    const model = editor?.getModel()
    if (editor && model && documentForModel(model)?.document.id === id) {
      editor.setPosition({ lineNumber: at, column: model.getLineFirstNonWhitespaceColumn(at) || 1 })
      editor.revealLineInCenterIfOutsideViewport(at)
      editor.focus()
    } else {
      void useCodeStudioStore.getState().openLocation(relativePath, at, 1)
    }
  }
  return <aside aria-label="Context documentation" className="cs-docs" data-overlay={overlay}>
    <header>
      <BookOpen size={15} /><strong>Docs</strong>
      <button title="Pin documentation" aria-label="Pin documentation" aria-pressed={pinned} onClick={() => pin(!pinned)}><Pin size={14} /></button>
      <button title="Close documentation" aria-label="Close documentation" onClick={close}><X size={15} /></button>
    </header>
    <div className="cs-docs-scroll">
      <button className="cs-docs-source" title={relativePath} onClick={() => jump(location)}>{relativePath.split(/[\\/]/).pop()} · {location}</button>
      <DocsAuthor active={active} line={line} visible={visible} />
      {endpoints.map(endpoint => <button key={endpoint.routeId ?? endpoint.path} className="cs-docs-endpoint" title="Open in API Core"
        onClick={() => void import('@/lib/api-code-link/actions').then(m => m.openHandlerInApiWorkspace({
          sessionId, file: relativePath, line, routeId: endpoint.routeId, fallback: endpoint,
        }))}><b>{endpoint.method}</b>{endpoint.path}<ArrowUpRight size={14} /></button>)}
      {!hover && !endpoints.length && symbol && <pre>{lines[declaration - 1]?.trim() || symbol.name}</pre>}
      {markdown && <MarkdownPreview className="cs-docs-markdown" html={html} onInternalLink={href => {
        if (href.startsWith('#')) window.document.getElementById(href.slice(1))?.scrollIntoView()
      }} />}
      {!markdown && <p>{symbol ? 'No documentation on this declaration.' : 'Place the cursor on a symbol to read its documentation.'}</p>}
      {!hover && routes.length > 0 && <><h4>HTTP routes</h4>{routes.map(route =>
        <button className="cs-docs-index" key={route.line} onClick={() => jump(route.line)}><b>{route.anyMethod ? 'ANY' : route.method}</b>{route.path}</button>)}</>}
      {!hover && symbols.length > 0 && <><h4>In this file</h4>{symbols.slice(0, 60).map(item =>
        <button className="cs-docs-index" key={item.name + ':' + item.selectionRange.startLine + ':' + item.selectionRange.startColumn} onClick={() => jump(item.selectionRange.startLine)}>{item.name}<small>{item.selectionRange.startLine}</small></button>)}</>}
    </div>
    <button className="cs-docs-project" onClick={() => useCodeStudioLspStore.getState().showToolWindow('docs')}>Project documentation <ArrowUpRight size={14} /></button>
  </aside>
}
