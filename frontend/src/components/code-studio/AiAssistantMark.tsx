/** Marchio dell'AI Assistant: una stella a quattro punte concava con un satellite, piena e nitida a 13–16 px. */
export function AiAssistantMark({ size = 14 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 16 16" fill="none" aria-hidden="true" className="shrink-0">
      <path d="M7 1.5c.42 3.36 1.9 4.84 5.25 5.25-3.36.42-4.84 1.9-5.25 5.25-.42-3.36-1.9-4.84-5.25-5.25C5.1 6.34 6.58 4.86 7 1.5Z" fill="currentColor" />
      <path d="M12.75 10c.2 1.6.9 2.3 2.5 2.5-1.6.2-2.3.9-2.5 2.5-.2-1.6-.9-2.3-2.5-2.5 1.6-.2 2.3-.9 2.5-2.5Z" fill="currentColor" opacity=".55" />
    </svg>
  )
}
