import type { AcpAgentId } from '@/lib/acpAgentCatalog'
import { ChatConnectionDetails, ChatContext, ChatHistory, ChatSessionOptions, useCodeStudioChatHeader } from './CodeStudioChatChrome'
import { MODEL_COMMAND, isModelCommand, localModelControl, modelChoices, modelFilter, type ModelChoice } from './chatModelCommand'
import { ProjectRulesToggle } from './ProjectRulesToggle'
import { CodeStudioAgentReviewBar } from './CodeStudioAgentReviewBar'
import { memo, useEffect, useMemo, useRef, useState, type ComponentType, type KeyboardEvent, type MouseEvent } from 'react'
import { ChevronRight, Plus, Send, Settings2, Square, Paperclip, X, RefreshCw } from 'lucide-react'
import DOMPurify from 'dompurify'
import { Browser } from '@wailsio/runtime'
import '@fontsource/geist/400.css'
import '@fontsource/geist/500.css'
import '@fontsource/geist/600.css'
import './codeStudioMilkChat.css'
import type { GoIDESession } from '@/lib/code-studio-api'
import { renderMarkdown } from '@/lib/markdownDoc'
import { useCodeStudioAssistantStore } from '@/stores/codeStudioAssistant'
import type { AgentChatMessage, AgentChatStore, AgentToolActivity } from '@/stores/agentChat'
import type { AgentSessionControls, MilkCommand, MilkRouteInfo, MilkSessionSummary, MilkStatus } from '@/lib/milk-api'
import { permissionChoices } from '@/lib/permissionChoices'
import { readAgentAttachments, type AgentAttachment } from '@/lib/code-studio/agentAttachments'
import { CodeStudioAgentQuestion } from './CodeStudioAgentQuestion'
import { useToolView } from './studioToolState'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'
import { selectedRange } from './CodeStudioCopilotChat'
import { CodeStudioAgentSessionOptions } from './CodeStudioAgentSessionOptions'
import { listGoIDEDirectory } from '@/lib/code-studio-api'
import { permissionCategoryLabel } from './AgentPermissionRules'

/** One ACP agent as the chat shows it: milk and Claude Code share everything else. */
export interface ChatAgent {
  sessionControls?: (root: string) => Promise<AgentSessionControls>
  setSessionControl?: (root: string, id: string, value: unknown) => Promise<AgentSessionControls>
  tool: 'milk' | 'claude' | 'pi' | AcpAgentId
  name: string
  store: AgentChatStore
  Logo: ComponentType<{ size?: number }>
  suggestions: string[]
  /** Under "Ask <name> about <project>". */
  intro: string
  /** Shown when the agent is not running and no status message explains why. */
  setupHint: string
  setupTitle: (status: MilkStatus | null) => string
  setupAction: (status: MilkStatus | null) => string
}

interface CodeStudioAgentChatProps {
  agent: ChatAgent
  session: GoIDESession
  document?: GoIDEEditorDocument | null
}

/**
 * Model output is untrusted: renderMarkdown escapes it, DOMPurify is the second
 * fence, and images are dropped so a reply can never fetch a remote URL.
 */
function toSafeHtml(markdown: string): string {
  return DOMPurify.sanitize(renderMarkdown(markdown), { FORBID_TAGS: ['img', 'style'], FORBID_ATTR: ['style'] })
}

/** Links in a reply open in the system browser instead of navigating the app. */
function openLinksOutside(event: MouseEvent<HTMLDivElement>) {
  const link = (event.target as HTMLElement).closest('a')
  if (!link) return
  event.preventDefault()
  const href = link.getAttribute('href') ?? ''
  if (/^https?:\/\//i.test(href)) void Browser.OpenURL(href)
}

function Prose({ markdown }: { markdown: string }) {
  const html = useMemo(() => toSafeHtml(markdown), [markdown])
  return <div className="milk-prose" data-a11y-click-exempt role="presentation" onClick={openLinksOutside} dangerouslySetInnerHTML={{ __html: html }} />
}

/** milk's core idea, made visible: which agent answered — the cheap primary or the deep escalation. */
function RouteChip({ route }: { route: MilkRouteInfo }) {
  const escalated = route.target === 'escalation'
  return (
    <span className={`milk-route ${escalated ? 'milk-route-deep' : 'milk-route-primary'}`} title={route.reason || undefined}>
      {escalated && <span aria-hidden="true">✦</span>}
      {route.agent || (escalated ? 'escalation' : 'primary')}
    </span>
  )
}

function ToolList({ tools }: { tools: AgentToolActivity[] }) {
  return (
    <ul className="milk-tools" aria-label="Tool calls">
      {tools.map((tool) => (
        <li key={tool.toolCallId}>
          <details>
            <summary>
              <span className={`milk-tool-dot milk-tool-${tool.status}`} aria-hidden="true" />
              <span className="milk-tool-name">{tool.name || 'tool'}</span>
              <span className="milk-tool-status">{tool.status.replace('_', ' ')}</span>
            </summary>
            {tool.rawOutput && <pre className="milk-output">{tool.rawOutput}</pre>}
          </details>
        </li>
      ))}
    </ul>
  )
}

/** Slash commands come from the agent itself (ACP available_commands_update). */
function SlashPalette({ commands, active, onPick, prefix = '/', label = 'Agent commands' }: { commands: MilkCommand[]; active: number; onPick: (command: MilkCommand) => void; prefix?: string; label?: string }) {
  return (
    <div className="milk-commands" role="listbox" aria-label={label}>
      {commands.map((command, index) => (
        <button
          key={`${command.name}:${command.description}`}
          type="button"
          role="option"
          aria-selected={index === active}
          className={`milk-command ${index === active ? 'milk-command-active' : ''}`}
          // mousedown would blur the textarea before click; keep the draft focused.
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => onPick(command)}
        >
          <span className="milk-command-name">{prefix}{command.name}</span>
          {command.hint && <span className="milk-command-hint">{command.hint}</span>}
          <span className="milk-command-desc">{command.description}</span>
        </button>
      ))}
    </div>
  )
}

// Memoizzata: durante lo streaming cambia solo l'ultimo messaggio, i precedenti non rifanno il parsing markdown.
const Reply = memo(function Reply({ agent, message, command, pending }: { agent: ChatAgent; message: AgentChatMessage; command: boolean; pending: boolean }) {
  // Only the turn still running is thinking: a failed turn has no text either, and its error is shown below.
  const waiting = pending && !message.content && !message.stopped
  const { Logo } = agent
  return (
    <article className="milk-reply" aria-label={agent.name}>
      <header className="milk-reply-head">
        <Logo size={14} />
        <span className="milk-reply-name">{agent.name}</span>
        {message.route && <RouteChip route={message.route} />}
        {message.ambient && <span className="milk-route milk-route-primary" title="milk started this turn itself when a background agent finished">background</span>}
      </header>
      {message.thought && (
        <details className="milk-thought">
          <summary><ChevronRight size={12} className="milk-thought-chevron" />Reasoning</summary>
          <p>{message.thought}</p>
        </details>
      )}
      {message.tools && message.tools.length > 0 && <ToolList tools={message.tools} />}
      {!!message.plan?.length && <details className="milk-thought"><summary>Task plan · {message.plan.filter(item => item.status === 'completed').length}/{message.plan.length}</summary><ol className="space-y-1 py-2">{message.plan.map((item, index) => <li key={index} className="flex gap-2 text-[11px]"><span>{item.status === 'completed' ? '✓' : item.status === 'in_progress' ? '→' : '·'}</span><span>{item.content}</span></li>)}</ol></details>}
      {message.content && (command
        // Slash commands are executed by the agent itself: their output is terminal text with aligned columns.
        ? <pre className="milk-output milk-command-output">{message.content}</pre>
        : <Prose markdown={message.content} />)}
      {waiting && <p className="milk-waiting"><span className="milk-waiting-dot" aria-hidden="true" />Thinking…</p>}
      {message.stopped && <p className="milk-stopped">Stopped before finishing.</p>}
    </article>
  )
})

export function CodeStudioAgentChat({ agent, session, document }: CodeStudioAgentChatProps) {
  const chrome = useCodeStudioChatHeader()
  const { store, Logo, name, tool } = agent
  const root = session.project.realPath
  const activeRoot = useRef(root)
  activeRoot.current = root
  const status = store((state) => state.status)
  const thread = store((state) => state.chatThreads[root])
  const permissions = store((state) => state.permissions).filter((permission) => !permission.sessionKey)
  const questions = store((state) => state.questions).filter((question) => question.root === root)
  const advertisedCommands = store((state) => state.commandsByRoot[root])
  const historyEnabled = store((state) => state.historyEnabled)
  const [historySessions, setHistorySessions] = useState<MilkSessionSummary[] | null>(null)
  const [draft, setDraft] = useToolView(session.id, tool, 'draft', '')
  const [includeFile, setIncludeFile] = useToolView(session.id, tool, 'includeFile', true)
  const [includeWorkspace, setIncludeWorkspace] = useToolView(session.id, tool, 'includeWorkspace', true)
  const [includeRules, setIncludeRules] = useToolView(session.id, tool, 'includeRules', true)
  const [includeSelection, setIncludeSelection] = useToolView(session.id, tool, 'includeSelection', true)
  const [controls, setControls] = useState<AgentSessionControls | null>(null)
  const [controlsError, setControlsError] = useState('')
  const [controlsBusy, setControlsBusy] = useState(false)
  const [controlsRetry, setControlsRetry] = useState(0)
  const [attachmentsByRoot, setAttachmentsByRoot] = useState<Record<string, AgentAttachment[]>>({})
  const [attachmentError, setAttachmentError] = useState('')
  const [readingFiles, setReadingFiles] = useState(false)
  const [commandIndex, setCommandIndex] = useState(0)
  const [commandsDismissed, setCommandsDismissed] = useState(false)
  const [hasAIIgnore, setHasAIIgnore] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)
  const draftRef = useRef<HTMLTextAreaElement>(null)
  const pendingDraft = useCodeStudioAssistantStore((state) => state.draft)
  const scrollRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (pendingDraft === null) return
    const next = useCodeStudioAssistantStore.getState().takeDraft()
    if (next !== null) setDraft(next)
  }, [pendingDraft])

  useEffect(() => {
    void store.getState().ensure()
    void store.getState().setWorkspace(root)
  }, [store, root])

  // .adomnia/aiignore binds only the context adOmnia prepares. An external agent
  // reads files with its own tools, so the user must know it is still in force.
  useEffect(() => {
    let live = true
    setHasAIIgnore(false)
    listGoIDEDirectory(session.id, '.adomnia', true)
      .then(entries => { if (live) setHasAIIgnore(entries.some(entry => !entry.directory && entry.name === 'aiignore')) })
      .catch(() => { if (live) setHasAIIgnore(false) })
    return () => { live = false }
  }, [session.id, root])

  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: 'smooth' })
  }, [thread?.messages, permissions, questions.length])

  const busy = !!thread?.busyToken
  const ready = status?.state === 'ready'
  // A message typed while the agent answers joins that turn, when the agent allows it. Commands and attachments wait.
  const canSteer = ready && busy && !!status?.capabilities?.steering
  const messages = thread?.messages ?? []
  const attachments = attachmentsByRoot[root] ?? []
  const currentControls = controls?.root === root ? controls : null
  // The live event wins; the value embedded in session controls covers the first mount.
  const agentCommands = advertisedCommands?.length ? advertisedCommands : currentControls?.commands ?? []
  // Without a /model of the agent, the chat switches the model itself instead of sending "/model" to it.
  const modelControl = localModelControl(currentControls, agentCommands)
  const commands = modelControl ? [...agentCommands, MODEL_COMMAND] : agentCommands
  const commandPrefix = /^\/([a-z0-9-]*)$/i.exec(draft)
  const typedModelFilter = modelControl ? modelFilter(draft) : null
  const modelRows: ModelChoice[] = modelControl && typedModelFilter !== null && !commandsDismissed ? modelChoices(modelControl, typedModelFilter) : []
  const commandSuggestions = modelRows.length
    ? modelRows.map((choice): MilkCommand => ({ name: choice.name, description: choice.value, hint: choice.current ? 'current' : undefined }))
    : commandPrefix && !commandsDismissed
      ? commands.filter((command) => command.name.toLowerCase().startsWith(commandPrefix[1].toLowerCase()))
      : []
  const activeCommand = commandSuggestions.length ? Math.min(commandIndex, commandSuggestions.length - 1) : 0
  const imageMode = currentControls?.imageMode
  useEffect(() => { setControls(null); setControlsError(''); setAttachmentError('') }, [root, tool])
  useEffect(() => {
    if (!ready || busy || !agent.sessionControls) return
    let live = true
    setControlsBusy(true)
    agent.sessionControls(root).then(result => { if (live) { setControls(result); setControlsError('') } }, error => { if (live) setControlsError(error instanceof Error ? error.message : String(error)) }).finally(() => { if (live) setControlsBusy(false) })
    return () => { live = false }
  }, [agent, root, ready, busy, controlsRetry])

  // The history picker lists the agent's saved conversations of this project:
  // picking one replaces the thread, deleting one forgets it for good.
  const loadHistory = () => { void store.getState().listHistory(root).then(setHistorySessions) }
  useEffect(() => {
    if (historyEnabled) loadHistory()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [historyEnabled, root])
  const resumeFromHistory = (event: MouseEvent<HTMLButtonElement>, sessionId: string) => {
    ;(event.currentTarget.closest('details') as HTMLDetailsElement | null)?.removeAttribute('open')
    void store.getState().resumeHistory(root, sessionId)
  }
  const deleteFromHistory = (sessionId: string) => {
    void store.getState().deleteHistory(sessionId).then(loadHistory)
  }

  const changeControl = async (id: string, value: unknown) => {
    if (!agent.setSessionControl || busy || controlsBusy) return
    setControlsBusy(true); setControlsError('')
    try {
      const result = await agent.setSessionControl(root, id, value)
      if (id === '_milk_agent') await store.getState().newChat(root, false)
      if (activeRoot.current === root) setControls(result)
    } catch (error) { if (activeRoot.current === root) setControlsError(error instanceof Error ? error.message : String(error)) }
    finally { if (activeRoot.current === root) setControlsBusy(false) }
  }

  const pickModel = (value: string) => {
    if (!modelControl) return
    setDraft('')
    setCommandIndex(0)
    void changeControl(modelControl.id, value)
    requestAnimationFrame(() => draftRef.current?.focus())
  }

  const pickCommand = (command: MilkCommand) => {
    if (modelRows.length) return pickModel(command.description)
    setDraft(`/${command.name} `)
    setCommandIndex(0)
    setCommandsDismissed(false)
    requestAnimationFrame(() => draftRef.current?.focus())
  }

  const onComposerKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (commandSuggestions.length) {
      if (event.key === 'ArrowDown') { event.preventDefault(); setCommandIndex((activeCommand + 1) % commandSuggestions.length); return }
      if (event.key === 'ArrowUp') { event.preventDefault(); setCommandIndex((activeCommand - 1 + commandSuggestions.length) % commandSuggestions.length); return }
      if (event.key === 'Tab' || (event.key === 'Enter' && !event.shiftKey)) { event.preventDefault(); pickCommand(commandSuggestions[activeCommand]); return }
      if (event.key === 'Escape') { event.preventDefault(); setCommandsDismissed(true); return }
    }
    if (event.key === 'Enter' && !event.shiftKey && !event.nativeEvent.isComposing) { event.preventDefault(); void send() }
  }

  const steer = async () => {
    const message = draft.trim()
    if (!message || message.startsWith('/')) return
    setDraft('')
    requestAnimationFrame(() => draftRef.current?.focus())
    const joined = await store.getState().steerChat(root, message)
    if (!joined && activeRoot.current === root && !draftRef.current?.value) setDraft(message)
  }

  const send = async () => {
    if (canSteer) return steer()
    if (!ready || busy || controlsBusy || readingFiles || (!draft.trim() && !attachments.length)) return
    if (modelControl && isModelCommand(draft)) {
      // Never a prompt: one match switches, otherwise the model list stays open to choose from.
      const matches = modelChoices(modelControl, modelFilter(`${draft.trim()} `) ?? '')
      if (matches.length === 1) pickModel(matches[0].value)
      else { setDraft(`${draft.trim()} `); setCommandsDismissed(false) }
      return
    }
    const message = draft.trim() || 'Review the attached files.'
    // Clear the draft before the turn starts: the composer stays usable while the agent
    // answers, and clearing only at the end would wipe whatever was typed in between.
    setDraft('')
    // Sending with the mouse leaves focus on the button (which busy then replaces): keep it in the composer.
    requestAnimationFrame(() => draftRef.current?.focus())
    const sent = await store.getState().sendChat(root, message, {
      documentId: document?.document.id,
      selection: includeSelection ? selectedRange(document ?? null) : null,
      includeDocument: includeFile,
      includeWorkspace,
      includeRules,
      attachments,
    })
    if (sent) {
      setAttachmentsByRoot(current => ({ ...current, [root]: [] }))
    } else if (activeRoot.current === root && !draftRef.current?.value) {
      // The turn never started or failed: give the message back, unless the user is already typing the next one.
      setDraft(message)
    }
  }

  const openSettings = () => store.getState().setDialogOpen(true)

  return (
    <section aria-label={`${name} chat`} className="milk-chat">
      <header className="milk-bar studio-chat-header">
        {chrome ?? <><Logo size={16} /><span className="milk-bar-title">{name}</span><span className="flex-1" /></>}
        {!!currentControls?.controls.length && <ChatSessionOptions label={String(currentControls.controls.find(control => control.category === 'model')?.currentValue ?? status?.model ?? 'Model')}><CodeStudioAgentSessionOptions controls={currentControls} disabled={busy || controlsBusy} onChange={changeControl} /></ChatSessionOptions>}
        <ChatConnectionDetails><strong>{name}</strong>{status?.version && <span>Version {status.version}</span>}{status?.backend && <span>{status.backend}</span>}{status?.model && <span>{status.model}</span>}<span>{status?.message || 'Provider configuration and model controls are managed in settings.'}</span></ChatConnectionDetails>
        {historyEnabled && <ChatHistory onToggle={loadHistory}>
          <div className="gs-list" role="listbox" aria-label="Chat history">
            {historySessions === null && <p className="gs-list-empty">Loading…</p>}
            {historySessions?.length === 0 && <p className="gs-list-empty">No saved conversations yet.</p>}
            {historySessions?.map((entry) => {
              const title = entry.title?.trim() || entry.sessionId.slice(0, 8)
              return (
                <div key={entry.sessionId} className="gs-list-row">
                  <button type="button" disabled={busy} title={entry.title?.trim() || entry.sessionId} onClick={(event) => resumeFromHistory(event, entry.sessionId)}>{title}</button>
                  {entry.updatedAt && <span className="gs-badge">{new Date(entry.updatedAt).toLocaleDateString()}</span>}
                  <div className="gs-row-actions">
                    <button type="button" disabled={busy} aria-label={`Delete ${title}`} onClick={() => deleteFromHistory(entry.sessionId)} className="gs-btn gs-btn-ghost gs-btn-sm"><X size={12} /></button>
                  </div>
                </div>
              )
            })}
          </div>
        </ChatHistory>}
        <button type="button" onClick={openSettings} className="code-studio-icon-button h-7 w-7" title={`${name} settings`} aria-label={`${name} settings`}><Settings2 size={14} /></button>
        <button type="button" disabled={busy || controlsBusy} onClick={() => { void store.getState().newChat(root).then(() => { setControls(null); setControlsRetry(value => value + 1) }) }} className="code-studio-icon-button h-7 w-7" title="New chat" aria-label="New chat"><Plus size={15} /></button>
      </header>
      {controlsError && <div role="alert" className="milk-error">{controlsError}<button type="button" className="gs-btn gs-btn-ghost gs-btn-sm" disabled={controlsBusy} onClick={() => setControlsRetry(value => value + 1)}><RefreshCw size={12} />Retry</button></div>}
      {tool === 'milk' && (currentControls?.controls ?? []).some(item => item.id === '_milk_agent') && <p className="px-2 py-1 text-[10px] text-text-4">Changing the primary agent updates milk’s global config, restarts milk and opens a new chat for this project.</p>}
      {tool === 'milk' && ready && !(currentControls?.controls ?? []).some(item => item.id === '_milk_agent') && <p className="px-2 py-1 text-[10px] text-text-4">Primary-agent selection requires milk 0.7+ and configured agents. <button type="button" className="underline" onClick={openSettings}>Configure / update milk</button></p>}

      <div ref={scrollRef} className="milk-scroll">
        {!ready ? (
          <div className="milk-empty">
            <Logo size={44} />
            <h2>{agent.setupTitle(status)}</h2>
            <p>{status?.message || agent.setupHint}</p>
            <button type="button" onClick={openSettings} className="gs-btn gs-btn-primary gs-btn-sm"><Settings2 size={13} />{agent.setupAction(status)}</button>
          </div>
        ) : messages.length === 0 ? (
          <div className="milk-empty">
            <Logo size={44} />
            <h2>Ask {name} about {session.project.name}</h2>
            <p>{agent.intro}</p>
            <div className="milk-suggestions">
              {agent.suggestions.map((prompt) => <button key={prompt} type="button" onClick={() => setDraft(prompt)}>{prompt}</button>)}
            </div>
          </div>
        ) : (
          <div className="milk-thread">
            {messages.map((message, index) => message.role === 'user'
              ? <div key={message.id}><p className="milk-ask">{message.content}</p>{!!message.context?.length && <p className="break-words px-2 text-[10px] text-text-4">Attached: {message.context.join(' · ')}</p>}</div>
              : <Reply key={message.id} agent={agent} message={message} command={messages[index - 1]?.content.trimStart().startsWith('/') ?? false} pending={busy && index === messages.length - 1} />)}
            {thread?.error && <div role="alert" className="milk-error">{thread.error}</div>}
          </div>
        )}
        {permissions.map((permission) => (
          <div key={permission.requestId} className="milk-permission" role="alertdialog" aria-label="Tool permission">
            <p className="milk-permission-title">{permissionCategoryLabel(permission.category) && <span className="mr-1.5 text-[10px] uppercase tracking-wide text-text-3">{permissionCategoryLabel(permission.category)}</span>}{permission.title || `${name} wants to run a tool`}</p>
            {permission.description && <p className="milk-permission-detail">{permission.description}</p>}
            <div className="milk-permission-actions">
              {permissionChoices(permission.options).map((choice) => (choice.optionId
                ? <button key={choice.optionId} type="button" onClick={() => void store.getState().respondPermissionChoice(permission.requestId, choice.optionId!)} className={`gs-btn gs-btn-sm ${choice.always ? 'gs-btn-secondary' : choice.allow ? 'gs-btn-primary' : 'gs-btn-secondary'}`}>{choice.label}</button>
                : <button key={choice.label} type="button" onClick={() => void store.getState().respondPermission(permission.requestId, choice.allow)} className={`gs-btn gs-btn-sm ${choice.allow ? 'gs-btn-primary' : 'gs-btn-secondary'}`}>{choice.label}</button>))}
            </div>
          </div>
        ))}
        {questions.map((question) => <CodeStudioAgentQuestion key={question.requestId} question={question} onAnswer={(action, content) => void store.getState().respondQuestion(question.requestId, action, content)} />)}
      </div>

      <div className="milk-composer">
        {hasAIIgnore && (
          <p className="milk-agent-scope" role="note">
            <strong>.adomnia/aiignore is active.</strong> {name} runs its own tools and can still read files it is allowed to open. The project AI policy blocks the agent entirely (off, or local-only for a local model); aiignore filters only the context adOmnia prepares.
          </p>
        )}
        <CodeStudioAgentReviewBar root={root} busy={busy} />
        <ChatContext summary={includeFile && document ? document.document.relativePath : includeWorkspace ? session.project.name : undefined}>
        <div className="flex flex-wrap gap-2 text-xs text-text-2" aria-label={`${name} context`}>
          <ProjectRulesToggle included={includeRules} onChange={setIncludeRules} />
          <button type="button" disabled={!document} aria-pressed={includeFile && !!document} onClick={() => setIncludeFile(!includeFile)} title={document?.document.relativePath || 'No active file'} className="max-w-full truncate rounded border border-border-1 px-2 py-1">{includeFile ? '✓ ' : ''}{document?.document.relativePath || 'No active file'}</button>
          <button type="button" disabled={!document} aria-pressed={includeSelection} onClick={() => setIncludeSelection(!includeSelection)} className="rounded border border-border-1 px-2 py-1">{includeSelection ? '✓ ' : ''}Selection</button>
          <button type="button" aria-pressed={includeWorkspace} onClick={() => setIncludeWorkspace(!includeWorkspace)} title={session.project.name} className="max-w-full truncate rounded border border-border-1 px-2 py-1">{includeWorkspace ? '✓ ' : ''}{session.project.name}</button>
        </div>
        <p className="mb-2 text-[10px] text-text-4">Enabled context and selected attachments are sent to {name}. Unsaved editor changes are included; excluded paths and text secrets are filtered.</p>
        </ChatContext>
        {!!attachments.length && <div className="mb-2 flex flex-wrap gap-1">{attachments.map((item, index) => <span key={`${item.name}-${index}`} className="flex items-center gap-1 rounded border border-border-1 px-2 py-1 text-[11px] text-text-2"><Paperclip size={11} />{item.name}<button type="button" disabled={busy} aria-label={`Remove ${item.name}`} onClick={() => setAttachmentsByRoot(current => ({ ...current, [root]: attachments.filter((_, position) => position !== index) }))}><X size={11} /></button></span>)}</div>}
        {attachmentError && <p role="alert" className="milk-error">{attachmentError}</p>}
        {!!attachments.length && imageMode === 'file' && attachments.some(item => item.kind === 'image') && <p className="mb-2 text-[10px] text-text-4">Images travel as <span className="font-mono">@file</span> references: milk’s ACP has no vision block yet, so an agent that reads images (Claude Code) can see them; a text-only local model cannot.</p>}
        <input ref={fileInput} type="file" multiple className="hidden" aria-label="Attach external files" onChange={async event => {
          const files = Array.from(event.target.files ?? []); event.target.value = ''
          setReadingFiles(true); setAttachmentError('')
          try {
            const found = await readAgentAttachments(files, true)
            if (attachments.length + found.length > 6) throw new Error('Attach at most six files.')
            if ([...attachments, ...found].filter(item => item.kind === 'image').length > 4) throw new Error('Attach at most four images.')
            setAttachmentsByRoot(current => ({ ...current, [root]: [...(current[root] ?? []), ...found] }))
          } catch (error) { setAttachmentError(error instanceof Error ? error.message : String(error)) }
          finally { setReadingFiles(false) }
        }} />
        {commandSuggestions.length > 0 && <SlashPalette commands={commandSuggestions} active={activeCommand} onPick={pickCommand} prefix={modelRows.length ? '' : '/'} label={modelRows.length ? 'Models' : 'Agent commands'} />}
        {/* Enabled while busy on purpose: a disabled textarea is blurred by the browser, so
            disabling it on send would drop the composer focus the moment the turn starts. */}
        <textarea
          ref={draftRef}
          value={draft}
          onChange={(event) => { setDraft(event.target.value); setCommandsDismissed(false); setCommandIndex(0) }}
          onKeyDown={onComposerKeyDown}
          disabled={!ready}
          rows={3}
          placeholder={ready ? (canSteer ? `Add something while ${name} is answering` : busy ? `${name} is answering…` : `Ask ${name}, or type / for a command`) : `Enable ${name} to chat`}
          aria-label={`Message ${name}`}
        />
        <div className="milk-composer-bar">
          <button type="button" disabled={!ready || busy || controlsBusy || readingFiles} onClick={() => fileInput.current?.click()} title={imageMode === 'file' ? 'Attach text files or images (images are sent as @file references)' : 'Attach text files or PNG/JPEG/GIF/WebP images'} aria-label="Add attachments" className="code-studio-icon-button h-7 w-7"><Paperclip size={14} /></button>
          <span>Enter to send, Shift+Enter for a new line</span>
          {canSteer && <button type="button" onClick={() => void steer()} disabled={!draft.trim() || draft.trimStart().startsWith('/')} className="milk-send" title="Add to the running answer" aria-label="Add to the running answer"><Send size={14} /></button>}
          {busy
            ? <button type="button" onClick={() => void store.getState().stopChat(root)} className="milk-stop"><Square size={10} fill="currentColor" />Stop</button>
            : <button type="button" onClick={() => void send()} disabled={!ready || controlsBusy || readingFiles || (!draft.trim() && !attachments.length)} className="milk-send" title="Send" aria-label="Send"><Send size={14} /></button>}
        </div>
      </div>
    </section>
  )
}
