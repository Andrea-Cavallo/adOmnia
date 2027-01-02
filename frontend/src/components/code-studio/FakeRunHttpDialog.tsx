import { Globe, Send, TriangleAlert } from 'lucide-react'
import { CodeStudioAlert, CodeStudioButton, CodeStudioModal } from './CodeStudioModal'
import { requestText } from './fakeRunHttpRequest'
import type { HttpPlan } from './fakeRunHttpVerify'

/** La richiesta che sta per partire, con l'indirizzo finale. Si chiede ogni volta, prima di avviare il servizio. */
export function FakeRunHttpDialog({ plan: { http, path, base, warning }, onCancel, onConfirm }: { plan: HttpPlan; onCancel: () => void; onConfirm: () => void }) {
  return <CodeStudioModal open onClose={onCancel} title={`Send ${http.method} ${http.path} for real?`} subtitle="The request opens in its own tab. Your saved requests do not change." icon={Globe} tone="warning" size="lg" divided
    footer={<><CodeStudioButton onClick={onCancel}>Cancel</CodeStudioButton><CodeStudioButton variant="primary" icon={Send} onClick={onConfirm}>Send</CodeStudioButton></>}>
    <CodeStudioAlert tone="warning" icon={TriangleAlert}>
      <p>This sends a real request to your service. It can change data.</p>
      {!base && <p>The service is not running under the debugger: adOmnia starts it first, and its port is known only then.</p>}
      {warning && <p>{warning}</p>}
    </CodeStudioAlert>
    {/* Riceve il focus per primo: si legge e si scorre da tastiera, e Invio non fa partire nulla. */}
    <pre className="gs-surface gs-mono fake-run-source" role="region" aria-label="Request" tabIndex={0}>{`${http.method} ${base ?? 'http://localhost:<port>'}${path}`}{requestText(http) && `\n${requestText(http)}`}</pre>
  </CodeStudioModal>
}
