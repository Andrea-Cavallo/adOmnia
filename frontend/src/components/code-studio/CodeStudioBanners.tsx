/** In Zen Mode l'unica chrome: una pillola discreta in basso che compare al passaggio del mouse. */
export function ZenExit({ onExit }: { onExit: () => void }) {
  return (
    <div className="group pointer-events-none fixed inset-x-0 bottom-0 z-40 flex h-10 items-end justify-center pb-2">
      <button type="button" onClick={onExit} className="pointer-events-auto rounded-full border border-border-2 bg-surface-1/95 px-3 py-1 text-[11px] text-text-3 opacity-0 shadow-lg transition-opacity duration-150 hover:text-text-1 focus-visible:opacity-100 group-hover:opacity-100">
        Exit Zen Mode · Alt+Shift+Z
      </button>
    </div>
  )
}
