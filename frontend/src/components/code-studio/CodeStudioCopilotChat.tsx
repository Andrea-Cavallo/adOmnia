import { ChatConnectionDetails, ChatContext, useCodeStudioChatHeader } from './CodeStudioChatChrome'
import { ProjectRulesToggle } from './ProjectRulesToggle'
import { withContentKeys } from '@/lib/contentKeys'
import { GitHubMark } from './CodeStudioCopilotStatus'
import { Fragment, memo, useEffect, useRef, useState } from 'react'
import { useCodeStudioAssistantStore } from '@/stores/codeStudioAssistant'
import { Check, ChevronDown, Code2, Copy, FileCode2, FolderTree, Plus, Send, Settings2, Square, TextSelect } from 'lucide-react'
import type { GoIDESession } from '@/lib/code-studio-api'
import { useToolView } from './studioToolState'
import type { CopilotChatSelection } from '@/lib/copilot-api'
import { useCopilotStore, type CopilotChatMessage } from '@/stores/copilot'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { activeCodeStudioEditor } from './codeStudioEditorRegistry'
import { editorModelUri } from './codeStudioModelUri'
import { copilotChatIdentity } from './codeStudioCopilotIdentity'

interface CodeStudioCopilotChatProps {
  session: GoIDESession
  document: GoIDEEditorDocument | null
}

export function selectedRange(document: GoIDEEditorDocument | null): CopilotChatSelection | null {
  const editor = activeCodeStudioEditor()
  const selection = editor?.getSelection()
  if (!document || !editor || !selection || selection.isEmpty() || editor.getModel()?.uri.toString() !== editorModelUri(document.document)) return null
  return {
    startLine: selection.startLineNumber - 1,
    startCharacter: selection.startColumn - 1,
    endLine: selection.endLineNumber - 1,
    endCharacter: selection.endColumn - 1,
  }
}

// Memoizzato: durante lo streaming cambia solo l'ultimo messaggio.
const MessageView = memo(function MessageView({ message }: { message: CopilotChatMessage }) {
  return (
    <article className={message.role === 'user' ? 'studio-chat-message-user' : 'studio-chat-message-agent'}>
      <div className="studio-chat-message-author">{message.role === 'user' ? 'You' : <><GitHubMark size={10} />Copilot</>}</div>
      <div className="studio-chat-message-copy"><MessageBody message={message} /></div>
      {!!message.context?.length && <div className="mt-2 flex flex-wrap gap-1">{message.context.map((item) => <span key={item} className="rounded bg-surface-0/60 px-1.5 py-0.5 text-[11px] text-text-4">{item}</span>)}</div>}
    </article>
  )
})

function MessageBody({ message }: { message: CopilotChatMessage }) {
  const blocks = message.content.split(/(```[\s\S]*?```)/g).filter(Boolean)
  if (!message.content && message.role === 'assistant') return <span className="text-text-4">Thinking…</span>
  return (
    <div className="space-y-2 whitespace-pre-wrap break-words">
      {withContentKeys(blocks, (block) => block).map(({ key, item: block }) => {
        if (!block.startsWith('```')) return <Fragment key={key}>{block}</Fragment>
        const body = block.slice(3, -3)
        const newline = body.indexOf('\n')
        const language = newline >= 0 ? body.slice(0, newline).trim() : ''
        const code = newline >= 0 ? body.slice(newline + 1) : body
        return (
          <div key={key} className="overflow-hidden rounded-lg border border-border-1 bg-surface-0">
            <div className="flex h-7 items-center px-2 text-[12px] uppercase tracking-wide text-text-4"><Code2 size={11} className="mr-1" />{language || 'code'}<button type="button" className="ml-auto hover:text-text-1" onClick={() => void navigator.clipboard.writeText(code)} title="Copy code"><Copy size={11} /></button></div>
            <pre className="overflow-x-auto border-t border-border-1 p-2 font-mono text-[13px] leading-4 text-text-2"><code>{code}</code></pre>
          </div>
        )
      })}
      {message.stopped && <div className="text-[12px] text-warning">Stopped</div>}
    </div>
  )
}

/** Provider, host, account e modello sempre visibili: si sa a chi va il codice prima di inviarlo. */
function ChatIdentityBar({ root, model }: { root: string; model?: string }) {
  const status = useCopilotStore((state) => state.status)
  const settings = useCopilotStore((state) => state.settings)
  const identity = copilotChatIdentity({ status, settings, root, model })
  const title = [
    identity.provider && `Provider: ${identity.provider}${identity.deployment ? ` (${identity.deployment})` : ''}`,
    identity.host && `Host: ${identity.host}${identity.configuredOnly ? ' (configured, not connected)' : ''}`,
    identity.account && `Account: ${identity.account}`,
    identity.model,
  ].filter(Boolean).join('\n')
  return <ChatConnectionDetails title={title}><strong>{identity.provider}</strong><span>{identity.host}</span>{identity.account && <span>@{identity.account}</span>}<span>{identity.model}</span></ChatConnectionDetails>
}

function ContextToggle({ active, disabled, icon: Icon, label, onClick }: { active: boolean; disabled?: boolean; icon: typeof FileCode2; label: string; onClick: () => void }) {
  return <button type="button" disabled={disabled} aria-pressed={active} onClick={onClick} className={`flex h-6 items-center gap-1 rounded-md border px-1.5 text-[12px] ${active ? 'border-accent/40 bg-accent/10 text-accent' : 'border-border-1 text-text-4 hover:text-text-2'} disabled:cursor-not-allowed disabled:opacity-40`}><Icon size={10} />{label}</button>
}

export function CodeStudioCopilotChat({ session, document }: CodeStudioCopilotChatProps) {
  const chrome = useCodeStudioChatHeader()
  const root = session.project.realPath
  const status = useCopilotStore((state) => state.status)
  const thread = useCopilotStore((state) => state.chatThreads[root])
  const chatModels = useCopilotStore((state) => state.chatModels)
  const chatModelsError = useCopilotStore((state) => state.chatModelsError)
  const [draft, setDraft] = useToolView(session.id, 'copilot', 'draft', '')
  // Un report (profilo, traccia…) arriva già pronto da inviare: lo si legge una volta e si lascia modificare.
  const pendingDraft = useCodeStudioAssistantStore((state) => state.draft)
  useEffect(() => {
    if (pendingDraft === null) return
    const next = useCodeStudioAssistantStore.getState().takeDraft()
    if (next !== null) setDraft(next)
  }, [pendingDraft, setDraft])
  const [modelMenuOpen, setModelMenuOpen] = useState(false)
  const modelButton = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (!modelMenuOpen) return
    const close = (event: PointerEvent) => { if (!(event.target as HTMLElement).closest('[data-copilot-model-menu]')) setModelMenuOpen(false) }
    const escape = (event: globalThis.KeyboardEvent) => { if (event.key === 'Escape') { setModelMenuOpen(false); modelButton.current?.focus() } }
    window.document.addEventListener('pointerdown', close); window.document.addEventListener('keydown', escape)
    return () => { window.document.removeEventListener('pointerdown', close); window.document.removeEventListener('keydown', escape) }
  }, [modelMenuOpen])
  const [includeFile, setIncludeFile] = useToolView(session.id, 'copilot', 'includeFile', true)
  const [includeSelection, setIncludeSelection] = useToolView(session.id, 'copilot', 'includeSelection', true)
  const [includeWorkspace, setIncludeWorkspace] = useToolView(session.id, 'copilot', 'includeWorkspace', true)
  const [includeRules, setIncludeRules] = useToolView(session.id, 'copilot', 'includeRules', true)
  const scrollRef = useRef<HTMLDivElement>(null)
  const draftRef = useRef<HTMLTextAreaElement>(null)
  const busy = !!thread?.busyToken
  const ready = status?.state === 'ready'
  const selectedModel = thread?.model || chatModels.find((model) => model.isChatDefault)?.id || chatModels[0]?.id || ''

  useEffect(() => {
    if (ready) void useCopilotStore.getState().loadChatModels()
  }, [ready])

  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: 'smooth' })
  // oxlint-disable-next-line react/exhaustive-effect-dependencies -- the message list is the trigger: follow the stream to the bottom whenever it changes
  }, [thread?.messages])

  const send = () => {
    if (!ready || busy || !draft.trim()) return
    const selection = includeSelection ? selectedRange(document) : null
    const labels = [
      ...(includeFile && document ? [document.document.relativePath] : []),
      ...(selection ? [`selection L${selection.startLine + 1}–${selection.endLine + 1}`] : []),
      ...(includeWorkspace ? [session.project.name] : []),
    ]
    const message = draft
    setDraft('')
    // The Send button is replaced while Copilot answers: keep the focus in the composer.
    requestAnimationFrame(() => draftRef.current?.focus())
    void useCopilotStore.getState().sendChat(root, message, {
      documentId: document?.document.id,
      selection,
      includeDocument: includeFile,
      includeWorkspace,
      includeRules,
      labels,
    })
  }

  return (
    <section aria-label="GitHub Copilot Chat" className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <div className="studio-chat-header relative flex h-10 shrink-0 items-center gap-2 border-b border-border-1 px-3">
        {chrome ?? <><GitHubMark size={14} /><div className="min-w-0 flex-1 truncate text-[13px] font-semibold text-text-1">{thread?.title || 'Copilot Chat'}</div></>}
        <button ref={modelButton} data-copilot-model-menu type="button" aria-label="Choose model" disabled={!ready || busy} onClick={() => setModelMenuOpen((open) => !open)} aria-expanded={modelMenuOpen} title="Change model (starts a new chat)" className="flex max-w-28 items-center gap-1 rounded bg-surface-2 px-1.5 py-0.5 font-mono text-[11px] text-text-3 hover:text-text-1 disabled:opacity-45">
          <span className="truncate">{selectedModel || 'Model'}</span><ChevronDown size={9} />
        </button>
        {modelMenuOpen && (
          <div data-copilot-model-menu role="menu" className="absolute right-9 top-8 z-20 w-60 overflow-hidden rounded-lg border border-border-2 bg-surface-1 p-1.5 shadow-xl">
            <p className="px-1.5 pb-1 text-[11px] font-semibold uppercase tracking-wide text-text-4">Copilot model · new chat</p>
            {chatModels.map((model) => <button key={model.id} type="button" role="menuitemradio" aria-checked={selectedModel === model.id} onClick={() => { setModelMenuOpen(false); void useCopilotStore.getState().selectChatModel(root, model.id) }} className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left ${selectedModel === model.id ? 'bg-accent/12 text-accent' : 'text-text-2 hover:bg-surface-2'}`}><Check size={10} className={selectedModel === model.id ? 'opacity-100' : 'opacity-0'} /><span className="min-w-0 flex-1"><span className="block truncate text-[13px] font-medium">{model.name || model.id}</span>{model.name && model.name !== model.id && <span className="block truncate font-mono text-[11px] text-text-4">{model.id}</span>}</span>{model.isChatDefault && <span className="text-[11px] text-text-4">default</span>}</button>)}
            {!chatModels.length && <p className="px-2 py-2 text-[12px] leading-4 text-text-4">{chatModelsError || 'Loading models…'}</p>}
          </div>
        )}
        <ChatIdentityBar root={root} model={thread?.model} />
        <button type="button" aria-label="Copilot settings" title="Copilot settings" className="code-studio-icon-button h-7 w-7" onClick={() => useCopilotStore.getState().setDialogOpen(true)}><Settings2 size={14} /></button>
        <button type="button" onClick={() => void useCopilotStore.getState().newChat(root)} className="code-studio-icon-button h-6 w-6" title="New chat" aria-label="New chat"><Plus size={13} /></button>
      </div>

      <div ref={scrollRef} className="studio-chat-transcript min-h-0 flex-1 overflow-y-auto p-4">
        {!ready ? (
          <div className="studio-chat-welcome"><GitHubMark size={26} /><h2>Start a conversation.</h2><p>Connect your Copilot account to explore code, ask questions and work with your project.</p><button type="button" onClick={() => useCopilotStore.getState().setDialogOpen(true)}><Settings2 size={14} />Connect Copilot</button></div>
        ) : !thread?.messages.length ? (
          <div className="studio-chat-welcome">
            <GitHubMark size={26} />
            <h2>Ask about your project.</h2>
            <p className="mt-1 text-[12px] leading-4 text-text-4">Only context enabled below is attached. Secrets and <code className="font-mono">.adomnia/aiignore</code> paths stay local.</p>
            <div className="mt-3 space-y-1">
              {['Explain the selected code', 'Find likely bugs in this file', 'How does this project fit together?'].map((prompt) => <button key={prompt} type="button" onClick={() => setDraft(prompt)} className="block w-full rounded-lg border border-border-1 bg-surface-0 px-2 py-1.5 text-left text-[13px] text-text-3 hover:border-accent/30 hover:text-text-1">{prompt}</button>)}
            </div>
          </div>
        ) : (
          <div className="space-y-3">
            {thread.messages.map((message) => <MessageView key={message.id} message={message} />)}
            {thread.error && <div role="alert" className="rounded-lg border border-danger/25 bg-danger/10 p-2 text-[12px] leading-4 text-danger">{thread.error}</div>}
          </div>
        )}
      </div>

      <div className="studio-chat-composer">
        <ChatContext summary={includeFile && document ? document.document.relativePath : includeWorkspace ? session.project.name : undefined}>
          <ContextToggle icon={FileCode2} label={document?.document.relativePath || 'No file'} active={includeFile && !!document} disabled={!document} onClick={() => setIncludeFile(!includeFile)} />
          <ContextToggle icon={TextSelect} label="Selection" active={includeSelection} disabled={!document} onClick={() => setIncludeSelection(!includeSelection)} />
          <ProjectRulesToggle included={includeRules} onChange={setIncludeRules} />
          <ContextToggle icon={FolderTree} label="Workspace" active={includeWorkspace} onClick={() => setIncludeWorkspace(!includeWorkspace)} />
          <p>Only enabled context is attached. Project exclusions and secret filtering apply.</p>
        </ChatContext>
        <div className="studio-chat-input">
          {/* Enabled while busy on purpose: the browser takes the focus away from a disabled field. */}
          <textarea ref={draftRef} value={draft} onChange={(event) => setDraft(event.target.value)} onKeyDown={(event) => { if (event.key === 'Enter' && !event.shiftKey) { event.preventDefault(); send() } }} disabled={!ready} aria-label="Message Copilot" rows={3} placeholder={ready ? (busy ? 'Copilot is answering…' : 'Ask Copilot…') : 'Set up Copilot to chat'} className="block w-full resize-none bg-transparent px-2.5 pt-2 text-[13px] leading-4 text-text-1 outline-none placeholder:text-text-4 disabled:opacity-50" />
          <div className="flex h-8 items-center px-2 text-[11px] text-text-4"><span>Enter send · Shift+Enter newline</span><span className="flex-1" />{busy ? <button type="button" onClick={() => void useCopilotStore.getState().stopChat(root)} className="flex h-6 items-center gap-1 rounded-md bg-danger/10 px-2 text-danger hover:bg-danger/20"><Square size={9} fill="currentColor" />Stop</button> : <button type="button" onClick={send} disabled={!ready || !draft.trim()} className="code-studio-icon-button h-6 w-6 disabled:opacity-35" title="Send" aria-label="Send"><Send size={12} /></button>}</div>
        </div>
      </div>
    </section>
  )
}
