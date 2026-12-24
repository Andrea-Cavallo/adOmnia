import { MAX_FILE_BYTES } from './fileUtils'

export type DroppedDocument = { kind: 'markdown'; name: string; text: string } | { kind: 'mermaid'; name: string; text: string }

export type RoutedToolFile =
  | { kind: 'har'; name: string; text: string }
  | { kind: 'wsdl'; name: string; text: string }
  | DroppedDocument
  | { kind: 'latex'; name: string; text: string }
  | { kind: 'proto'; name: string; text: string }
  | { kind: 'sql'; name: string; text: string }
  | { kind: 'pem'; name: string; text: string }
  | { kind: 'class'; name: string; bytes: Uint8Array }
  | { kind: 'pdf'; name: string; bytes: Uint8Array }

export type GlobalDropFile =
  | RoutedToolFile
  | { kind: 'environment'; name: string; text: string }
  | { kind: 'collection'; name: string; text: string }

function isHarDocument(text: string): boolean {
  try {
    const json = JSON.parse(text) as { log?: { entries?: unknown } }
    return Array.isArray(json.log?.entries)
  } catch {
    return false
  }
}

function isWsdlDocument(text: string): boolean {
  return /<(?:\w+:)?definitions(?:\s|>)/i.test(text) &&
    /(xmlns(?::\w+)?=["'][^"']*wsdl|<(?:\w+:)?service(?:\s|>))/i.test(text)
}

const PEM_EXTENSION = /\.(pem|crt|cer|cert|key|csr|pub|ca-bundle)$/
const PEM_ARMOR = /^\s*-----BEGIN [A-Z0-9 ]+-----/

export async function routeGlobalDropFile(file: File): Promise<GlobalDropFile> {
  const lower = file.name.toLowerCase()
  // A dropped file is read whole into the renderer: refuse oversized ones.
  if (file.size > MAX_FILE_BYTES) {
    throw new Error(`${file.name} is too large to open (max ${Math.round(MAX_FILE_BYTES / 1024 / 1024)} MiB)`)
  }

  if (lower.endsWith('.class')) {
    return { kind: 'class', name: file.name, bytes: new Uint8Array(await file.arrayBuffer()) }
  }
  if (lower.endsWith('.pdf')) {
    return { kind: 'pdf', name: file.name, bytes: new Uint8Array(await file.arrayBuffer()) }
  }

  const text = await file.text()
  // Certificates, keys and CSRs: by extension, or by the PEM armor for any other name (server.txt, tls.key.bak).
  if (PEM_EXTENSION.test(lower) || (!/\.(md|markdown|json|ya?ml)$/.test(lower) && PEM_ARMOR.test(text))) {
    return { kind: 'pem', name: file.name, text }
  }
  // A README may contain HAR or WSDL examples. Explicit document types win.
  if (/\.(md|markdown)$/.test(lower)) return { kind: 'markdown', name: file.name, text }
  if (/\.(mmd|mermaid)$/.test(lower)) return { kind: 'mermaid', name: file.name, text }
  if (lower.endsWith('.har') || isHarDocument(text)) {
    return { kind: 'har', name: file.name, text }
  }
  if (lower.endsWith('.wsdl') || isWsdlDocument(text)) {
    return { kind: 'wsdl', name: file.name, text }
  }
  if (lower.endsWith('.tex')) {
    return { kind: 'latex', name: file.name, text }
  }
  if (lower.endsWith('.proto')) {
    return { kind: 'proto', name: file.name, text }
  }
  if (lower.endsWith('.sql')) {
    return { kind: 'sql', name: file.name, text }
  }
  if (lower === 'env.yaml') {
    return { kind: 'environment', name: file.name, text }
  }
  if (/\.(json|ya?ml|adomnia|bru)$/i.test(lower)) {
    return { kind: 'collection', name: file.name, text }
  }

  throw new Error('Unsupported file. Drop Markdown .md/.markdown, env.yaml, a collection JSON/YAML/.bru, Mermaid .mmd/.mermaid, LaTeX .tex, .proto, .sql, .har, .wsdl, .pdf, a PEM certificate or key (.pem, .crt, .cer, .key, .csr), or Java .class file.')
}
