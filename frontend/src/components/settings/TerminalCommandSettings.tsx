import { useState } from 'react'
import { Loader2, SquareTerminal } from 'lucide-react'
import { InstallTerminalCommand, InstallWSLCommand } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/app'
import { useUiTranslation } from '@/lib/uiI18n'
import { SettingsCard } from './SettingsLayout'

const isWindows = navigator.userAgent.includes('Windows')
const BUTTON = 'flex items-center gap-1.5 rounded border border-border-2 px-2 py-1 text-xs text-text-1 hover:bg-surface-2 disabled:opacity-50'

/** Adds the `adomnia` command for portable copies and for WSL distributions that do not see the Windows Path. */
export function TerminalCommandSettings() {
  const tu = useUiTranslation()
  const [busy, setBusy] = useState<'terminal' | 'wsl' | null>(null)
  const [result, setResult] = useState<{ ok: boolean; text: string } | null>(null)

  const run = async (kind: 'terminal' | 'wsl') => {
    setBusy(kind)
    setResult(null)
    try {
      setResult({ ok: true, text: await (kind === 'wsl' ? InstallWSLCommand() : InstallTerminalCommand()) })
    } catch (error) {
      setResult({ ok: false, text: error instanceof Error ? error.message : String(error) })
    } finally {
      setBusy(null)
    }
  }

  return (
    <SettingsCard>
      <div className="flex flex-wrap items-center justify-between gap-3 px-2 py-3">
        <div className="flex min-w-0 items-start gap-2">
          <SquareTerminal size={14} className="mt-0.5 shrink-0 text-text-3" />
          <div>
            <div className="text-xs text-text-1">{tu('Terminal command')}</div>
            <div className="mt-0.5 text-[12px] leading-relaxed text-text-3">{tu('Type adomnia in a terminal to open a folder or a file, or to run a collection. The Windows installer already adds it.')}</div>
          </div>
        </div>
        <div className="flex gap-2">
          <button type="button" className={BUTTON} disabled={busy !== null} onClick={() => void run('terminal')}>
            {busy === 'terminal' && <Loader2 size={12} className="animate-spin" />}{tu('Add to terminals')}
          </button>
          {isWindows && (
            <button type="button" className={BUTTON} disabled={busy !== null} onClick={() => void run('wsl')}>
              {busy === 'wsl' && <Loader2 size={12} className="animate-spin" />}{tu('Add to WSL')}
            </button>
          )}
        </div>
      </div>
      {result && (
        <div role="status" className={`whitespace-pre-line px-2 pb-3 text-[12px] ${result.ok ? 'text-text-2' : 'text-status-err'}`}>{result.text}</div>
      )}
    </SettingsCard>
  )
}
