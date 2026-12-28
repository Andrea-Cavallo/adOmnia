import { lazy, Suspense, useState } from 'react'
import { HubToolMark } from './HubToolMark'
import { ChevronDown } from 'lucide-react'

// xterm and the Code Studio stores load only when the section is opened.
const HubAgentTerminal = lazy(() => import('./HubAgentTerminal').then((module) => ({ default: module.HubAgentTerminal })))
const OPEN_KEY = 'adomnia.hub.agentOpen'

function readOpen(): boolean {
  try { return localStorage.getItem(OPEN_KEY) === '1' } catch { return false }
}

/** Collapsible agent terminal of the Hub. Collapsing hides the view; the agent keeps running. */
export function HubAgentSection({ italian }: { italian: boolean }) {
  const [open, setOpen] = useState(readOpen)
  const toggle = () => {
    setOpen(!open)
    try { localStorage.setItem(OPEN_KEY, open ? '0' : '1') } catch { /* the choice just does not persist */ }
  }
  return (
    <section className="hub-agent" aria-labelledby="hub-agent-title">
      <button type="button" className="hub-agent-head" aria-expanded={open} onClick={toggle}>
        <HubToolMark tool="agent" />
        <span className="hub-tool-copy">
          <strong id="hub-agent-title">Agent Terminal</strong>
          <small>{italian ? 'Avvia Claude Code, Codex, OpenCode, Pi, Milk e altri agenti con accesso ad adOmnia.' : 'Run Claude Code, Codex, OpenCode, Pi, Milk and other agents with access to adOmnia.'}</small>
        </span>
        <span className="hub-tool-action">{open ? (italian ? 'Riduci' : 'Collapse') : (italian ? 'Apri' : 'Open')}</span>
        <ChevronDown size={18} strokeWidth={1.5} data-open={open || undefined} />
      </button>
      {open && <Suspense fallback={<p className="hub-empty">{italian ? 'Caricamento…' : 'Loading…'}</p>}><HubAgentTerminal italian={italian} /></Suspense>}
    </section>
  )
}
