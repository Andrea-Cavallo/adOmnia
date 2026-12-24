import { useEffect, useMemo, useRef, useState } from 'react'
import { FileText, FolderOpen, Search } from 'lucide-react'
import { listMarkdownFiles, readMarkdownFile, selectMarkdownFolder, type MarkdownFileEntry } from '@/lib/markdown-api'
import { renderMarkdown } from '@/lib/markdownDoc'
import { safeSetItem } from '@/lib/safeLocalStorage'
import { MarkdownPreview } from './MarkdownPreview'

const FOLDER_KEY = 'adomnia.mdreader.folder'

function savedFolder(): string {
  try { return localStorage.getItem(FOLDER_KEY) ?? '' } catch { return '' }
}

/** Read-only documentation reader: pick a folder, filter its .md files, read them rendered. */
export function MarkdownReaderPanel() {
  const [root, setRoot] = useState(savedFolder)
  const [files, setFiles] = useState<MarkdownFileEntry[]>([])
  const [filter, setFilter] = useState('')
  const [current, setCurrent] = useState<MarkdownFileEntry | null>(null)
  const [text, setText] = useState('')
  const [error, setError] = useState('')
  const preview = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!root) return
    let cancelled = false
    listMarkdownFiles(root)
      .then((entries) => { if (!cancelled) { setFiles(entries); setError('') } })
      .catch((err: unknown) => { if (!cancelled) setError(err instanceof Error ? err.message : String(err)) })
    return () => { cancelled = true }
  }, [root])

  const open = async (file: MarkdownFileEntry) => {
    try {
      setText(await readMarkdownFile(root, file.path))
      setCurrent(file)
      setError('')
      preview.current?.scrollTo(0, 0)
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  const pickFolder = async () => {
    try {
      const folder = await selectMarkdownFolder()
      if (!folder) return
      safeSetItem(FOLDER_KEY, folder)
      setRoot(folder)
      setCurrent(null)
      setText('')
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    }
  }

  // Relative links between docs open the linked file when it is in the folder.
  const followLink = (href: string) => {
    const target = decodeURIComponent(href.replace(/^adomnia-md:/, '').split('#')[0]).replace(/^\.\//, '').toLowerCase()
    const match = files.find((file) => file.relPath.replace(/\\/g, '/').toLowerCase().endsWith(target))
    if (match) void open(match)
  }

  const html = useMemo(() => (text ? renderMarkdown(text, current?.path) : ''), [text, current?.path])
  const query = filter.trim().toLowerCase()
  const shown = query ? files.filter((file) => file.relPath.toLowerCase().includes(query)) : files

  return (
    <div className="flex h-full min-h-0">
      <aside className="flex w-72 shrink-0 flex-col border-r border-border-1 bg-surface-1">
        <div className="flex items-center gap-2 border-b border-border-1 p-2">
          <button type="button" onClick={() => void pickFolder()} className="flex h-7 min-w-0 flex-1 items-center gap-2 rounded-md px-2 text-left text-[12px] text-text-2 hover:bg-surface-2" title={root || 'Open a documentation folder'}>
            <FolderOpen size={14} className="shrink-0" />
            <span className="truncate">{root ? root.split(/[\\/]/).pop() : 'Open folder…'}</span>
          </button>
        </div>
        {root && (
          <label className="mx-2 my-2 flex h-7 items-center gap-2 rounded-md bg-surface-0 px-2 text-text-4 focus-within:ring-1 focus-within:ring-accent">
            <Search size={12} />
            <input value={filter} onChange={(event) => setFilter(event.target.value)} placeholder={`Filter ${files.length} files`} aria-label="Filter Markdown files" className="min-w-0 flex-1 bg-transparent text-[12px] text-text-2 outline-none" />
          </label>
        )}
        <ul className="min-h-0 flex-1 overflow-auto px-1 pb-2">
          {shown.map((file) => (
            <li key={file.path}>
              <button type="button" onClick={() => void open(file)} title={file.relPath}
                className={`flex w-full items-center gap-2 rounded-md px-2 py-1 text-left text-[12px] ${current?.path === file.path ? 'bg-surface-3 text-text-1' : 'text-text-3 hover:bg-surface-2'}`}>
                <FileText size={13} className="shrink-0" />
                <span className="min-w-0 flex-1 truncate">{file.name}</span>
                {file.dir && <span className="max-w-24 truncate text-[10.5px] text-text-4">{file.dir}</span>}
              </button>
            </li>
          ))}
          {root && !shown.length && <li className="px-2 py-3 text-[12px] text-text-4">No Markdown files.</li>}
        </ul>
      </aside>
      <section className="flex min-w-0 flex-1 flex-col">
        {error && <p role="alert" className="border-b border-border-1 px-4 py-2 text-[12px] text-danger">{error}</p>}
        {current
          ? <MarkdownPreview ref={preview} html={html} onInternalLink={followLink} className="mx-auto w-full max-w-[920px] px-5 py-7 leading-relaxed sm:px-10" />
          : <div className="grid flex-1 place-items-center text-[13px] text-text-4">{root ? 'Choose a file to read it.' : 'Open a folder to read its Markdown documentation.'}</div>}
      </section>
    </div>
  )
}
