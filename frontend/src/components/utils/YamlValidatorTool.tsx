import { cn } from '@/lib/utils'
import { FileDropZone } from '@/components/utils/FileDropZone'
import { yamlValidateResult, type YamlFileResult } from './yamlValidate'

export function YamlValidatorTool({
  input,
  output,
  fileResults,
  onInput,
  onOutput,
  onFileResults,
  onFiles,
}: {
  input: string
  output: string
  fileResults: YamlFileResult[]
  onInput: (value: string) => void
  onOutput: (value: string) => void
  onFileResults: (value: YamlFileResult[]) => void
  onFiles: (files: File[]) => void
}) {
  return (
    <div className="flex flex-col gap-3">
      <FileDropZone
        accept=".yaml,.yml,application/yaml,text/yaml,text/x-yaml,text/plain"
        label="Drop YAML files here"
        detail="Drag one or more .yaml/.yml files, or click to choose them"
        multiple
        onFile={(file) => onFiles([file])}
        onFiles={(files) => onFiles(files)}
      />
      <textarea
        value={input}
        onChange={(e) => { onInput(e.target.value); onFileResults([]) }}
        placeholder="Paste YAML to validate, or drop one or more YAML files above..."
        rows={8}
        className="px-2 py-1.5 bg-surface-2 border border-border-2 rounded text-xs text-text-1 font-mono focus:border-accent outline-none resize-none"
      />
      <button
        onClick={() => {
          const result = yamlValidateResult(input)
          onFileResults([])
          onOutput(result.message)
        }}
        className="self-start px-3 py-1.5 bg-accent text-white rounded text-xs font-medium"
      >
        Validate
      </button>
      {output && (
        <div className={cn(
          'rounded border px-3 py-2 text-xs',
          output.startsWith('Valid YAML')
            ? 'border-success/30 bg-success/10 text-success'
            : 'border-error/30 bg-error/10 text-error',
        )}>
          {output}
        </div>
      )}
      {fileResults.length > 0 && (
        <div className="overflow-hidden rounded border border-border-1 bg-surface-1">
          {fileResults.map((result) => (
            <div key={result.name} className="grid grid-cols-[22px_1fr_2fr] gap-2 border-b border-border-1/50 px-3 py-2 last:border-b-0">
              <span className={cn('font-mono text-xs', result.ok ? 'text-success' : 'text-error')}>{result.ok ? 'OK' : '!!'}</span>
              <span className="truncate font-mono text-xs text-text-1">{result.name}</span>
              <span className={cn('text-xs', result.ok ? 'text-success' : 'text-error')}>{result.message}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}
