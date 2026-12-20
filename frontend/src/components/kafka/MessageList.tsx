import { Clipboard } from '@wailsio/runtime'
import { useEffect, useMemo, useState } from 'react'
import { withContentKeys } from '@/lib/contentKeys'
import { formatBytes } from '@/components/database/mongo/ui'
import { Bug, Copy, Layers, RotateCcw } from 'lucide-react'
import { cn } from '@/lib/utils'
import { downloadText } from '@/lib/fileUtils'
import { formatJsonViewerContent } from '@/lib/jsonViewer'
import { goName, jsonToGo } from '@/lib/jsonToGo'
import { showModule } from '@/lib/moduleRouting'
import { fixtureFileName, toFixture } from '@/lib/kafkaFixture'

import { type KafkaMessage } from './kafkaPanelTypes'
export interface MessageListProps {
  messages: KafkaMessage[]
  empty: string
  topic: string
  onRepublish: (message: KafkaMessage) => void
  /** Produces the message again on the current topic; resolves to a status line, or null on failure. */
  onReplay: (message: KafkaMessage) => Promise<string | null>
}

export function MessageList({ messages, empty, topic, onRepublish, onReplay }: MessageListProps) {
  const [replayState, setReplayState] = useState<{ busy: boolean; text: string }>({ busy: false, text: '' })
  const [showGo, setShowGo] = useState(false)
  const [copyStatus, setCopyStatus] = useState('')
  const [detailView, setDetailView] = useState<'Payload' | 'Raw' | 'Metadata'>('Payload')
  const [search, setSearch] = useState('')
  const needle = search.toLowerCase().trim()
  const records = useMemo(() => withContentKeys(messages, message => `${message.partition}-${message.offset}-${message.timestamp}-${message.key}`).map((row, index) => ({ ...row, index })), [messages])
  const matches = needle ? records.filter(({ item }) => [item.value, item.key, String(item.offset)].some(value => value?.toLowerCase().includes(needle))) : records
  const [pickedIndex, setPickedIndex] = useState<number | null>(null)
  useEffect(() => {
    setPickedIndex(null)
    setSearch('')
    setCopyStatus('')
    setShowGo(false)
  }, [messages])
  // A selection past the end of the list (messages cleared or trimmed) means nothing is selected.
  const selectedIndex = pickedIndex !== null && pickedIndex < messages.length ? pickedIndex : null
  const selected = selectedIndex === null ? null : messages[selectedIndex]
  const setSelectedIndex = (index: number | null) => {
    setPickedIndex(index)
    setReplayState({ busy: false, text: '' })
    setShowGo(false)
  }

  const payloadPreview = (value?: string) => (value ?? '').replace(/\s+/g, ' ').slice(0, 110) || '(empty payload)'
  const selectedValue = selected?.value
  const goStruct = useMemo(() => {
    if (!selectedValue || selectedValue.length > 500000) return null
    try { return jsonToGo(selectedValue, goName(topic || 'Message')) } catch { return null }
  }, [selectedValue, topic])
  // Debug consumer: breakpoint where the Go consumer has the message, project under Delve, then replay.
  const debugConsumer = async (message: KafkaMessage) => {
    setReplayState({ busy: true, text: 'Looking for the Go consumer of this topic…' })
    try {
      const { findKafkaFunction, debugGoAt } = await import('@/lib/devsession/debugMessage')
      const target = await findKafkaFunction(topic, 'kafka-consumer')
      if (!target) {
        setReplayState({ busy: false, text: `No trusted project open in Code Studio consumes ${topic}. Open it there (Architecture Explorer finds consumers) and try again.` })
        return
      }
      const where = `${target.entry.name} (${target.relativePath}:${target.line})`
      setReplayState({ busy: true, text: `Breakpoint in ${where} · starting ${target.projectName} under Delve…` })
      await debugGoAt(target)
      const replayed = await onReplay(message)
      if (!replayed) {
        setReplayState({ busy: false, text: 'Replay failed: see the error above.' })
        return
      }
      setReplayState({ busy: false, text: `Replayed under the debugger: Code Studio stops in ${where}.` })
      showModule('codestudio')
    } catch (error) {
      setReplayState({ busy: false, text: `Debug failed: ${error instanceof Error ? error.message : String(error)}` })
    }
  }
  const copyPayload = async (value: string) => {
    try {
      try { await navigator.clipboard.writeText(value) }
      catch { await Clipboard.SetText(value) }
      setCopyStatus('Payload copied')
    } catch { setCopyStatus('Copy failed. Select the payload and press Ctrl+C.') }
  }
  const pretty = useMemo(() => {
    if (!selectedValue) return ''
    if (selectedValue.length > 500000) return selectedValue
    try { return formatJsonViewerContent(selectedValue) }
    catch { return selectedValue }
  }, [selectedValue])

  return (
    <div className="broker-results">
      <div className="flex flex-wrap items-center gap-2 py-2">
        <Layers size={14} className="text-accent" />
        <h3 className="text-xs font-semibold text-text-1">Messages · {needle && `${matches.length} / `}{messages.length}</h3>
        {messages.length > 0 && <input type="search" aria-label="Search loaded messages" placeholder="Search messages" value={search} onChange={event => setSearch(event.target.value)} className="h-7 w-60 rounded border border-border-1 bg-surface-1 px-2 text-xs text-text-1" />}
        <span role="status" className="text-xs text-text-2">{copyStatus}</span>
        {selected && <button onClick={() => setSelectedIndex(null)} className="ml-auto text-xs text-text-2 hover:text-accent">Close detail ×</button>}
      </div>
      <div className={cn('broker-reader', selected && 'has-detail')}>
      <div className="broker-records">
        {messages.length === 0 ? <p className="p-5 text-xs text-text-3">{empty}</p> : <>
          <div className="broker-record broker-columns"><span>Time</span><span>Key</span><span>Payload</span><span>Part.</span><span>Offset</span><span>Size</span></div>
          {!matches.length && <p className="p-4 text-xs text-text-3">No matches in the loaded messages.</p>}
          {matches.map(({ key, item: message, index }) => (
            <div className="broker-record-line" key={key}>
              <button type="button" className="broker-record" aria-pressed={selectedIndex === index}
                aria-label={`Open message at partition ${message.partition ?? 'unknown'}, offset ${message.offset ?? 'unknown'}`}
                onClick={() => { setSelectedIndex(index); setCopyStatus('') }}>
                <span title={message.timestamp}>{message.timestamp?.match(/\d{2}:\d{2}:\d{2}/)?.[0] ?? message.timestamp ?? '—'}</span>
                <span title={message.key}>{message.key || '—'}</span>
                <span>{payloadPreview(message.value)}</span>
                <span>{message.partition ?? '—'}</span><span>{message.offset ?? '—'}</span>
                <span className="tabular-nums" title="Key + value + headers">{message.size != null ? formatBytes(message.size) : '—'}</span>
              </button>
              <button type="button" className="broker-copy" title="Copy full payload" aria-label={`Copy payload at partition ${message.partition}, offset ${message.offset}`} onClick={() => void copyPayload(message.value ?? '')}><Copy size={14} /></button>
            </div>
          ))}
        </>}
      </div>
      {selected && (
        <section className="broker-inspector">
          <div className="flex flex-col gap-2 border-b border-border-1 px-3 py-2">
            <div className="kafka-detail-heading">
              <strong>Offset {selected.offset ?? '—'}</strong>
              <span>Partition {selected.partition ?? '—'}</span>
              <button type="button" onClick={() => void copyPayload(selected.value ?? '')}><Copy size={13} /> Copy payload</button>
            </div>
            <div className="kafka-detail-tabs">
              {(['Payload', 'Raw', 'Metadata'] as const).map(mode => <button key={mode} type="button" aria-pressed={detailView === mode} onClick={() => setDetailView(mode)}>{mode}</button>)}
            </div>
          </div>
          <div className="min-w-0 p-3">
            {detailView === 'Metadata' ? <div className="space-y-3 select-text text-xs text-text-2">
              <p>{selected.timestamp}</p>
              <p className="break-all">Key · {selected.key || '(no key)'}</p>
              <p>Headers</p><pre className="whitespace-pre-wrap break-all">{Object.keys(selected.headers ?? {}).length ? JSON.stringify(selected.headers, null, 2) : '(none)'}</pre>
            </div> : <pre className="kafka-payload">{detailView === 'Raw' ? selected.value || '(empty payload)' : <PayloadCode text={pretty} />}</pre>}
          </div>
          <div className="border-t border-border-1 px-3 py-2">
            <details><summary className="cursor-pointer text-xs text-text-3">More actions</summary><div className="mt-2 flex flex-wrap gap-2"><button onClick={() => setShowGo((v) => !v)} disabled={!goStruct} title={goStruct ? 'Go types for this payload, with json tags' : 'The payload is not a JSON document'} className={cn('rounded border px-2 py-1 text-[11px] disabled:opacity-40', showGo ? 'border-accent text-accent' : 'border-border-2 text-text-2 hover:border-accent hover:text-accent')}>Go struct</button><button onClick={() => downloadText(fixtureFileName(toFixture(topic, selected)), `${JSON.stringify(toFixture(topic, selected), null, 2)}\n`, 'application/json')} title="Save key, headers and payload as a JSON fixture you can commit and load back in the producer" className="rounded border border-border-2 px-2 py-1 text-[11px] text-text-2 hover:border-accent hover:text-accent">Save fixture</button><button onClick={() => onRepublish(selected)} className="rounded border border-border-2 px-2 py-1 text-[11px] text-text-2 hover:border-accent hover:text-accent">Open in composer</button><button
                disabled={replayState.busy || !topic}
                title={`Produce this message again on ${topic || 'the selected topic'} with the same key and headers`}
                onClick={async () => {
                  setReplayState({ busy: true, text: '' })
                  const text = await onReplay(selected)
                  setReplayState({ busy: false, text: text ?? 'Replay failed: see the error above.' })
                }}
                className="inline-flex items-center gap-1 rounded bg-accent px-2 py-1 text-[11px] font-semibold text-white hover:bg-accent/90 disabled:opacity-50"
              ><RotateCcw size={11} /> {replayState.busy ? 'Working…' : 'Replay'}</button><button
                disabled={replayState.busy || !topic}
                title="Put a breakpoint where your Go consumer has read this message, run the project under Delve, and replay the message"
                onClick={() => void debugConsumer(selected)}
                className="inline-flex items-center gap-1 rounded border border-accent/60 px-2 py-1 text-[11px] font-semibold text-accent hover:bg-accent/10 disabled:opacity-50"
              ><Bug size={11} /> Debug consumer</button></div></details>
          </div>
          {replayState.text && <p className={cn('border-b border-border-1 px-3 py-1.5 text-[11px]', /^Replayed/.test(replayState.text) ? 'text-success' : !replayState.busy && /fail|No trusted/i.test(replayState.text) ? 'text-error' : 'text-text-3')}>{replayState.text}</p>}
          {showGo && goStruct && (
            <div className="border-b border-border-1 p-3">
              <div className="mb-1.5 flex items-center justify-between">
                <p className="text-[10px] uppercase tracking-wider text-text-4">Go types inferred from this message</p>
                <button onClick={() => void navigator.clipboard?.writeText(goStruct)} className="rounded border border-border-2 px-2 py-0.5 text-[11px] text-text-2 hover:border-accent hover:text-accent">Copy Go</button>
              </div>
              <pre className="max-h-72 overflow-auto border-b border-border-1 py-4 font-mono text-[11px] leading-relaxed text-text-2">{goStruct}</pre>
            </div>
          )}
        </section>
      )}
      </div>
    </div>
  )
}

export function PayloadCode({ text }: { text: string }) {
  if (!text) return <span>(empty payload)</span>
  if (text.length > 50000 || !/^[{[]/.test(text.trimStart())) return <>{text}</>
  return <>{text.split('\n').map((line, index) => (
    <span className="kafka-code-line" key={index}>
      {line.split(/("(?:[^"\\]|\\.)*"|\b(?:true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)/g).map((token, i, parts) => {
        if (i % 2 === 0) return token
        const kind = token.startsWith('"') ? (parts[i + 1]?.trimStart().startsWith(':') ? 'key' : 'string')
          : /^(true|false|null)$/.test(token) ? 'bool' : 'number'
        return <span key={i} data-token={kind}>{token}</span>
      })}
    </span>
  ))}</>
}
