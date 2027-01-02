import { FlaskConical, Play, TriangleAlert } from 'lucide-react'
import type { GoIDEVerifyPreview } from '@/lib/code-studio-debug-api'
import { CodeStudioAlert, CodeStudioButton, CodeStudioModal } from './CodeStudioModal'

/** Il test che sta per partire, per intero. Si chiede ogni volta. */
export function FakeRunVerifyDialog({ name, preview, onCancel, onConfirm }: { name: string; preview: GoIDEVerifyPreview; onCancel: () => void; onConfirm: () => void }) {
  return <CodeStudioModal open onClose={onCancel} title={`Run ${name} for real?`} subtitle="The test uses the values of the simulation. adOmnia adds no file to your project." icon={FlaskConical} tone="warning" size="lg" divided
    footer={<><CodeStudioButton onClick={onCancel}>Cancel</CodeStudioButton><CodeStudioButton variant="primary" icon={Play} onClick={onConfirm}>Run</CodeStudioButton></>}>
    <CodeStudioAlert tone="warning" icon={TriangleAlert}>
      <p>This runs your code. It can touch databases, files or the network.</p>
      {preview.hasTestMain && <p>This package has a TestMain: it runs too.</p>}
    </CodeStudioAlert>
    {/* Riceve il focus per primo: si legge e si scorre da tastiera, e Invio non fa partire nulla. */}
    <pre className="gs-surface gs-mono fake-run-source" role="region" aria-label="Generated test" tabIndex={0}>{preview.source}</pre>
  </CodeStudioModal>
}
