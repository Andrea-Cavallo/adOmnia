import { Download } from 'lucide-react'
import { FileDropZone } from '@/components/utils/FileDropZone'
import { downloadText } from '@/lib/fileUtils'
import { PemKeyEncryptor } from './PemKeyEncryptor'

export function PemInspectTool({
  port,
  password,
  alias,
  fileName,
  input,
  output,
  jksSplit,
  onPassword,
  onAlias,
  onFileName,
  onInput,
  onOutput,
  onFile,
  onInspect,
}: {
  port: number | null
  password: string
  alias: string
  fileName: string
  input: string
  output: string
  jksSplit: { certPem: string; keyPem: string; warning?: string } | null
  onPassword: (value: string) => void
  onAlias: (value: string) => void
  onFileName: (value: string) => void
  onInput: (value: string) => void
  onOutput: (value: string) => void
  onFile: (file: File) => void
  onInspect: (pem: string) => Promise<string>
}) {
  return (
    <div className="flex flex-col gap-3">
      <div className="grid grid-cols-2 gap-2">
        <input
          value={password}
          onChange={(e) => onPassword(e.target.value)}
          type="password"
          placeholder="JKS password (default changeit)"
          className="h-8 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none"
        />
        <input
          value={alias}
          onChange={(e) => onAlias(e.target.value)}
          placeholder="Alias (optional)"
          className="h-8 px-2 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none"
        />
      </div>
      <FileDropZone
        accept=".pem,.crt,.cer,.key,.jks,.p12,.pfx,application/x-java-keystore,application/octet-stream,text/plain"
        label="Drop PEM, certificate, key, or JKS here"
        detail="JKS files are converted locally to cert.pem and key.pem when keytool and openssl are available"
        onFile={(file) => onFile(file)}
      />
      {fileName && <p className="text-[10px] text-text-4">Loaded: <span className="font-mono text-text-2">{fileName}</span></p>}
      <textarea
        value={input}
        onChange={(e) => { onInput(e.target.value); onFileName('') }}
        placeholder="Paste a PEM certificate/key block, or drop a .pem/.crt/.jks file above..."
        rows={8}
        className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none"
      />
      <button
        onClick={async () => {
          onOutput('Inspecting…')
          const out = await onInspect(input)
          onOutput(out)
        }}
        className="self-start px-3 py-1.5 bg-accent text-white rounded text-xs font-medium"
      >
        Inspect
      </button>
      {jksSplit && (
        <div className="flex flex-wrap gap-2 rounded border border-success/30 bg-success/8 p-2">
          <span className="w-full text-[10px] text-success">{jksSplit.warning ?? 'JKS split completed locally.'}</span>
          <button onClick={() => downloadText('cert.pem', jksSplit.certPem, 'application/x-pem-file')} className="inline-flex items-center gap-1 px-3 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-2 hover:text-text-1">
            <Download size={12} /> cert.pem
          </button>
          <button onClick={() => downloadText('key.pem', jksSplit.keyPem, 'application/x-pem-file')} className="inline-flex items-center gap-1 px-3 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-2 hover:text-text-1">
            <Download size={12} /> key.pem
          </button>
        </div>
      )}
      {output && <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap">{output}</pre>}
      {input.includes('PRIVATE KEY') && <PemKeyEncryptor port={port} pem={input} fileName={fileName} />}
    </div>
  )
}
