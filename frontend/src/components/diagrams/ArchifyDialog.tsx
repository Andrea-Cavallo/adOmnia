/**
 * The Archify workbench in an in-app panel: the standalone HTML the Archify CLI produced
 * for the active Code Studio project, shown in a sandboxed iframe with the network
 * blocked until the user allows it (the same policy as Code Studio's HTML preview).
 * "Open in browser" hands the same file to the OS default browser for full screen.
 */
import { useMemo, useState } from 'react'
import { ExternalLink, Globe2, ShieldCheck, X } from 'lucide-react'
import { archifyOpenResult, type ArchifyResult } from '@/lib/archify-api'
import { archifyPreviewDocument } from '@/lib/diagrams/archifyPreview'
import { useDiagramStudio } from '@/stores/diagramStudio'

export interface ArchifyView {
  html: string
  result: ArchifyResult
  projectName: string
  sessionId: string
}

export function ArchifyDialog({ view, onClose }: { view: ArchifyView; onClose: () => void }) {
  const [network, setNetwork] = useState(false)
  const [reload, setReload] = useState(0)
  const srcDoc = useMemo(() => archifyPreviewDocument(view.html, network), [view.html, network])
  const { summary } = view.result
  const facts = [
    summary.files > 0 ? `${summary.files} files` : '',
    summary.language ? `${summary.language}${summary.adapter ? ` · ${summary.adapter}` : ''}` : '',
    `${summary.findings} findings`,
  ].filter(Boolean).join(' · ')

  return (
    <div className="diagram-dialog-backdrop" role="presentation" onPointerDown={(event) => { if (event.target === event.currentTarget) onClose() }}>
      <div className="diagram-dialog diagram-dialog--archify" role="dialog" aria-modal="true" aria-label={`Archify analysis of ${view.projectName}`}
        onKeyDown={(event) => { if (event.key === 'Escape') onClose() }}>
        <div className="diagram-archify-bar">
          <h2>Archify · {view.projectName}</h2>
          <span className="diagram-archify-facts" title={view.result.htmlPath}>{facts}</span>
          <span className="diagram-bar-spacer" />
          <button type="button" className="diagram-archify-tool" onClick={() => setNetwork((value) => !value)} aria-pressed={network}
            title={network ? 'Block the network for this panel' : 'Allow network requests for this panel'}>
            {network ? <Globe2 size={12} className="text-warning" /> : <ShieldCheck size={12} className="text-success" />}
            {network ? 'Network on' : 'Network off'}
          </button>
          <button type="button" className="diagram-archify-tool" onClick={() => setReload((value) => value + 1)} title="Reload the panel">Reload</button>
          <button type="button" className="diagram-archify-tool" title="Open the same HTML file in the system browser"
            onClick={() => void archifyOpenResult(view.sessionId).catch((cause: unknown) => {
              useDiagramStudio.setState({ notice: `Archify: ${cause instanceof Error ? cause.message : String(cause)}` })
            })}>
            <ExternalLink size={12} /> Open in browser
          </button>
          <button type="button" className="diagram-archify-tool" onClick={onClose} aria-label="Close the Archify panel" title="Close">
            <X size={13} />
          </button>
        </div>
        {view.html ? (
          <iframe
            key={`${reload}:${network}`}
            title={`Archify workbench: ${view.projectName}`}
            srcDoc={srcDoc}
            sandbox="allow-scripts allow-forms allow-modals allow-popups allow-downloads"
            className="diagram-archify-frame"
          />
        ) : (
          <p role="alert" className="diagram-archify-empty">The workbench HTML is empty. Run the analysis again.</p>
        )}
      </div>
    </div>
  )
}
