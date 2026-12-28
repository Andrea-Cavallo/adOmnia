export function HubToolMark({ tool }: { tool: 'agent' | 'team' }) {
  return (
    <svg className="hub-tool-mark" viewBox="0 0 36 36" width="36" height="36" fill="none" stroke="currentColor"
      strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {tool === 'agent' ? <>
        <rect x="2.5" y="5" width="31" height="26" rx="5" />
        <path d="M3 12h30" opacity=".45" />
        <path d="M7 8.5h.1m3.4 0h.1m3.4 0h.1" />
        <path d="m9 17 5 4-5 4" strokeWidth="2.4" />
        <path d="M18 25h8" stroke="var(--hub-signal)" strokeWidth="2.5" />
      </> : <>
        <path d="M18 15v4m-6 3 6-3 6 3" />
        {[[18, 8], [9, 26], [27, 26]].map(([x, y], i) => (
          <g key={x} transform={`translate(${x} ${y})`}>
            <path d="M0-7 6.5-3.5 0 0-6.5-3.5Z" fill={i === 0 ? 'var(--hub-signal)' : 'currentColor'} stroke="none" />
            <path d="M-6.5-3.5 0-7 6.5-3.5v7L0 7l-6.5-3.5Z M-6.5-3.5 0 0l6.5-3.5M0 0v7" />
          </g>
        ))}
      </>}
    </svg>
  )
}
