import '@/styles/studioNothing.css'
import { useEffect, useRef, useState } from 'react'
import { MoreVertical, Save } from 'lucide-react'
import { cn } from '@/lib/utils'

export function FlowToolbarMenu({ items }: { items: { label: string; icon: typeof Save; onClick: () => void; disabled?: boolean }[] }) {
  const [open, setOpen] = useState(false)
  const rootRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    if (!open) return
    const onPointer = (event: PointerEvent) => { if (!rootRef.current?.contains(event.target as Node)) setOpen(false) }
    const onKey = (event: KeyboardEvent) => { if (event.key === 'Escape') setOpen(false) }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('keydown', onKey)
    return () => { document.removeEventListener('pointerdown', onPointer); document.removeEventListener('keydown', onKey) }
  }, [open])

  return (
    <div ref={rootRef} className="relative">
      <button onClick={() => setOpen((value) => !value)} aria-label="More flow actions" aria-expanded={open} className={cn('grid h-8 w-8 shrink-0 place-items-center rounded border transition-colors', open ? 'border-border-2 bg-surface-2 text-accent' : 'border-border-1 bg-surface-0 text-text-3 hover:border-border-3 hover:text-text-1')}>
        <MoreVertical size={14} />
      </button>
      {open && (
        <div className="absolute right-0 top-[calc(100%+6px)] z-50 w-[240px] overflow-hidden rounded-md border border-border-1 bg-surface-1 p-1.5 shadow-[0_24px_48px_rgba(0,0,0,0.28)]">
          {items.map((item) => (
            <button
              key={item.label}
              disabled={item.disabled}
              onClick={() => { setOpen(false); item.onClick() }}
              className="flex h-8 w-full items-center gap-2.5 whitespace-nowrap rounded px-2.5 text-left text-xs text-text-2 hover:bg-surface-2 hover:text-text-1 disabled:cursor-not-allowed disabled:opacity-40"
            >
              <item.icon size={13} className="text-text-3" />
              {item.label}
            </button>
          ))}
        </div>
      )}
    </div>
  )
}
