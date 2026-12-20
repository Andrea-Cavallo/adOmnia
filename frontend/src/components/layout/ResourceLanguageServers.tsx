import { useState } from 'react'
import { Square } from 'lucide-react'
import type { Snapshot, Usage } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/resources/models'
import { useUiTranslation } from '@/lib/uiI18n'

const mib = (bytes: number) => `${(bytes / 1048576).toFixed(0)} MiB`
const keyOf = (p: Usage) => `${p.sessionId}:${p.language}`

/** The running language servers of every Code Studio session, first in the panel, each with its own Stop. */
export function ResourceLanguageServers({ sample }: { sample: Snapshot | null }) {
  const tr = useUiTranslation()
  const [stopping, setStopping] = useState<Record<string, boolean>>({})
  const [error, setError] = useState('')
  const servers = (sample?.processes ?? []).filter(p => p.role === 'language-server' && p.attribution === 'managed-session' && p.sessionId && p.language)

  const stop = async (server: Usage) => {
    const key = keyOf(server)
    setError('')
    setStopping(s => ({ ...s, [key]: true }))
    try {
      // Lazy: the resource panel is on every screen, Code Studio bindings load only when needed.
      const { stopLanguageServer } = await import('@/lib/ide-servers-api')
      await stopLanguageServer(server.sessionId!, server.language!)
    } catch (e) {
      setError(`${tr('Stop')} ${server.name}: ${e instanceof Error ? e.message : String(e)}`)
    } finally {
      setStopping(s => ({ ...s, [key]: false }))
    }
  }

  return <section aria-label={tr('Language servers')} className="mb-2 rounded border border-border-1 px-2 py-1.5">
    <h4 className="mb-1 flex items-center justify-between font-medium text-text-1">
      <span>{tr('Language servers')}</span>
      <span className="font-mono text-text-4">{servers.length}</span>
    </h4>
    {servers.length === 0 && <p className="text-text-4">{tr('No language server running.')}</p>}
    {error && <p role="alert" className="text-error">{error}</p>}
    <ul>
      {servers.map(server => {
        const key = keyOf(server)
        return <li key={server.pid} className="grid grid-cols-[1fr_auto_auto_auto] items-center gap-x-3 border-t border-border-1 py-1 font-mono tabular-nums first:border-t-0">
          <span className="min-w-0" title={[server.executable, server.workspace].filter(Boolean).join('\n')}>
            <span className="text-text-1">{server.name}</span> <span className="text-text-4">#{server.pid}</span>
            {server.workspace && <span className="block truncate text-text-4">{server.workspace}</span>}
          </span>
          <span>{server.error ? '—' : mib(server.ram)}</span>
          <span>{server.cpu == null ? '—' : `${server.cpu.toFixed(1)}%`}</span>
          <button type="button" disabled={stopping[key]} onClick={() => void stop(server)} title={tr('Stop this language server: it starts again when you edit a file of its language.')} className="flex h-6 items-center gap-1 rounded border border-border-1 px-2 font-sans text-text-2 hover:border-error/60 hover:text-error disabled:opacity-50">
            <Square size={10} aria-hidden="true" /> {stopping[key] ? tr('Stopping…') : tr('Stop')}
          </button>
        </li>
      })}
    </ul>
  </section>
}
