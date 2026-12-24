import * as AppBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/app'
export function safeSelectFolder(title: string): Promise<string> {
  // Wails 3 has no `window.go` global; the binding is imported directly.
  const fn = AppBindings.SelectFolder
  if (!fn) return Promise.reject(new Error('Wails bridge not available — run inside the desktop app'))
  return fn(title)
}

/** Native "Save as" dialog; resolves to the saved path, or '' when the user cancels. */
export function saveBase64File(defaultName: string, dataBase64: string): Promise<string> {
  const fn = AppBindings.SaveBinaryFileBase64
  if (!fn) return Promise.reject(new Error('Wails bridge not available — run inside the desktop app'))
  return fn(defaultName, dataBase64)
}

/** Salva un testo con il selettore nativo "Salva con nome"; fuori dall'app desktop ricade sul download del browser. '' se annullato. */
export async function saveTextFile(defaultName: string, text: string, type = 'text/plain'): Promise<string> {
  if (!AppBindings.SaveBinaryFileBase64) {
    downloadText(defaultName, text, type)
    return defaultName
  }
  const bytes = new TextEncoder().encode(text)
  let binary = ''
  for (let offset = 0; offset < bytes.length; offset += 0x8000) binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000))
  return saveBase64File(defaultName, btoa(binary))
}

export function downloadText(filename: string, text: string, type = 'text/plain') {
  const blob = new Blob([text], { type })
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

/**
 * Neutralizes spreadsheet formula triggers (OWASP CSV injection): a cell whose
 * first non-whitespace character is = + - @ or a control char gets an apostrophe
 * prefix. Leading whitespace is skipped so " =cmd" cannot hide the trigger.
 */
export function csvFormulaSafe(value: string): string {
  return /^\s*[=+\-@\t\r\n]/.test(value) ? `'${value}` : value
}

/** Maximum size of a file read into the renderer in one go (64 MiB). */
export const MAX_FILE_BYTES = 64 * 1024 * 1024

/** Reads a user-picked file as text, refusing files over `maxBytes`. */
export async function readTextFileCapped(file: File, maxBytes: number = MAX_FILE_BYTES): Promise<string> {
  if (file.size > maxBytes) {
    throw new Error(`${file.name} is too large to open (max ${Math.round(maxBytes / 1024 / 1024)} MiB)`)
  }
  return file.text()
}

export function readFileSmart(file: File): Promise<{ text: string; bytes: Uint8Array }> {
  if (file.size > MAX_FILE_BYTES) {
    return Promise.reject(new Error(`${file.name} is too large to open (max ${Math.round(MAX_FILE_BYTES / 1024 / 1024)} MiB)`))
  }
  return file.arrayBuffer().then((buffer) => {
    const bytes = new Uint8Array(buffer)
    let text = ''
    try {
      text = new TextDecoder('utf-8', { fatal: false }).decode(bytes)
    } catch {
      text = ''
    }
    return { text, bytes }
  })
}
