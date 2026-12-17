import { useEffect, useMemo, useRef, useState } from 'react'
import { FileText, X } from 'lucide-react'
import type { DroppedDocument } from '@/lib/globalFileRouter'
import { renderMarkdown } from '@/lib/markdownDoc'
import { mermaidAsMarkdown } from '@/components/code-studio/codeStudioMarkdownMode'
import { useUiTranslation } from '@/lib/uiI18n'
import { MarkdownPreview } from './MarkdownPreview'

export default function DroppedDocumentReader({ file, onClose }: { file: DroppedDocument; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const preview = useRef<HTMLDivElement>(null)
  const [source, setSource] = useState<DroppedDocument | null>(null)
  const [missing, setMissing] = useState<{ file: DroppedDocument; href: string }>()
  const tr = useUiTranslation()
  const html = useMemo(() => renderMarkdown(file.kind === 'mermaid' ? mermaidAsMarkdown(file.text) : file.text), [file])
  useEffect(() => {
    const element = dialog.current
    element?.showModal()
    return () => element?.close()
  }, [])
  useEffect(() => {
    preview.current?.scrollTo(0, 0)
  }, [file])

  return <dialog ref={dialog} onCancel={onClose} aria-label={file.name} data-file-drop-target
    className="m-auto h-[94vh] w-[min(1100px,96vw)] overflow-hidden rounded-xl border border-border-2 bg-surface-0 text-text-1 shadow-xl backdrop:bg-black/60">
    <div className="flex h-full flex-col">
      <header className="flex items-center gap-3 border-b border-border-1 bg-surface-1 px-4 py-2 text-sm">
        <FileText size={17} className="shrink-0" />
        <strong className="min-w-0 flex-1 truncate" title={file.name}>{file.name}</strong>
        <button type="button" className="rounded border border-border-2 px-3 py-1 text-xs hover:bg-surface-2" onClick={() => setSource(source === file ? null : file)}>
          {source === file ? tr('Preview') : tr('Raw')}
        </button>
        <button type="button" className="rounded p-2 hover:bg-surface-2" aria-label={tr('Close')} onClick={onClose}><X size={16} /></button>
      </header>
      {missing?.file === file && <p role="status" className="truncate px-4 py-2 text-xs text-text-3">Drop the linked file to open it · {missing.href}</p>}
      {source === file
        ? <pre className="flex-1 overflow-auto p-5 font-mono text-sm">{file.text}</pre>
        : <MarkdownPreview ref={preview} html={html} className="mx-auto w-full max-w-[920px] px-5 py-7 leading-relaxed sm:px-10" onInternalLink={href => setMissing({ file, href })} />}
    </div>
  </dialog>
}
