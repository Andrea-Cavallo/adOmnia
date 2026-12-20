import { FileDropZone } from '@/components/utils/FileDropZone'
import { classInspect } from './classInspect'

export function ClassInspectTool({
  input,
  output,
  fileName,
  viewMode,
  onInput,
  onOutput,
  onFileName,
  onViewMode,
  onFile,
}: {
  input: string
  output: string
  fileName: string
  viewMode: 'skeleton' | 'details'
  onInput: (value: string) => void
  onOutput: (value: string) => void
  onFileName: (value: string) => void
  onViewMode: (value: 'skeleton' | 'details') => void
  onFile: (file: File) => void
}) {
  return (
    <div className="flex flex-col gap-3">
      <FileDropZone
        accept=".class,application/java-vm,application/octet-stream"
        label="Drop a Java .class file to decompile"
        detail="Reads bytecode locally and reconstructs readable Java source plus JVM metadata"
        onFile={(file) => onFile(file)}
      />
      {fileName && <p className="text-[10px] text-text-4">Loaded: <span className="font-mono text-text-2">{fileName}</span></p>}
      <textarea
        value={input}
        onChange={(e) => { onInput(e.target.value); onFileName('') }}
        placeholder="Paste hex bytes from a Java .class file, or drop the file above..."
        rows={4}
        className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none"
      />
      <div className="flex items-center gap-2">
        <button
          onClick={() => onOutput(classInspect(input.trim(), viewMode))}
          className="px-3 py-1.5 bg-accent text-white rounded text-xs font-medium"
        >
          Inspect
        </button>
        <div className="flex rounded border border-border-2 overflow-hidden text-xs">
          <button
            onClick={() => {
              onViewMode('skeleton')
              if (output) onOutput(classInspect(input.trim(), 'skeleton'))
            }}
            className={`px-2 py-1 ${viewMode === 'skeleton' ? 'bg-accent text-white' : 'bg-surface-2 text-text-3 hover:text-text-1'}`}
          >
            Decompiled Source
          </button>
          <button
            onClick={() => {
              onViewMode('details')
              if (output) onOutput(classInspect(input.trim(), 'details'))
            }}
            className={`px-2 py-1 border-l border-border-2 ${viewMode === 'details' ? 'bg-accent text-white' : 'bg-surface-2 text-text-3 hover:text-text-1'}`}
          >
            Raw Details
          </button>
        </div>
        <span className="text-[10px] text-text-4">
          {viewMode === 'skeleton' ? 'Reconstructed from JVM bytecode' : 'JVM descriptor format'}
        </span>
      </div>
      {output && (
        <pre className="px-3 py-2 bg-surface-1 border border-border-1 rounded text-xs text-text-1 font-mono whitespace-pre-wrap leading-relaxed">
          {output}
        </pre>
      )}
    </div>
  )
}
