import type { ReactNode } from 'react'
import type { ConsoleParsedLine } from './codeStudioConsoleLines'

/** indent: colonne dell'intestazione del log; con Wrap le righe a capo ripartono sotto il messaggio. */
export function CodeStudioConsoleRow({ line, wrap, className, children, onNavigate, indent = 0 }: { line: ConsoleParsedLine; wrap: boolean; className: string; children: ReactNode; onNavigate?: () => void; indent?: number }) {
  const textStyle = wrap ? 'whitespace-pre-wrap [overflow-wrap:anywhere]' : 'whitespace-pre'
  return <div className={`code-studio-console-line min-h-6 [contain-intrinsic-size:auto_24px] [content-visibility:auto] border-l-2 py-px pl-3 ${line.stream === 'system' ? 'my-2 border-border-2 text-[12px]' : line.path ? 'border-current/30' : 'border-transparent'} ${textStyle} ${className}`} style={wrap && indent ? { paddingLeft: `calc(0.75rem + ${indent}ch)`, textIndent: `-${indent}ch` } : undefined}>
    {onNavigate ? <button type="button" onClick={onNavigate} title="Open source location" className="text-left underline decoration-current/40 underline-offset-4 hover:text-accent">{children}</button> : children}
  </div>
}
