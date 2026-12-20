import type { DbResult } from './dbShared'

/** The result to show: the first set, or one of the extra sets a batch or procedure returned. */
export function resultSetAt(result: DbResult | null, index: number): DbResult | null {
  const extra = result?.resultSets?.[index - 1]
  return result && extra ? { ...result, ...extra, resultSets: result.resultSets } : result
}

/** Tabs to switch between the result sets of one run; hidden when there is only one. */
export function ResultSetTabs({ result, index, onSelect }: { result: DbResult | null; index: number; onSelect: (index: number) => void }) {
  const count = 1 + (result?.resultSets?.length ?? 0)
  if (count < 2) return null
  return (
    <div role="tablist" aria-label="Result sets" className="flex shrink-0 gap-1 overflow-x-auto border-b border-border-1 px-2 py-1">
      {Array.from({ length: count }, (_, i) => (
        <button
          key={i}
          role="tab"
          aria-selected={i === index}
          onClick={() => onSelect(i)}
          className={`rounded px-2 py-0.5 text-[11px] ${i === index ? 'bg-surface-3 text-text-1' : 'text-text-3 hover:bg-surface-2 hover:text-text-1'}`}
        >
          Result {i + 1}
        </button>
      ))}
    </div>
  )
}
