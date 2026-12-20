import { parseDocument } from 'yaml'

export interface YamlFileResult {
  name: string
  ok: boolean
  message: string
}

export function yamlValidate(yaml: string): string {
  try {
    const doc = parseDocument(yaml)
    if (doc.errors.length > 0) return `Invalid YAML: ${doc.errors.map((e) => e.message).join('; ')}`
    if (doc.warnings.length > 0) return `Valid YAML with warnings: ${doc.warnings.map((e) => e.message).join('; ')}`
    return 'Valid YAML'
  } catch (e) {
    return `Invalid YAML: ${e instanceof Error ? e.message : 'Parsing error'}`
  }
}

export function yamlValidateResult(yaml: string): { ok: boolean; message: string } {
  const message = yamlValidate(yaml)
  return { ok: message.startsWith('Valid YAML'), message }
}
