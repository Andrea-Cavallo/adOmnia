import { Globe, Send, TriangleAlert } from 'lucide-react'
import { CORRELATION_HEADER } from '@/lib/devsession-api'
import { useDevSessionStore } from '@/stores/devSession'
import { CodeStudioAlert, CodeStudioButton, CodeStudioModal } from './CodeStudioModal'
import { requestText } from './fakeRunHttpRequest'
import type { HttpPlan } from './fakeRunHttpVerify'

const serviceName = (service: HttpPlan['service']) =>
  service ? `${service.service}${service.title && service.title !== service.service ? ` (${service.title})` : ''}` : 'the one started by the active Debug configuration'

/** La richiesta che sta per partire, con l'indirizzo finale. Si chiede ogni volta, prima di avviare il servizio. */
export function FakeRunHttpDialog({ plan: { sent, service, base, warnings }, onCancel, onConfirm }: { plan: HttpPlan; onCancel: () => void; onConfirm: () => void }) {
  const tracking = useDevSessionStore((state) => state.prefs.correlationHeader)
  // Uno già scritto nella richiesta resta com'è.
  const added = tracking ? [CORRELATION_HEADER, 'traceparent'].filter((name) => !Object.keys(sent.headers).some((written) => written.trim().toLowerCase() === name.toLowerCase())) : []
  return <CodeStudioModal open onClose={onCancel} title={`Send ${sent.method} ${sent.path} for real?`} subtitle="The request opens in its own tab. Your saved requests do not change." icon={Globe} tone="warning" size="lg" divided
    footer={<><CodeStudioButton onClick={onCancel}>Cancel</CodeStudioButton><CodeStudioButton variant="primary" icon={Send} onClick={onConfirm}>Send</CodeStudioButton></>}>
    <CodeStudioAlert tone="warning" icon={TriangleAlert}>
      <p>This sends a real request to your service. It can change data.</p>
      {!base && service?.kind === 'debug' && <p>The service has not opened its port yet: adOmnia waits for it.</p>}
      {!base && service?.kind !== 'debug' && <p>The service is not running under the debugger: adOmnia starts it first, and its port is known only then.</p>}
      {warnings.map((warning) => <p key={warning}>{warning}</p>)}
    </CodeStudioAlert>
    <p className="cs-card-line">Service: {serviceName(service)}{added.length > 0 && `. adOmnia adds ${added.join(' and ')} to follow the request.`}</p>
    {/* Riceve il focus per primo: si legge e si scorre da tastiera, e Invio non fa partire nulla. */}
    <pre className="gs-surface gs-mono fake-run-source" role="region" aria-label="Request" tabIndex={0}>{`${sent.method} ${base ?? 'http://localhost:<port>'}${sent.path}`}{requestText(sent) && `\n${requestText(sent)}`}</pre>
  </CodeStudioModal>
}
