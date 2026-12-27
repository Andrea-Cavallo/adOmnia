/**
 * AI Studio mark: a run prompt (chevron + baseline), drawn for this panel.
 * The panel executes saved requests, stress runs and agent turns, so the glyph
 * is the "run" prompt rather than a generic library icon. Stroke-based on
 * currentColor to sit next to the Lucide icons of the tab bar and palette.
 */
export function AiStudioIcon({ size = 16, className }: { size?: number; className?: string }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2.2}
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden="true"
    >
      <path d="M6.5 5.5 13 12l-6.5 6.5" />
      <path d="M15.5 18.5h4" />
    </svg>
  )
}
