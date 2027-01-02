import type { ReactNode } from 'react'
import { Loader2 } from 'lucide-react'
import { CodeStudioButton } from './CodeStudioModal'

const ROW = 'flex items-center gap-2 px-3 text-[11px]'

/** The project a tool dialog works on, when there are several. */
export function ToolProjectSelect({ caption, label, value, options, onChange }: {
  caption: string
  label: string
  value: string
  options: ReadonlyArray<{ value: string; text: string }>
  onChange: (value: string) => void
}) {
  return (
    <label className={`${ROW} border-b border-border-1 py-2 text-text-3`}>
      {caption}
      <select aria-label={label} className="gs-input min-w-0 flex-1 text-[11px]" value={value} onChange={(event) => onChange(event.target.value)}>
        {options.map((option) => <option key={option.value} value={option.value}>{option.text}</option>)}
      </select>
    </label>
  )
}

/** The command of the dialog that is running now. */
export function ToolBusyRow({ label }: { label: string }) {
  return <p role="status" className={`${ROW} border-b border-border-1 py-2 text-text-3`}><Loader2 size={12} className="animate-spin" /> {label}… The output is in the Run console.</p>
}

export function ToolLoadingRow({ children }: { children: ReactNode }) {
  return <p role="status" className={`${ROW} py-3 text-text-3`}><Loader2 size={12} className="animate-spin" /> {children}</p>
}

export function ToolErrorRow({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div role="alert" className={`${ROW} py-3 text-danger`}>
      <span className="min-w-0 flex-1 whitespace-pre-wrap break-words">{message}</span>
      <CodeStudioButton small onClick={onRetry}>Try again</CodeStudioButton>
    </div>
  )
}
