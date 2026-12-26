// Pure domain model + helpers for the Markdown workspace.
// No React, no DOM, no Wails — safe to unit-test and reuse across components.
import { forceCenter, forceCollide, forceLink, forceManyBody, forceSimulation, type SimulationNodeDatum } from 'd3-force'
import type { MarkdownFileEntry } from '@/lib/markdown-api'
import { renderSafeHtml, replaceHtmlBlocks } from './markdownHtml'

export type { MarkdownFileEntry }

/** Editor/preview layout for the Markdown panel. */
export type MarkdownViewMode = 'split' | 'edit' | 'preview'

// ── Domain types ──────────────────────────────────────────────────────────────

export interface MarkdownWorkspace {
  root: string
  activeRelPath?: string
  files: MarkdownFileEntry[]
}

export interface MarkdownLink {
  from: string
  to: string
  label: string
  type: 'markdown' | 'wiki'
  resolved: boolean
}

export interface MarkdownEdge {
  from: string
  to: string
  label: string
  resolved: boolean
  type: 'markdown' | 'wiki'
}

export interface MarkdownGraphNode {
  id: string
  title: string
  relPath?: string
  unresolved?: boolean
  tags: string[]
}

export interface MarkdownGraphEdge {
  from: string
  to: string
  label: string
  resolved: boolean
}

export type AgentMemoryRelationType = 'references' | 'updates' | 'extends' | 'derives' | 'unresolved'

export interface AgentMemoryEntry {
  id: string
  type: 'document' | 'heading' | 'tag' | 'unresolved-link'
  text: string
  documentId: string
  line?: number
  level?: number
  current: boolean
}

export interface AgentMemoryDocument {
  id: string
  title: string
  path: string
  source: 'markdown'
  contentType: 'text/markdown'
  updatedAt: string
  tags: string[]
  memoryEntries: AgentMemoryEntry[]
}

export interface AgentMemoryRelation {
  id: string
  from: string
  to: string
  type: AgentMemoryRelationType
  resolved: boolean
  label: string
  evidence: {
    documentId: string
    linkType: 'markdown' | 'wiki'
    text: string
  }
}

export interface MarkdownTreeNode {
  name: string
  relPath: string
  children: MarkdownTreeNode[]
  file?: MarkdownFileEntry
}

export interface GraphNode {
  id: string
  label: string
  x: number
  y: number
  file?: MarkdownFileEntry
  unresolved?: boolean
}

export interface MarkdownHeading {
  level: number
  text: string
  line: number
}

export interface AgentGraphFile {
  schema: 'adomnia.markdown.graph'
  version: 1
  generatedAt: string
  root: string
  summary: {
    notes: number
    edges: number
    unresolved: number
    tags: string[]
  }
  workspace: MarkdownWorkspace
  links: MarkdownLink[]
  memory: {
    format: 'adomnia.supermemory-compatible'
    version: 1
    entrypoint?: string
    readOrder: string[]
    unresolved: string[]
    documents: AgentMemoryDocument[]
    relations: AgentMemoryRelation[]
  }
  graph: {
    nodes: MarkdownGraphNode[]
    edges: MarkdownGraphEdge[]
  }
  nodes: Array<{
    id: string
    title: string
    path: string
    size: number
    modifiedAt: string
    headings: MarkdownHeading[]
    tags: string[]
    backlinks: string[]
    outgoing: string[]
    unresolvedOutgoing: string[]
  }>
  edges: Array<{
    from: string
    to: string
    label: string
    resolved: boolean
  }>
}

export const RECENT_MARKDOWN_ROOT_KEY = 'adomnia.markdown.recentRoot'
export const MARKDOWN_UI_STATE_KEY = 'adomnia.markdown.uiState'

export const welcomeNote = [
  '# Markdown Workspace',
  '',
  'Open a folder of `.md` files or create a new note.',
  '',
  '- Local files stay on disk',
  '- Ctrl+S / Cmd+S saves the active note',
  '- `[[Wiki links]]` and `[markdown links](note.md)` are indexed for graph/backlinks',
].join('\n')

export const EMPTY_FOLDER_NOTE = '# Empty Markdown Folder\n\nCreate a new note to start.'

// ── Safe rendering ──────────────────────────────────────────────────────────

export function esc(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}

export function sanitizeUrl(url: string): string {
  // The browser URL parser ignores ASCII tab and newlines inside a URL, so a scheme check on the
  // raw string can be bypassed ("java<TAB>script:"); strip C0 controls before checking anything.
  const t = url.replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f]/g, '').replace(/[\t\n\r]/g, '').trim()
  if (!t) return '#'
  const lower = t.toLowerCase()
  // Allowlist, not blocklist: relative references and a closed set of schemes; anything else is '#'.
  if (/^[a-z][a-z0-9+.-]*:/.test(lower)) {
    if (/^(https?|mailto|tel|file|adomnia-md):/.test(lower)) return t
    if (/^data:image\/(png|jpe?g|gif|webp|bmp|x-icon|vnd\.microsoft\.icon|avif|svg\+xml);base64,/i.test(t)) return t
    return '#'
  }
  return t
}

export function pathToFileUrl(path: string): string {
  const normalized = path.replace(/\\/g, '/')
  const prefixed = normalized.startsWith('/') ? normalized : `/${normalized}`
  return `file://${prefixed.split('/').map((part) => encodeURIComponent(part)).join('/')}`
}

function resolveMarkdownAssetUrl(src: string, sourcePath?: string): string {
  const clean = src.trim()
  if (!clean || /^(https?:|mailto:|tel:|data:|file:|#|adomnia-md:)/i.test(clean)) return clean
  if (!sourcePath) return clean
  const baseParts = sourcePath.replace(/\\/g, '/').split('/').slice(0, -1)
  for (const part of clean.replace(/\\/g, '/').split('/')) {
    if (!part || part === '.') continue
    if (part === '..') baseParts.pop()
    else baseParts.push(part)
  }
  return pathToFileUrl(baseParts.join('/'))
}

// Contenitori Yuque `:::info`/`:::warning`/`:::danger`: un titolo e paragrafi con le stesse
// regole inline del resto del documento. Un tipo sconosciuto resta un callout neutro.
const CALLOUTS: Record<string, { label: string; classes: string }> = {
  info: { label: 'Info', classes: 'border-accent/40 bg-accent/10' },
  note: { label: 'Note', classes: 'border-border-2 bg-surface-2' },
  tips: { label: 'Tip', classes: 'border-success/40 bg-success/10' },
  success: { label: 'Success', classes: 'border-success/40 bg-success/10' },
  warning: { label: 'Warning', classes: 'border-warning/40 bg-warning/10' },
  danger: { label: 'Danger', classes: 'border-danger/40 bg-danger/10' },
}

function renderCallout(kind: string | undefined, body: string[], inline: (text: string) => string): string {
  const type = (kind ?? 'note').toLowerCase()
  const tone = CALLOUTS[type] ?? { label: type.charAt(0).toUpperCase() + type.slice(1), classes: 'border-border-2 bg-surface-2' }
  const paragraphs = body.map((line) => line.trim()).filter(Boolean)
  const content = paragraphs.map((line) => `<p class="my-0.5 text-xs leading-relaxed text-text-2">${inline(line)}</p>`).join('')
  return `<div class="my-3 rounded-md border ${tone.classes} px-3 py-2"><div class="mb-1 text-[11px] font-semibold text-text-2">${esc(tone.label)}</div>${content}</div>`
}

/** Slug di un titolo per i link interni: minuscolo, senza punteggiatura, spazi in trattini. */
// One pass: drops every "<...>" (from a '<' to the next '>'). Once a '<' has no '>' after it, no later one has either,
// so a single indexOf failure ends the scan: linear, unlike /<[^>]*>/g that rescans the rest for each '<'.
function removeTagsOnce(text: string): string {
  let out = ''
  let from = 0
  for (let open = text.indexOf('<'); open !== -1; open = text.indexOf('<', from)) {
    const close = text.indexOf('>', open + 1)
    if (close === -1) break
    out += text.slice(from, open)
    from = close + 1
  }
  return out + text.slice(from)
}

function stripTags(text: string): string {
  let current = text
  for (let previous = ''; previous !== current; ) {
    previous = current
    current = removeTagsOnce(current) // repeat: removing "<b>" from "<<b>b>" leaves a new tag
  }
  return current
}

function headingSlug(text: string): string {
  const slug = stripTags(text.toLowerCase().normalize('NFKD').replace(/[\u0300-\u036f]/g, ''))
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .trim()
    .replace(/\s+/g, '-')
  return slug || 'section'
}

/** Index of a code block held back as a `\x00BLK<n>\x00` placeholder, or null when the line is not one. */
function blockPlaceholderIndex(line: string): number | null {
  const open = '\x00BLK'
  if (!line.startsWith(open) || !line.endsWith('\x00')) return null
  const digits = line.slice(open.length, -1)
  return /^\d+$/.test(digits) ? Number(digits) : null
}

export function renderMarkdown(md: string, sourcePath?: string): string {
  const codeBlocks: string[] = []
  const withFrontmatter = md.replace(/^---\r?\n([\s\S]*?)\r?\n---(?=\r?\n|$)/, (_m, body) => {
    const safe = esc(body.trim())
    const html = [
      '<div class="my-3 rounded-md border border-border-2 overflow-hidden text-xs">',
      '<div class="px-3 py-1.5 bg-surface-3 border-b border-border-2 font-mono text-text-4 uppercase" style="font-size:9px">frontmatter</div>',
      `<pre class="bg-surface-2 px-4 py-3 overflow-x-auto m-0 leading-5"><code class="font-mono text-text-2 whitespace-pre" style="font-size:11px">${safe}</code></pre>`,
      '</div>',
    ].join('')
    const idx = codeBlocks.length
    codeBlocks.push(html)
    return `\x00BLK${idx}\x00`
  })
  const text = withFrontmatter.replace(/```([\w.-]*)\r?\n([\s\S]*?)```/g, (_m, lang, code) => {
    const label = lang || 'code'
    const safe = esc(code.replace(/\r?\n$/, ''))
    const html = [
      '<div class="my-3 rounded-md border border-border-2 overflow-hidden text-xs">',
      '<div class="flex items-center gap-2 px-3 py-1.5 bg-surface-3 border-b border-border-2">',
      `<span class="font-mono font-semibold text-text-4 uppercase" style="font-size:9px">${esc(label)}</span>`,
      '</div>',
      '<pre class="bg-surface-2 px-4 py-3 overflow-x-auto m-0 leading-5">',
      `<code class="font-mono text-text-2 whitespace-pre" style="font-size:11px">${safe}</code>`,
      '</pre></div>',
    ].join('')
    const idx = codeBlocks.length
    // Un blocco mermaid resta leggibile come codice finché l'anteprima non lo sostituisce con il diagramma.
    codeBlocks.push(label.toLowerCase() === 'mermaid' ? `<div class="md-mermaid" data-mermaid="${esc(code)}">${html}</div>` : html)
    return `\x00BLK${idx}\x00`
  })

  // HTML grezzo (README di GitHub: <p align="center">, <img width>, <details>): riscritto da un elenco chiuso di tag.
  const withHtml = replaceHtmlBlocks(text, (block) => {
    const html = renderSafeHtml(block, { url: (value, attribute) => sanitizeUrl(attribute === 'src' ? resolveMarkdownAssetUrl(value, sourcePath) : value) })
    codeBlocks.push(`<div class="my-2">${html}</div>`)
    return `\x00BLK${codeBlocks.length - 1}\x00`
  })

  function inlineEsc(raw: string): string {
    let s = raw.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    const inlineCodes: string[] = []
    s = s.replace(/`([^`\n]+)`/g, (_m, c) => {
      // c è già escapato da inlineEsc: un secondo esc mostrerebbe "&amp;" al posto di "&".
      const html = `<code class="bg-surface-2 border border-border-2 px-1 py-px rounded font-mono text-accent-light" style="font-size:11px">${c}</code>`
      const i = inlineCodes.length
      inlineCodes.push(html)
      return `\x00IC${i}\x00`
    })
    s = s.replace(/\*\*\*(.+?)\*\*\*/g, '<strong class="font-semibold text-text-1"><em>$1</em></strong>')
    s = s.replace(/\*\*(.+?)\*\*/g, '<strong class="font-semibold text-text-1">$1</strong>')
    s = s.replace(/\*([^*\n]+)\*/g, '<em class="italic text-text-2">$1</em>')
    s = s.replace(/!\[([^\]]*)\]\(([^)]+)\)/g, (_m, alt, src) =>
      `<img src="${esc(sanitizeUrl(resolveMarkdownAssetUrl(src, sourcePath)))}" alt="${esc(alt)}" class="max-w-full rounded border border-border-1 bg-surface-1 my-2 block" loading="lazy" />`)
    s = s.replace(/(?<!\[)\[([^\]]+)\]\(([^)]+)\)/g, (_m, label, href) =>
      `<a href="${esc(sanitizeUrl(href))}" class="text-accent underline hover:opacity-80 transition-opacity">${label}</a>`)
    s = s.replace(/(?<!\[)\[\[([^\]|#]+)(?:#[^\]|]+)?(?:\|([^\]]+))?\]\]/g, (_m, target, alias) =>
      `<a href="adomnia-md:${esc(target)}" class="text-accent underline hover:opacity-80 transition-opacity">${esc(alias || target)}</a>`)
    // `==testo==` è l'evidenziazione usata da Yuque: resta testo, non HTML.
    s = s.replace(/==([^=\n]+)==/g, '<mark class="rounded bg-warning/25 px-0.5 text-text-1">$1</mark>')
    inlineCodes.forEach((h, i) => { s = s.replace(`\x00IC${i}\x00`, h) })
    return s
  }

  const out: string[] = []
  let inUL = false
  let inOL = false
  const headingIds = new Map<string, number>()
  const closeList = () => {
    if (inUL) { out.push('</ul>'); inUL = false }
    if (inOL) { out.push('</ol>'); inOL = false }
  }

  const lines = withHtml.split('\n')
  for (let idx = 0; idx < lines.length; idx += 1) {
    const raw = lines[idx]
    const line = raw.trim()
    const block = blockPlaceholderIndex(line)
    if (block !== null) { closeList(); out.push(codeBlocks[block]); continue }

    // Contenitori Yuque `:::info … :::` (callout): il corpo usa le stesse regole inline del testo.
    const callout = /^:::[ \t]*([A-Za-z]*)/.exec(line)
    if (callout) {
      const summary = line.slice(callout[0].length).replace(/^[ \t]*/, '')
      const body: string[] = summary.trim() ? [summary] : []
      idx += 1
      while (idx < lines.length && !/^:::\s*$/.test(lines[idx].trim())) {
        body.push(lines[idx])
        idx += 1
      }
      closeList()
      out.push(renderCallout(callout[1] || undefined, body, inlineEsc))
      continue
    }

    if (/^---+$/.test(line)) { closeList(); out.push('<hr class="border-border-1 my-4" />'); continue }

    if (line.includes('|') && lines[idx + 1]?.trim().match(/^\|?\s*:?-{3,}:?\s*(\|\s*:?-{3,}:?\s*)+\|?$/)) {
      closeList()
      const header = line.replace(/^\||\|$/g, '').split('|').map((cell) => cell.trim())
      const rows: string[][] = []
      idx += 2
      while (idx < lines.length && lines[idx].trim().includes('|')) {
        rows.push(lines[idx].trim().replace(/^\||\|$/g, '').split('|').map((cell) => cell.trim()))
        idx += 1
      }
      idx -= 1
      out.push('<div class="my-3 overflow-x-auto rounded-md border border-border-2"><table class="w-full border-collapse text-xs">')
      out.push('<thead><tr>')
      header.forEach((cell) => out.push(`<th class="border-b border-border-2 bg-surface-2 px-3 py-2 text-left font-semibold text-text-1">${inlineEsc(cell)}</th>`))
      out.push('</tr></thead><tbody>')
      rows.forEach((row) => {
        out.push('<tr>')
        header.forEach((_, cellIndex) => out.push(`<td class="border-b border-border-1 px-3 py-2 text-text-2">${inlineEsc(row[cellIndex] || '')}</td>`))
        out.push('</tr>')
      })
      out.push('</tbody></table></div>')
      continue
    }

    const h = raw.match(/^(#{1,6})\s+(.+)/)
    if (h) {
      closeList()
      const level = h[1].length
      const classes = [
        'text-xl font-bold mt-4 mb-3 pb-1.5 border-b border-border-1',
        'text-lg font-bold mt-5 mb-2 pb-1 border-b border-border-1',
        'text-base font-semibold mt-4 mb-1 pb-1 border-b border-border-1',
        'text-sm font-semibold mt-3 mb-1',
        'text-xs font-semibold mt-2 mb-0.5',
        'text-xs font-medium mt-2 mb-0.5',
      ][level - 1]
      // Un id stabile rende utilizzabili i link a un titolo e il TOC di Yuque; i duplicati
      // ricevono un suffisso per non produrre id ripetuti.
      const base = headingSlug(h[2])
      const seen = headingIds.get(base) ?? 0
      headingIds.set(base, seen + 1)
      const id = seen === 0 ? base : `${base}-${seen}`
      out.push(`<h${level}${id ? ` id="${id}"` : ''} class="${classes} text-text-1">${inlineEsc(h[2])}</h${level}>`)
      continue
    }

    const bq = raw.match(/^>\s*(.+)/)
    if (bq) {
      closeList()
      out.push(`<blockquote class="border-l-[3px] border-accent/50 pl-3 my-2 text-text-3 italic text-xs leading-relaxed">${inlineEsc(bq[1])}</blockquote>`)
      continue
    }

    const task = raw.match(/^[-*+]\s+\[( |x|X)]\s+(.+)/)
    if (task) {
      if (!inUL) { closeList(); out.push('<ul class="my-1.5 space-y-0.5">'); inUL = true }
      const checked = task[1].toLowerCase() === 'x' ? 'checked' : ''
      out.push(`<li class="flex gap-1.5 text-text-2 text-xs leading-relaxed"><input type="checkbox" ${checked} disabled class="mt-0.5" /><span>${inlineEsc(task[2])}</span></li>`)
      continue
    }

    const ul = raw.match(/^[-*+]\s+(.+)/)
    if (ul) {
      if (!inUL) { closeList(); out.push('<ul class="my-1.5 space-y-0.5">'); inUL = true }
      out.push(`<li class="flex gap-1.5 text-text-2 text-xs leading-relaxed"><span class="text-text-4 select-none shrink-0 mt-px">-</span><span>${inlineEsc(ul[1])}</span></li>`)
      continue
    }

    const ol = raw.match(/^(\d+)\.\s+(.+)/)
    if (ol) {
      if (!inOL) { closeList(); out.push('<ol class="my-1.5 space-y-0.5 list-decimal list-inside">'); inOL = true }
      out.push(`<li class="text-text-2 text-xs leading-relaxed">${inlineEsc(ol[2])}</li>`)
      continue
    }

    if (inUL || inOL) closeList()
    if (!line) { out.push('<div class="h-2"></div>'); continue }
    out.push(`<p class="text-text-2 text-xs leading-relaxed my-1">${inlineEsc(raw)}</p>`)
  }

  closeList()
  return out.join('\n')
}

// ── Link indexing + resolution ────────────────────────────────────────────────

export function normalizeRelPath(path: string): string {
  return path.replace(/\\/g, '/').replace(/^\.\//, '')
}

export function noteKey(path: string): string {
  return normalizeRelPath(path).replace(/(?<!#)#.*$/, '').replace(/\.(md|markdown)$/i, '').toLowerCase()
}

export function noteTitle(file: MarkdownFileEntry): string {
  return file.name.replace(/\.(md|markdown)$/i, '')
}

export function buildFileLookup(files: MarkdownFileEntry[]): Map<string, MarkdownFileEntry> {
  const lookup = new Map<string, MarkdownFileEntry>()
  files.forEach((file) => {
    lookup.set(noteKey(file.relPath), file)
    lookup.set(noteKey(file.name), file)
    lookup.set(noteKey(noteTitle(file)), file)
  })
  return lookup
}

// Collapse `.` and `..` segments so parent-relative links (e.g. `../concepts.md`)
// resolve against the flat note index.
function collapseRelative(path: string): string {
  const out: string[] = []
  for (const seg of path.replace(/\\/g, '/').split('/')) {
    if (seg === '' || seg === '.') continue
    if (seg === '..') { out.pop(); continue }
    out.push(seg)
  }
  return out.join('/')
}

export function resolveMarkdownTarget(
  target: string,
  fromFile: MarkdownFileEntry,
  lookup: Map<string, MarkdownFileEntry>,
): MarkdownFileEntry | undefined {
  const clean = target.trim().replace(/^adomnia-md:/, '').replace(/(?<!#)#.*$/, '')
  if (!clean || /^(https?:|mailto:|tel:|data:|javascript:)/i.test(clean)) return undefined
  const fromDir = fromFile.dir === '.' ? '' : fromFile.dir
  const candidates = [
    clean,
    `${clean}.md`,
    fromDir ? `${fromDir}/${clean}` : clean,
    fromDir ? `${fromDir}/${clean}.md` : `${clean}.md`,
  ]
  for (const candidate of candidates) {
    const hit = lookup.get(noteKey(collapseRelative(candidate)))
    if (hit) return hit
  }
  return undefined
}

export function extractMarkdownEdges(
  file: MarkdownFileEntry,
  content: string,
  lookup: Map<string, MarkdownFileEntry>,
): MarkdownEdge[] {
  const edges: MarkdownEdge[] = []
  const pushTarget = (target: string, label: string, type: MarkdownEdge['type']) => {
    const resolved = resolveMarkdownTarget(target, file, lookup)
    edges.push({
      from: file.relPath,
      to: resolved?.relPath || target.replace(/(?<!#)#.*$/, ''),
      label,
      resolved: Boolean(resolved),
      type,
    })
  }

  const standard = /(?<![![])!?\[[^\]]*]\(([^)]+)\)/g
  let match: RegExpExecArray | null
  while ((match = standard.exec(content))) pushTarget(match[1], match[1], 'markdown')

  const wiki = /(?<!\[)\[\[([^\]|#]+)(?:#[^\]|]+)?(?:\|([^\]]+))?]]/g
  while ((match = wiki.exec(content))) pushTarget(match[1], match[2] || match[1], 'wiki')
  return edges
}

export function classifyMemoryRelation(edge: Pick<MarkdownEdge, 'to' | 'label' | 'resolved'>): AgentMemoryRelationType {
  if (!edge.resolved) return 'unresolved'
  const text = `${edge.to} ${edge.label}`.toLowerCase()
  if (/\b(update|updates|updated|changelog|release|roadmap|migration|migrate)\b/.test(text)) return 'updates'
  if (/\b(architecture|design|concept|concepts|spec|docs?|guide|readme|manual|reference)\b/.test(text)) return 'extends'
  if (/\b(derived|derives|from|source|based|fork|origin)\b/.test(text)) return 'derives'
  return 'references'
}

export function buildMarkdownTree(files: MarkdownFileEntry[]): MarkdownTreeNode[] {
  const root: MarkdownTreeNode = { name: '', relPath: '', children: [] }
  for (const file of files) {
    const parts = file.relPath.split('/').filter(Boolean)
    let current = root
    parts.forEach((part, index) => {
      const relPath = parts.slice(0, index + 1).join('/')
      let child = current.children.find((node) => node.name === part)
      if (!child) {
        child = { name: part, relPath, children: [] }
        current.children.push(child)
      }
      if (index === parts.length - 1) child.file = file
      current = child
    })
  }
  const sortNodes = (nodes: MarkdownTreeNode[]) => {
    nodes.sort((a, b) => {
      if (Boolean(a.file) !== Boolean(b.file)) return a.file ? 1 : -1
      return a.name.localeCompare(b.name)
    })
    nodes.forEach((node) => sortNodes(node.children))
  }
  sortNodes(root.children)
  return root.children
}

export function buildGraphNodes(
  files: MarkdownFileEntry[],
  edges: MarkdownEdge[],
  activeFile: MarkdownFileEntry | null,
): GraphNode[] {
  const ids = new Map<string, MarkdownFileEntry | undefined>()
  files.forEach((file) => ids.set(file.relPath, file))
  edges.forEach((edge) => {
    if (!edge.resolved && !ids.has(edge.to)) ids.set(edge.to, undefined)
  })
  const entries = Array.from(ids.entries()).slice(0, 80)
  const centerX = 150
  const centerY = 92
  const radius = Math.max(42, Math.min(76, entries.length * 4))
  type D3GraphNode = GraphNode & SimulationNodeDatum
  const nodes: D3GraphNode[] = entries.map(([id, file], index) => {
    const angle = entries.length <= 1 ? 0 : (Math.PI * 2 * index) / entries.length - Math.PI / 2
    const isActive = activeFile?.relPath === id
    return {
      id,
      file,
      label: file ? noteTitle(file) : id,
      x: isActive ? centerX : centerX + Math.cos(angle) * radius,
      y: isActive ? centerY : centerY + Math.sin(angle) * radius,
      unresolved: !file,
    }
  })
  const nodeIds = new Set(nodes.map((node) => node.id))
  const links = edges
    .filter((edge) => nodeIds.has(edge.from) && nodeIds.has(edge.to))
    .map((edge) => ({ source: edge.from, target: edge.to }))
  const simulation = forceSimulation<D3GraphNode>(nodes)
    .force('link', forceLink<D3GraphNode, { source: string; target: string }>(links).id((node) => node.id).distance(50).strength(0.42))
    .force('charge', forceManyBody().strength(-95))
    .force('collide', forceCollide<D3GraphNode>().radius(14))
    .force('center', forceCenter(centerX, centerY).strength(0.08))
    .stop()
  simulation.tick(130)
  nodes.forEach((node) => {
    if (activeFile?.relPath === node.id) {
      node.x = centerX
      node.y = centerY
      return
    }
    node.x = Math.max(14, Math.min(286, node.x ?? centerX))
    node.y = Math.max(14, Math.min(170, node.y ?? centerY))
  })
  return nodes
}

export function extractHeadings(content: string): MarkdownHeading[] {
  return content.split('\n').flatMap((line, index) => {
    const match = line.match(/^(#{1,6})\s+(.+)/)
    if (!match) return []
    return [{ level: match[1].length, text: match[2].trim(), line: index + 1 }]
  })
}

export function extractTags(content: string): string[] {
  const tags = new Set<string>()
  const frontmatter = content.match(/^---\r?\n([\s\S]*?)\r?\n---/)
  if (frontmatter) {
    const tagLine = frontmatter[1].match(/^tags:(.*)$/m)
    if (tagLine) {
      tagLine[1]
        .replace(/[[\],]/g, ' ')
        .split(/\s+/)
        .map((tag) => tag.replace(/^#/, '').trim())
        .filter(Boolean)
        .forEach((tag) => tags.add(tag))
    }
  }
  const inline = content.matchAll(/(^|\s)#([A-Za-z0-9_/-]{2,})/g)
  for (const match of inline) tags.add(match[2])
  return Array.from(tags).sort((a, b) => a.localeCompare(b))
}

function noteMemoryText(content: string, title: string): string {
  const body = content
    .replace(/^---\r?\n[\s\S]*?\r?\n---/, '')
    .replace(/```[\s\S]*?```/g, ' ')
    .replace(/^#{1,6}\s+/gm, '')
    .replace(/(?<!\[)\[[^\]]+]\([^)]+\)/g, (match) => match.replace(/^\[|\]\([^)]+\)$/g, ''))
    .replace(/(?<!\[)\[\[([^\]|#]+)(?:#[^\]|]+)?(?:\|([^\]]+))?]]/g, (_m, target, alias) => alias || target)
    .replace(/\s+/g, ' ')
    .trim()
  return body || title
}

function buildMemoryDocuments(
  files: MarkdownFileEntry[],
  contentsByPath: Record<string, string>,
  edges: MarkdownEdge[],
): AgentMemoryDocument[] {
  return files.map((file) => {
    const content = contentsByPath[file.path] || ''
    const title = noteTitle(file)
    const headings = extractHeadings(content)
    const tags = extractTags(content)
    const unresolvedOutgoing = edges.filter((edge) => edge.from === file.relPath && !edge.resolved)
    const memoryEntries: AgentMemoryEntry[] = [
      {
        id: `${file.relPath}#document`,
        type: 'document',
        text: noteMemoryText(content, title).slice(0, 360),
        documentId: file.relPath,
        current: true,
      },
      ...headings.map((heading) => ({
        id: `${file.relPath}#heading-${heading.line}`,
        type: 'heading' as const,
        text: heading.text,
        documentId: file.relPath,
        line: heading.line,
        level: heading.level,
        current: true,
      })),
      ...tags.map((tag) => ({
        id: `${file.relPath}#tag-${tag}`,
        type: 'tag' as const,
        text: tag,
        documentId: file.relPath,
        current: true,
      })),
      ...unresolvedOutgoing.map((edge, index) => ({
        id: `${file.relPath}#unresolved-${index}`,
        type: 'unresolved-link' as const,
        text: edge.to,
        documentId: file.relPath,
        current: false,
      })),
    ]
    return {
      id: file.relPath,
      title,
      path: file.path,
      source: 'markdown',
      contentType: 'text/markdown',
      updatedAt: file.modifiedAt,
      tags,
      memoryEntries,
    }
  })
}

export function buildAgentGraph(
  root: string,
  files: MarkdownFileEntry[],
  contentsByPath: Record<string, string>,
  edges: MarkdownEdge[],
): AgentGraphFile {
  const allTags = new Set<string>()
  const unresolved = new Set(edges.filter((edge) => !edge.resolved).map((edge) => edge.to))
  const memoryDocuments = buildMemoryDocuments(files, contentsByPath, edges)
  const memoryRelations: AgentMemoryRelation[] = edges.map((edge, index) => ({
    id: `${edge.from}->${edge.to}#${index}`,
    from: edge.from,
    to: edge.to,
    type: classifyMemoryRelation(edge),
    resolved: edge.resolved,
    label: edge.label,
    evidence: {
      documentId: edge.from,
      linkType: edge.type,
      text: edge.label,
    },
  }))
  const nodes = files.map((file) => {
    const content = contentsByPath[file.path] || ''
    const tags = extractTags(content)
    tags.forEach((tag) => allTags.add(tag))
    const outgoing = edges.filter((edge) => edge.from === file.relPath && edge.resolved).map((edge) => edge.to)
    const unresolvedOutgoing = edges.filter((edge) => edge.from === file.relPath && !edge.resolved).map((edge) => edge.to)
    const backlinks = edges.filter((edge) => edge.to === file.relPath && edge.resolved).map((edge) => edge.from)
    return {
      id: file.relPath,
      title: noteTitle(file),
      path: file.path,
      size: file.size,
      modifiedAt: file.modifiedAt,
      headings: extractHeadings(content),
      tags,
      backlinks: Array.from(new Set(backlinks)).sort((a, b) => a.localeCompare(b)),
      outgoing: Array.from(new Set(outgoing)).sort((a, b) => a.localeCompare(b)),
      unresolvedOutgoing: Array.from(new Set(unresolvedOutgoing)).sort((a, b) => a.localeCompare(b)),
    }
  })
  return {
    schema: 'adomnia.markdown.graph',
    version: 1,
    generatedAt: new Date().toISOString(),
    root,
    summary: {
      notes: files.length,
      edges: edges.length,
      unresolved: unresolved.size,
      tags: Array.from(allTags).sort((a, b) => a.localeCompare(b)),
    },
    workspace: {
      root,
      files,
    },
    links: edges.map((edge) => ({
      from: edge.from,
      to: edge.to,
      label: edge.label,
      type: edge.type,
      resolved: edge.resolved,
    })),
    memory: {
      format: 'adomnia.supermemory-compatible',
      version: 1,
      entrypoint: files[0]?.relPath,
      readOrder: files.map((file) => file.relPath),
      unresolved: Array.from(unresolved).sort((a, b) => a.localeCompare(b)),
      documents: memoryDocuments,
      relations: memoryRelations,
    },
    graph: {
      nodes: nodes.map((node) => ({
        id: node.id,
        title: node.title,
        relPath: node.id,
        tags: node.tags,
      })),
      edges: edges.map((edge) => ({
        from: edge.from,
        to: edge.to,
        label: edge.label,
        resolved: edge.resolved,
      })),
    },
    nodes,
    edges: edges.map((edge) => ({
      from: edge.from,
      to: edge.to,
      label: edge.label,
      resolved: edge.resolved,
    })),
  }
}
