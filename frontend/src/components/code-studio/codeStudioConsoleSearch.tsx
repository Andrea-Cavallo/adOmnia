import { useMemo, type ReactNode } from 'react'
import { useCodeStudioStore } from '@/stores/codeStudio'
import type { GoIDEExecution } from '@/lib/code-studio-api'
import { escapeRegExp } from '@/lib/loginspector/query'
import { dockerRedrawKey, parseConsoleLines, type ConsoleParsedLine, type ConsoleRedrawKey } from './codeStudioConsoleLines'
import { consoleOutputLines } from './codeStudioConsolePresentation'

/** Start and end offsets of a match in the plain text of a line. */
export type ConsoleMatch = readonly [start: number, end: number]

const NO_MATCHES: ConsoleMatch[] = []

/** Every case-insensitive occurrence of `query` in `text`. */
export function consoleMatches(text: string, query: string): ConsoleMatch[] {
  if (!query) return NO_MATCHES
  const pattern = new RegExp(escapeRegExp(query), 'gi')
  return Array.from(text.matchAll(pattern), (match) => [match.index, match.index + match[0].length] as const)
}

/** Output lines shown by the console: without system lines when `onlyLogs`, only the matching ones when searching. */
export function searchConsoleLines(lines: ConsoleParsedLine[], query: string, onlyLogs: boolean): ConsoleParsedLine[] {
  return consoleOutputLines(lines).filter((line) => (!onlyLogs || line.stream !== 'system') && (!query || consoleMatches(line.text, query).length > 0))
}

/** Marks the matches inside one coloured segment; `offset` is where it starts in the line, so a match can span segments. */
export function markConsoleText(text: string, offset: number, matches: ConsoleMatch[]): ReactNode {
  const parts: ReactNode[] = []
  let index = 0
  for (const [matchStart, matchEnd] of matches) {
    const start = Math.max(matchStart - offset, index)
    const end = Math.min(matchEnd - offset, text.length)
    if (start >= end) continue
    if (start > index) parts.push(text.slice(index, start))
    parts.push(<mark key={start} className="rounded-[2px] bg-accent/35 text-text-1">{text.slice(start, end)}</mark>)
    index = end
  }
  if (!parts.length) return text
  return [...parts, text.slice(index)]
}

/** The redraw rule belongs to the run: the parser caches its lines, so every caller must use the same one. */
export function consoleRedrawKey(kind: string | undefined): ConsoleRedrawKey | undefined {
  return kind === 'docker-compose' || kind === 'docker-run' ? dockerRedrawKey : undefined
}

interface ConsoleNoMatchesProps {
  query: string
  onlyLogs: boolean
  otherRuns: GoIDEExecution[]
  label: (execution: GoIDEExecution) => string
  onSelect: (runId: string) => void
}

/** Nothing found in this run: says so and offers the other runs whose output contains the text. */
export function ConsoleNoMatches({ query, onlyLogs, otherRuns, label, onSelect }: Readonly<ConsoleNoMatchesProps>) {
  const consoleByRun = useCodeStudioStore((state) => state.consoleByRun)
  const found = useMemo(() => otherRuns
    .map((execution) => ({ execution, count: searchConsoleLines(parseConsoleLines(consoleByRun[execution.id] ?? [], consoleRedrawKey(execution.kind)), query, onlyLogs).length }))
    .filter(({ count }) => count > 0), [consoleByRun, otherRuns, query, onlyLogs])
  return <div className="text-text-3">
    <p>No output of this run matches “{query}”.</p>
    {found.length > 0 && <p className="mt-1 flex flex-wrap items-center gap-2 font-sans text-[12px]">
      Found in:
      {found.map(({ execution, count }) => <button key={execution.id} type="button" onClick={() => onSelect(execution.id)} className="rounded-md bg-surface-3 px-2 text-text-1 hover:text-accent">{label(execution)} ({count.toLocaleString()})</button>)}
    </p>}
  </div>
}
