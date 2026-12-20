import { NothingStudioHeader } from '@/components/ui/NothingStudioHeader'
import './powerTools.css'
import { useEntityHandoff } from '@/lib/entities/dispatch'
import { useState, useMemo } from 'react'
import { useEffect } from 'react'
import {
  ChevronRight,
  Link as LinkIcon,
  Search,
  X,
  Zap,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { useServerPort, serverUrl, sidecarFetch } from '@/lib/useServerPort'
import { downloadText, readFileSmart } from '@/lib/fileUtils'
import { FolderDiffTool } from '@/components/utils/FolderDiffTool'
import { RegexTester } from '@/components/utils/RegexTester'
import { HmacTool } from '@/components/utils/HmacTool'
import { Base64Tool, HashTool, JwtTool, PasswordTool, UuidTool } from '@/components/utils/SimpleTools'
import { DockerGenerator } from '@/components/utils/DockerGenerator'
import { DockerLabPanel } from '@/components/dockerlab/DockerLabPanel'
import { HarViewerPanel } from '@/components/har/HarViewerPanel'
import { ObservabilityPanel } from '@/components/observe'
import { SecretScannerPanel } from '@/components/secretscanner'
import { XmlToolsPanel } from '@/components/utils/XmlToolsPanel'
import { useAppStore } from '@/stores/app'
import { CATEGORIES, TOOL_DETAILS } from '@/components/utils/toolRegistry'
import {
  bytesToHex,
  fakeEmail,
  fakeIP,
  fakeName,
  fakePhone,
  fakeWords,
  formatTimestamp,
  jsonToYaml,
  parseQuery,
  uuidv4,
  yamlToJson,
} from './utilsCore'

import { ClassInspectTool } from './ClassInspectTool'
import { HttpStatusTool } from './HttpStatusTool'
import { JsonDiffTool } from './JsonDiffTool'
import { JsonGraphView } from './JsonGraphView'
import { PemInspectTool } from './PemInspectTool'
import { YamlValidatorTool } from './YamlValidatorTool'
import { classInspect } from './classInspect'
import { buildJsonDiff } from './jsonDiff'
import { jksInspect, pemInspectPure } from './pemInspect'
import { buildXmlDiff } from './xmlDiff'
import { yamlValidateResult, type YamlFileResult } from './yamlValidate'

const copy = (s: string) => navigator.clipboard.writeText(s).catch(() => {})

// Kept in this panel: CodeQL treats DOMParser.parseFromString as an XSS sink, and the
// original Power Tools XML helper already lived here before the file split.
function xmlFormat(xml: string): string {
  try {
    const parser = new DOMParser()
    const doc = parser.parseFromString(xml, 'text/xml')
    const error = doc.querySelector('parsererror')
    if (error || !doc.documentElement || doc.documentElement.tagName === 'parsererror') return `XML Error: ${error?.textContent || 'Invalid XML'}`
    const serializer = new XMLSerializer()
    let result = serializer.serializeToString(doc)
    // Basic indent
    const tabs = (n: number) => '  '.repeat(n)
    let indent = 0
    result = result.replace(/(<\/?[^<>]+>)/g, (m) => {
      if (m.startsWith('</')) indent = Math.max(0, indent - 1)
      const out = tabs(indent) + m
      if (!m.startsWith('</') && !m.endsWith('/>') && !m.startsWith('<?')) indent++
      return out + '\n'
    })
    return result.trim()
  } catch {
    return 'Failed to format XML'
  }
}

function xmlValidate(xml: string): string {
  try {
    const parser = new DOMParser()
    const doc = parser.parseFromString(xml, 'text/xml')
    const error = doc.querySelector('parsererror')
    if (error || !doc.documentElement || doc.documentElement.tagName === 'parsererror') return `Invalid XML: ${error?.textContent || 'Invalid XML'}`
    return 'Valid XML'
  } catch {
    return 'Failed to parse XML'
  }
}


export function UtilsPanel({ initialTool = 'base64' }: { initialTool?: string }) {
  const port = useServerPort()
  const pendingFileImport = useAppStore((state) => state.pendingFileImport)
  const [activeTool, setActiveTool] = useState(initialTool)
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({})

  // Command-palette deep links select a tool via this event (see commandPalette.ts).
  useEffect(() => {
    const handler = (e: Event) => {
      const detail = (e as CustomEvent).detail as { tool?: string; handled?: boolean }
      if (detail?.tool && CATEGORIES.some((cat) => cat.tools.some((t) => t.id === detail.tool))) {
        setActiveTool(detail.tool)
        detail.handled = true
      }
    }
    document.addEventListener('adomnia:powertools-tool', handler)
    return () => document.removeEventListener('adomnia:powertools-tool', handler)
  }, [])
  const [toolSearch, setToolSearch] = useState('')
  const [lastToolRun, setLastToolRun] = useState('')

  // Tool state
  const [uuids, setUuids] = useState<string[]>([uuidv4()])
  const [uuidCount, setUuidCount] = useState(1)
  const [b64Input, setB64Input] = useState('adomnia:local-first-api-toolbox')
  const [b64Output, setB64Output] = useState('')
  const [urlInput, setUrlInput] = useState('https://api.local/v1/payments?status=paid&limit=20')
  const [urlOutput, setUrlOutput] = useState('')
  const [jyInput, setJyInput] = useState('{\n  "service": "payments",\n  "enabled": true,\n  "retries": 3\n}')
  const [jyOutput, setJyOutput] = useState('')
  const [hashInput, setHashInput] = useState('{"orderId":"ord_1001","amount":4990,"currency":"EUR"}')
  const [hashOutput, setHashOutput] = useState('')
  const [hashAlgo, setHashAlgo] = useState('SHA-256')
  const [jwtInput, setJwtInput] = useState('eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJkZW1vLXVzZXIiLCJzY29wZSI6ImFkbWluOnJlYWQiLCJleHAiOjQxMDI0NDQ4MDB9.signature')
  const [jwtOutput, setJwtOutput] = useState<object | null>(null)
  const [tsInput, setTsInput] = useState('1715774400')
  const [tsOutput, setTsOutput] = useState<ReturnType<typeof formatTimestamp> | null>(null)
  const [fakeCount, setFakeCount] = useState(5)
  const [fakeType, setFakeType] = useState('name')
  const [fakeOutput, setFakeOutput] = useState('')
  const [queryInput, setQueryInput] = useState('https://api.local/v1/payments?status=paid&limit=20&tenant=demo')
  const [queryOutput, setQueryOutput] = useState('')
  const [diffMode, setDiffMode] = useState<'json' | 'xml'>('json')
  const [jsonPatch, setJsonPatch] = useState('')
  const [diffLeft, setDiffLeft] = useState('{\n  "id": "pay_1001",\n  "status": "pending",\n  "amount": 4990,\n  "customer": {\n    "id": "cus_42",\n    "tier": "standard"\n  },\n  "metadata": {\n    "source": "checkout"\n  }\n}')
  const [diffRight, setDiffRight] = useState('{\n  "id": "pay_1001",\n  "status": "succeeded",\n  "amount": 4990,\n  "customer": {\n    "id": "cus_42",\n    "tier": "enterprise"\n  },\n  "metadata": {\n    "source": "checkout",\n    "traceId": "trc_9f31"\n  }\n}')
  const [xmlDiffLeft, setXmlDiffLeft] = useState('<Payment id="pay_1001">\n  <Status>pending</Status>\n  <Amount currency="EUR">4990</Amount>\n  <Customer id="cus_42" tier="standard" />\n</Payment>')
  const [xmlDiffRight, setXmlDiffRight] = useState('<Payment id="pay_1001">\n  <Status>succeeded</Status>\n  <Amount currency="EUR">4990</Amount>\n  <Customer id="cus_42" tier="enterprise" />\n  <Trace id="trc_9f31" />\n</Payment>')
  const [graphInput, setGraphInput] = useState('{"payment":{"id":"pay_1001","events":[{"type":"created"},{"type":"captured"}],"risk":{"score":12,"review":false}}}')
  const [xmlInput, setXmlInput] = useState('<Envelope><Body><GetPayment id="pay_1001"/></Body></Envelope>')
  const [xmlOutput, setXmlOutput] = useState('')
  const [xmlValidOutput, setXmlValidOutput] = useState('')
  const [yamlValInput, setYamlValInput] = useState('service: payments\nport: 8080\nfeatures:\n  refunds: true\n  webhooks: true')
  const [yamlValOutput, setYamlValOutput] = useState('')
  const [yamlFileResults, setYamlFileResults] = useState<YamlFileResult[]>([])
  const [pemInput, setPemInput] = useState('-----BEGIN CERTIFICATE-----\nMIIBszCCAVmgAwIBAgIUadOmniaDemoCertificateOnly\n-----END CERTIFICATE-----')
  const [pemOutput, setPemOutput] = useState('')
  const [pemFileName, setPemFileName] = useState('')
  const [jksPassword, setJksPassword] = useState('changeit')
  const [jksAlias, setJksAlias] = useState('')
  const [jksSplit, setJksSplit] = useState<{ certPem: string; keyPem: string; warning?: string } | null>(null)
  const [classInput, setClassInput] = useState('')
  const [classOutput, setClassOutput] = useState('')
  const [classFileName, setClassFileName] = useState('')
  const [classViewMode, setClassViewMode] = useState<'skeleton' | 'details'>('skeleton')
  const [httpFilter, setHttpFilter] = useState('')

  // Network tools
  const [dnsHost, setDnsHost] = useState('example.com')
  const [dnsType, setDnsType] = useState('A')
  const [dnsOutput, setDnsOutput] = useState('')
  const [scanHost, setScanHost] = useState('localhost')
  const [scanPorts, setScanPorts] = useState('80,443,8080')
  const [scanOutput, setScanOutput] = useState('')
  const [corsUrl, setCorsUrl] = useState('http://localhost:8080/api/health')
  const [corsOrigin, setCorsOrigin] = useState('https://your-domain.com')
  const [corsMethod, setCorsMethod] = useState('GET')
  const [corsOutput, setCorsOutput] = useState('')

  const fetchApi = async (path: string, body?: object) => {
    const url = serverUrl(port, path)
    if (!url) return null
    try {
      const res = await sidecarFetch(url, {
        method: body ? 'POST' : 'GET',
        headers: body ? { 'Content-Type': 'application/json' } : undefined,
        body: body ? JSON.stringify(body) : undefined,
      })
      return res.json()
    } catch {
      return null
    }
  }

  const inspectPem = async (pemText: string) => {
    const url = serverUrl(port, '/cert/inspect')
    if (!url) return pemInspectPure(pemText)
    try {
      const res = await sidecarFetch(url, { method: 'POST', headers: { 'Content-Type': 'text/plain' }, body: pemText })
      const text = await res.text()
      if (!res.ok) throw new Error(text || res.statusText)
      return JSON.stringify(JSON.parse(text), null, 2)
    } catch {
      return pemInspectPure(pemText)
    }
  }

  const handlePemFile = async (file: File) => {
    const { text, bytes } = await readFileSmart(file)
    setPemFileName(file.name)
    const pemText = text.includes('-----BEGIN ') ? text : bytesToHex(bytes)
    setPemInput(pemText)
    setJksSplit(null)

    // Show initial JKS info synchronously; for PEM/cert files call backend
    if (!text.includes('-----BEGIN ')) {
      setPemOutput(jksInspect(bytes, file.name))
    } else {
      setPemOutput('Inspecting…')
      const out = await inspectPem(pemText)
      setPemOutput(out)
    }
    if (file.name.toLowerCase().endsWith('.jks')) {
      const url = serverUrl(port, '/cert/jks-split')
      if (!url) {
        setPemOutput((current) => `${current}\n\nJKS split: backend not ready`)
        return
      }
      const form = new FormData()
      form.append('jks', file)
      form.append('password', jksPassword)
      form.append('alias', jksAlias)
      try {
        const res = await sidecarFetch(url, { method: 'POST', body: form })
        const textOut = await res.text()
        if (!res.ok) {
          setPemOutput((current) => `${current}\n\nJKS split failed: ${textOut}`)
          return
        }
        const data = JSON.parse(textOut) as { certPem: string; keyPem: string; warning?: string }
        setJksSplit(data)
        setPemOutput((current) => `${current}\n\nJKS split ready: certificate PEM and private key PEM extracted locally.`)
      } catch (e) {
        setPemOutput((current) => `${current}\n\nJKS split failed: ${e instanceof Error ? e.message : String(e)}`)
      }
    }
  }

  const handleClassFile = async (file: File) => {
    const { bytes } = await readFileSmart(file)
    const hex = bytesToHex(bytes)
    setClassFileName(file.name)
    setClassInput(hex)
    setClassOutput(classInspect(hex, classViewMode))
  }

  useEntityHandoff('powertools', (_ref, intent, payload) => {
    if (intent !== 'inspect' && intent !== 'keystore') return false
    setActiveTool('pem'); setPemFileName(String(payload.name ?? '')); setJksSplit(null)
    if (intent === 'keystore') {
      try {
        const encoded = String(payload.base64 ?? '')
        if (encoded.length > 12 * 1024 * 1024) throw new Error('Keystore exceeds 8 MiB')
        const bytes = Uint8Array.from(atob(encoded), ch => ch.charCodeAt(0))
        void handlePemFile(new File([bytes], String(payload.name ?? 'keystore.p12')))
      } catch (error) { setPemOutput(String(error)) }
    } else {
      const text = String(payload.text ?? '')
      setPemInput(text); setPemOutput('Inspecting…'); void inspectPem(text).then(setPemOutput)
    }
    return true
  })

  // PEM aperti da Code Studio (tasto destro → Open in Power Tools): tool PEM già caricato e ispezionato.
  useEffect(() => {
    const routed = useAppStore.getState().consumeFileImport('pem')
    if (routed?.kind !== 'pem') return
    setActiveTool('pem')
    setPemFileName(routed.name)
    setPemInput(routed.text)
    setJksSplit(null)
    setPemOutput('Inspecting…')
    void inspectPem(routed.text).then(setPemOutput)
  }, [pendingFileImport]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    const routed = useAppStore.getState().consumeFileImport('class')
    if (routed?.kind !== 'class') return
    const hex = bytesToHex(routed.bytes)
    setActiveTool('class')
    setClassFileName(routed.name)
    setClassInput(hex)
    setClassOutput(classInspect(hex, classViewMode))
  }, [pendingFileImport])

  const handleYamlFiles = async (files: File[]) => {
    const results: YamlFileResult[] = []
    const chunks: string[] = []
    for (const file of files) {
      const { text } = await readFileSmart(file)
      const result = yamlValidateResult(text)
      results.push({ name: file.name, ok: result.ok, message: result.message })
      chunks.push(`# ${file.name}\n${text}`)
    }
    setYamlFileResults(results)
    setYamlValInput(chunks.join('\n\n---\n\n'))
    const failed = results.filter((result) => !result.ok)
    setYamlValOutput(failed.length === 0
      ? `Valid YAML: ${results.length} file${results.length === 1 ? '' : 's'} checked with no errors`
      : `Invalid YAML: ${failed.length} of ${results.length} file${results.length === 1 ? '' : 's'} failed`
    )
  }

  const generateFake = (type: string, count: number) => {
    const results: string[] = []
    for (let i = 0; i < count; i++) {
      switch (type) {
        case 'name': results.push(fakeName()); break
        case 'email': results.push(fakeEmail()); break
        case 'phone': results.push(fakePhone()); break
        case 'ip': results.push(fakeIP()); break
        case 'words': results.push(fakeWords(5)); break
      }
    }
    return results.join('\n')
  }

  const toggleCat = (label: string) => {
    setCollapsed((c) => ({ ...c, [label]: !c[label] }))
  }

  const allTools = CATEGORIES.flatMap((cat) =>
    cat.tools.map((tool) => ({
      ...tool,
      ...TOOL_DETAILS[tool.id],
      category: cat.label,
    }))
  )
  const activeMeta = allTools.find((tool) => tool.id === activeTool) ?? allTools[0]
  const totalTools = allTools.length
  const pinnedToolIds = ['base64', 'jwt', 'regex', 'uuid', 'timestamp']
  const filteredCategories = useMemo(() => {
    const query = toolSearch.trim().toLowerCase()
    if (!query) return CATEGORIES
    return CATEGORIES.map((cat) => ({
      ...cat,
      tools: cat.tools.filter((tool) => {
        const details = TOOL_DETAILS[tool.id]
        return tool.label.toLowerCase().includes(query)
          || tool.id.toLowerCase().includes(query)
          || cat.label.toLowerCase().includes(query)
          || details?.desc?.toLowerCase().includes(query)
      }),
    })).filter((cat) => cat.tools.length > 0)
  }, [toolSearch])
  const b64InputChars = b64Input.length
  const b64OutputChars = b64Output.length
  const b64Ratio = b64InputChars > 0 && b64OutputChars > 0 ? (b64OutputChars / b64InputChars).toFixed(2) : '-'
  const liveDiff = useMemo(
    () => diffMode === 'json' ? buildJsonDiff(diffLeft, diffRight) : buildXmlDiff(xmlDiffLeft, xmlDiffRight),
    [diffLeft, diffRight, diffMode, xmlDiffLeft, xmlDiffRight],
  )

  const selectTool = (toolId: string) => {
    setActiveTool(toolId)
  }

  const runBase64 = (mode: 'encode' | 'decode') => {
    try {
      setB64Output(mode === 'encode'
        ? btoa(unescape(encodeURIComponent(b64Input)))
        : decodeURIComponent(escape(atob(b64Input)))
      )
      setLastToolRun('just now')
    } catch {
      setB64Output(mode === 'encode' ? 'Invalid input' : 'Invalid base64')
      setLastToolRun('just now')
    }
  }

  const renderTool = () => {
    switch (activeTool) {
      case 'xmlstudio':
        return <div className="min-h-0 flex-1 overflow-hidden"><XmlToolsPanel /></div>

      case 'harviewer':
        return <div className="min-h-0 flex-1 overflow-hidden"><HarViewerPanel /></div>

      case 'observability':
        return <div className="min-h-0 flex-1 overflow-hidden"><ObservabilityPanel /></div>

      case 'secretscanner':
        return <div className="min-h-0 flex-1 overflow-hidden"><SecretScannerPanel /></div>

      case 'dockerlab':
        return <div className="min-h-0 flex-1 overflow-hidden"><DockerLabPanel /></div>

      // ---- Encoding ----
      case 'base64':
        return (
          <Base64Tool
            input={b64Input}
            output={b64Output}
            onInput={setB64Input}
            onOutput={setB64Output}
            onRun={runBase64}
          />
        )

      case 'url':
        return (
          <div className="flex flex-col gap-3">
            <textarea value={urlInput} onChange={(e) => setUrlInput(e.target.value)} placeholder="Enter URL or URL-encoded string..." rows={3} className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none" />
            <div className="flex gap-2">
              <button onClick={() => { try { setUrlOutput(encodeURIComponent(urlInput)) } catch { setUrlOutput('Encode error') } }} className="px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Encode</button>
              <button onClick={() => { try { setUrlOutput(decodeURIComponent(urlInput)) } catch { setUrlOutput('Decode error') } }} className="px-3 py-1.5 bg-surface-2 text-text-2 border border-border-2 rounded text-xs">Decode</button>
            </div>
            {urlOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono break-all">{urlOutput}</pre>}
          </div>
        )

      case 'jsonyaml':
        return (
          <div className="flex flex-col gap-3">
            <textarea value={jyInput} onChange={(e) => setJyInput(e.target.value)} placeholder="Paste JSON or YAML..." rows={6} className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none" />
            <div className="flex gap-2">
              <button onClick={() => { try { setJyOutput(jsonToYaml(JSON.parse(jyInput))) } catch { setJyOutput('Invalid JSON') } }} className="px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">{'JSON -> YAML'}</button>
              <button onClick={() => setJyOutput(yamlToJson(jyInput))} className="px-3 py-1.5 bg-surface-2 text-text-2 border border-border-2 rounded text-xs">{'YAML -> JSON'}</button>
            </div>
            {jyOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap max-h-64 overflow-auto">{jyOutput}</pre>}
          </div>
        )

      // ---- Crypto & Auth ----
      case 'hash':
        return (
          <HashTool
            input={hashInput}
            output={hashOutput}
            algo={hashAlgo}
            onInput={setHashInput}
            onOutput={setHashOutput}
            onAlgo={setHashAlgo}
          />
        )

      case 'hmac':
        return <HmacTool />

      case 'jwt':
        return (
          <JwtTool
            input={jwtInput}
            output={jwtOutput}
            onInput={setJwtInput}
            onOutput={setJwtOutput}
          />
        )

      case 'password':
        return <PasswordTool />

      case 'uuid':
        return (
          <UuidTool
            ids={uuids}
            count={uuidCount}
            onIds={setUuids}
            onCount={setUuidCount}
          />
        )

      // ---- Network ----
      case 'curlimp':
        return (
          <div className="flex flex-col gap-3">
            <p className="text-xs text-text-3">Use the cURL import button in the Composer URL bar (the <span className="text-accent">{"< >"}</span> icon).</p>
          </div>
        )

      case 'cors':
        return (
          <div className="flex flex-col gap-3">
            <input value={corsUrl} onChange={(e) => setCorsUrl(e.target.value)}               placeholder="https://api.your-domain.com/test" className="h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none" />
            <div className="flex gap-2">
              <input value={corsOrigin} onChange={(e) => setCorsOrigin(e.target.value)} placeholder="Origin" className="flex-1 h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 focus:border-accent outline-none" />
              <select value={corsMethod} onChange={(e) => setCorsMethod(e.target.value)} className="h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 outline-none">
                {['GET', 'QUERY', 'POST', 'PUT', 'DELETE', 'OPTIONS'].map((m) => <option key={m}>{m}</option>)}
              </select>
            </div>
            <button onClick={() => fetchApi('/cors', { url: corsUrl, origin: corsOrigin, method: corsMethod }).then((d) => setCorsOutput(d ? JSON.stringify(d, null, 2) : 'Error'))} className="self-start px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Test CORS</button>
            {corsOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap">{corsOutput}</pre>}
          </div>
        )

      case 'dns':
        return (
          <div className="flex flex-col gap-3">
            <div className="flex gap-2">
              <input value={dnsHost} onChange={(e) => setDnsHost(e.target.value)}               placeholder="your-domain.com" className="flex-1 h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none" />
              <select value={dnsType} onChange={(e) => setDnsType(e.target.value)} className="h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 outline-none">
                {['A', 'AAAA', 'CNAME', 'MX', 'NS', 'TXT', 'SOA'].map((t) => <option key={t}>{t}</option>)}
              </select>
            </div>
            <button onClick={() => fetchApi('/dns/lookup', { host: dnsHost, type: dnsType }).then((d) => setDnsOutput(d ? JSON.stringify(d, null, 2) : 'Error'))} className="self-start px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Lookup</button>
            {dnsOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap">{dnsOutput}</pre>}
          </div>
        )

      case 'portscan':
        return (
          <div className="flex flex-col gap-3">
            <div className="flex gap-2">
              <input value={scanHost} onChange={(e) => setScanHost(e.target.value)}               placeholder="your-domain.local" className="flex-1 h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none" />
              <input value={scanPorts} onChange={(e) => setScanPorts(e.target.value)} placeholder="80,443,8080" className="w-40 h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none" />
            </div>
            <button onClick={() => fetchApi('/portscan', { host: scanHost, ports: scanPorts.split(',').map(Number) }).then((d) => setScanOutput(d ? JSON.stringify(d, null, 2) : 'Error'))} className="self-start px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Scan</button>
            {scanOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap">{scanOutput}</pre>}
          </div>
        )

      // ---- Data & Time ----
      case 'timestamp':
        return (
          <div className="flex flex-col gap-3">
            <div className="flex gap-2">
              <input value={tsInput} onChange={(e) => setTsInput(e.target.value)} placeholder="Unix timestamp or ISO date" className="flex-1 h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none" />
              <button onClick={() => {
                const ts = Number(tsInput)
                setTsOutput(formatTimestamp(Number.isNaN(ts) ? Date.parse(tsInput) : ts * 1000))
              }} className="px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Convert</button>
              <button onClick={() => { setTsInput(String(Math.floor(Date.now() / 1000))); setTsOutput(formatTimestamp(Date.now())) }} className="px-3 py-1.5 bg-surface-2 text-text-2 border border-border-2 rounded text-xs">Now</button>
            </div>
            {tsOutput && (
              <div className="flex flex-col gap-1 text-xs font-mono bg-surface-1 border border-border-1 rounded px-3 py-2">
                <p><span className="text-text-4">Unix:  </span><span className="text-text-1">{tsOutput.unix}</span></p>
                <p><span className="text-text-4">UTC:   </span><span className="text-text-1">{tsOutput.utc}</span></p>
                <p><span className="text-text-4">Local: </span><span className="text-text-1">{tsOutput.local}</span></p>
                <p><span className="text-text-4">ISO:   </span><span className="text-text-1">{tsOutput.iso}</span></p>
              </div>
            )}
          </div>
        )

      case 'fake':
        return (
          <div className="flex flex-col gap-3">
            <div className="flex items-center gap-2">
              <select value={fakeType} onChange={(e) => setFakeType(e.target.value)} className="h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 outline-none">
                <option value="name">Names</option>
                <option value="email">Emails</option>
                <option value="phone">Phone Numbers</option>
                <option value="ip">IP Addresses</option>
                <option value="words">Lorem Ipsum</option>
              </select>
              <label className="flex items-center gap-1.5 text-xs text-text-3">
                Count <input type="number" value={fakeCount} min={1} max={100} onChange={(e) => setFakeCount(Number(e.target.value))} className="w-14 h-7 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 outline-none" />
              </label>
              <button onClick={() => setFakeOutput(generateFake(fakeType, fakeCount))} className="px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Generate</button>
            </div>
            {fakeOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap">{fakeOutput}</pre>}
          </div>
        )

      case 'query':
        return (
          <div className="flex flex-col gap-3">
            <textarea value={queryInput} onChange={(e) => setQueryInput(e.target.value)} placeholder="?key1=val1&key2=val2 or full URL" rows={3} className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none" />
            <div className="flex gap-2">
              <button onClick={() => setQueryOutput(JSON.stringify(parseQuery(queryInput), null, 2))} className="px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Parse</button>
            </div>
            {queryOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap">{queryOutput}</pre>}
          </div>
        )

      case 'jsondiff':
        return (
          <JsonDiffTool
            mode={diffMode}
            left={diffLeft}
            right={diffRight}
            xmlLeft={xmlDiffLeft}
            xmlRight={xmlDiffRight}
            liveDiff={liveDiff}
            jsonPatch={jsonPatch}
            onMode={setDiffMode}
            onLeft={setDiffLeft}
            onRight={setDiffRight}
            onXmlLeft={setXmlDiffLeft}
            onXmlRight={setXmlDiffRight}
            onJsonPatch={setJsonPatch}
            fetchApi={fetchApi}
          />
        )

      case 'jsongraph':
        return (
          <div className="flex flex-col gap-3">
            <textarea value={graphInput} onChange={(e) => setGraphInput(e.target.value)} placeholder='{"key": "value"}' rows={4} className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none" />
            <div className="bg-surface-1 border border-border-1 rounded p-3">
              <JsonGraphView json={graphInput} />
            </div>
          </div>
        )

      case 'xml':
        return (
          <div className="flex flex-col gap-3">
            <textarea value={xmlInput} onChange={(e) => setXmlInput(e.target.value)} placeholder="Paste XML..." rows={5} className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none" />
            <div className="flex gap-2">
              <button onClick={() => setXmlOutput(xmlFormat(xmlInput))} className="px-3 py-1.5 bg-accent text-white rounded text-xs font-medium">Format</button>
              <button onClick={() => setXmlValidOutput(xmlValidate(xmlInput))} className="px-3 py-1.5 bg-surface-2 text-text-2 border border-border-2 rounded text-xs">Validate</button>
            </div>
            {xmlValidOutput && <p className={cn('text-xs', xmlValidOutput.startsWith('Valid') ? 'text-success' : 'text-error')}>{xmlValidOutput}</p>}
            {xmlOutput && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap overflow-auto max-h-64">{xmlOutput}</pre>}
          </div>
        )

      // ---- Validation ----
      case 'regex':
        return <RegexTester />

      case 'yamlval':
        return (
          <YamlValidatorTool
            input={yamlValInput}
            output={yamlValOutput}
            fileResults={yamlFileResults}
            onInput={setYamlValInput}
            onOutput={setYamlValOutput}
            onFileResults={setYamlFileResults}
            onFiles={(files) => void handleYamlFiles(files)}
          />
        )

      case 'httpstatus':
        return <HttpStatusTool filter={httpFilter} onFilter={setHttpFilter} />

      case 'pem':
        return (
          <PemInspectTool
            port={port}
            password={jksPassword}
            alias={jksAlias}
            fileName={pemFileName}
            input={pemInput}
            output={pemOutput}
            jksSplit={jksSplit}
            onPassword={setJksPassword}
            onAlias={setJksAlias}
            onFileName={setPemFileName}
            onInput={setPemInput}
            onOutput={setPemOutput}
            onFile={(file) => void handlePemFile(file)}
            onInspect={inspectPem}
          />
        )

      case 'class':
        return (
          <ClassInspectTool
            input={classInput}
            output={classOutput}
            fileName={classFileName}
            viewMode={classViewMode}
            onInput={setClassInput}
            onOutput={setClassOutput}
            onFileName={setClassFileName}
            onViewMode={setClassViewMode}
            onFile={(file) => void handleClassFile(file)}
          />
        )

      // ---- Infrastructure ----
      case 'grpcclient':
        return (
          <div className="flex flex-col gap-2 p-3">
            <p className="text-xs text-text-3">gRPC client is available as a dedicated panel. Switch to the <span className="text-accent">gRPC</span> rail item.</p>
          </div>
        )

      case 'docker':
        return <DockerGenerator />

      case 'folderdiff':
        return <FolderDiffTool />

      // ---- Playground ----
      case 'easter':
        return (
          <div className="flex flex-col items-center justify-center py-12 gap-4">
            <p className="text-3xl">AO</p>
            <p className="text-xs text-text-3 font-mono tracking-wider">ADOMNIA PARATUS.</p>
            <p className="text-[10px] text-text-4">You found the easter egg. Nothing to see here... yet.</p>
          </div>
        )

      default:
        return <p className="text-xs text-text-4 p-4">Select a tool from the sidebar.</p>
    }
  }

  return (
    <div className="nothing-studio power-tools-studio">
      <NothingStudioHeader title="Power Tools" section="Studio / Utilities" detail="Encode, inspect and transform" count={`${totalTools} tools`} />
      <div className="power-tools-layout">
        <nav className="power-tools-nav" aria-label="Power tools">
          <div className="power-tools-search">
            <Search size={15} aria-hidden="true" />
            <input value={toolSearch} onChange={event => setToolSearch(event.target.value)} placeholder="Find a tool…" aria-label="Search power tools" />
            {toolSearch && <button type="button" aria-label="Clear tool search" onClick={() => setToolSearch('')}><X size={13} /></button>}
          </div>
          <div className="power-tools-quick">
            <p className="nothing-studio-label">Quick access</p>
            <div>{pinnedToolIds.map(id => {
              const tool = allTools.find(item => item.id === id)
              return tool && <button type="button" key={id} aria-pressed={activeTool === id} onClick={() => selectTool(id)}>{tool.label}</button>
            })}</div>
          </div>
          <div className="power-tools-categories">
            {filteredCategories.length === 0 && <p className="power-tools-no-results">No tools match “{toolSearch}”.</p>}
            {filteredCategories.map(cat => <section key={cat.label}>
              <button type="button" className="power-tools-category" aria-expanded={!!toolSearch || !collapsed[cat.label]} onClick={() => toggleCat(cat.label)}>
                <ChevronRight size={12} className={toolSearch || !collapsed[cat.label] ? 'rotate-90' : ''} aria-hidden="true" />
                <span>{cat.label}</span><small>{String(cat.tools.length).padStart(2, '0')}</small>
              </button>
              {(toolSearch || !collapsed[cat.label]) && <div className="power-tools-items">{cat.tools.map(tool => <button type="button" key={tool.id} aria-current={activeTool === tool.id ? 'page' : undefined} onClick={() => selectTool(tool.id)}>
                <span className="power-tools-item-dot" aria-hidden="true" />{tool.label}
              </button>)}</div>}
            </section>)}
          </div>
          <div className="power-tools-nav-footer"><span className="nothing-studio-dot" />Local workspace</div>
        </nav>
        <main className="power-tools-main">
          <div className="power-tools-workbench">
            <header className="power-tools-tool-header">
              <div className="power-tools-glyph" aria-hidden="true"><Zap size={24} strokeWidth={1.25} /></div>
              <div className="min-w-0 flex-1">
                <p className="nothing-studio-label">{activeMeta?.category}</p>
                <h2>{activeMeta?.label}</h2>
                <p className="power-tools-description">{activeMeta?.desc}</p>
              </div>
              <button type="button" className="power-tools-share" title="Copy tool link" aria-label="Copy tool link" onClick={() => copy(`adomnia://powertools/${activeTool}`)}><LinkIcon size={15} /></button>
              <span className="power-tools-tool-number" aria-hidden="true">{String(Math.max(0, allTools.findIndex(tool => tool.id === activeTool)) + 1).padStart(2, '0')}</span>
            </header>
            <section className="power-tools-tool-content" aria-label={activeMeta?.label}>{renderTool()}</section>
            {activeTool === 'base64' && <footer className="power-tools-metrics">
              <span><strong>{b64InputChars.toLocaleString()}</strong> input chars</span>
              <span><strong>{b64OutputChars.toLocaleString()}</strong> output chars</span>
              <span><strong>{b64Ratio}</strong> ratio</span>
              <button type="button" onClick={() => copy(b64Input)} disabled={!b64Input}>Copy input</button>
              <button type="button" onClick={() => downloadText('base64-output.txt', b64Output, 'text/plain')} disabled={!b64Output}>Save output</button>
              {lastToolRun && <span className="ml-auto">{lastToolRun}</span>}
            </footer>}
          </div>
        </main>
      </div>
    </div>
  )
}
