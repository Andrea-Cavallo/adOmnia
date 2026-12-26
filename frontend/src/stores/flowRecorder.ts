import { create } from 'zustand'
import { uid, type RequestAuth, type RequestItem, type ResponseData } from '@/lib/types'
import { linkRecordedRequest, recordingSource, type RecordingSource } from '@/lib/flowRecordingLinks'
import type { FlowVariableMapping } from '@/lib/flowStorage'
import { recordedHeaderToken } from '@/lib/headerValues'

export interface RecordedApiCall {
  id: string
  seq: number
  recordedAt: string
  sourceRequestId?: string
  environmentId: string | null
  environmentName: string | null
  /** The request as configured, deliberately never resolved with secret values. */
  request: RequestItem
  extractions?: FlowVariableMapping[]
  execution: { method: string; urlTemplate: string; status?: number; durationMs?: number; error?: string }
}

interface FlowRecorderState {
  recording: boolean
  startedAt: string | null
  calls: RecordedApiCall[]
  start: () => void
  stop: () => void
  cancel: () => void
  capture: (request: RequestItem, environment: { id: string; name: string } | null, response: ResponseData, vars?: Record<string, string>) => void
  take: () => RecordedApiCall[]
}

const secretAuthFields: Array<keyof RequestAuth> = [
  'token', 'password', 'oauth2ClientSecret', 'oauth2AuthCode', 'oauth2CodeVerifier',
  'oauth2RefreshToken', 'oidcIdToken', 'awsSecretKey', 'awsSessionToken',
]
const secretField = /(authorization|cookie|api[-_]?key|token|secret|password|credential|session)/i
const reference = /\{\{[^{}]+\}\}|^(vault|secret):/i
let responseSources: RecordingSource[] = []

function keepReference(value: string): string {
  return reference.test(value) ? value : ''
}

/** Redact sensitive query-string values in a recorded URL (F-54042e6b59). */
function sanitizeRecordedUrl(url: string): string {
  const q = url.indexOf('?')
  if (q === -1) return url
  const redacted = url
    .slice(q + 1)
    .split('&')
    .map((pair) => {
      const eq = pair.indexOf('=')
      const key = eq === -1 ? pair : pair.slice(0, eq)
      if (!secretField.test(key)) return pair
      return `${key}=${keepReference(eq === -1 ? '' : pair.slice(eq + 1))}`
    })
    .join('&')
  return `${url.slice(0, q)}?${redacted}`
}

/** Exported for tests and for any future non-UI send entry point. */
export function sanitizeRecordedRequest(request: RequestItem): RequestItem {
  const auth = { ...request.auth }
  for (const field of secretAuthFields) auth[field] = keepReference(String(auth[field] ?? '')) as never
  const redactBody = (raw: string) => {
    try {
      const placeholders = new Map<string, string>()
      const parseable = raw.replace(/"(?:\\.|[^"\\])*"|\{\{[^{}]+\}\}/g, token => {
        if (token.startsWith('"')) return token
        const placeholder = `{{__record_${uid()}}}`
        placeholders.set(JSON.stringify(placeholder), token)
        return JSON.stringify(placeholder)
      })
      const walk = (value: unknown): unknown => {
        if (Array.isArray(value)) return value.map(walk)
        if (!value || typeof value !== 'object') return value
        return Object.fromEntries(Object.entries(value as Record<string, unknown>).map(([key, entry]) => [key, secretField.test(key)
          ? (typeof entry === 'string' ? keepReference(entry) : '')
          : walk(entry)]))
      }
      let result = JSON.stringify(walk(JSON.parse(parseable)))
      for (const [placeholder, token] of placeholders) result = result.split(placeholder).join(token)
      return result
    } catch {
      // Raw XML, urlencoded and text bodies are not safely parseable as JSON.
      // Redact the common explicit secret shapes while retaining a variable/Vault
      // reference when it is the configured value.
      const redactValue = (value: string) => keepReference(value.trim())
      return raw
        .replace(/(<\s*(?:password|token|secret|api[-_]?key|credential|session)[^>]*>)([\s\S]*?)(<\s*\/\s*(?:password|token|secret|api[-_]?key|credential|session)\s*>)/gi, (_all, open: string, value: string, close: string) => `${open}${redactValue(value)}${close}`)
        .replace(/((?:password|token|secret|api[-_]?key|credential|session)\s*=\s*)([^&\s<]+)/gi, (_all, prefix: string, value: string) => `${prefix}${redactValue(value)}`)
        .replace(/((?:password|token|secret|api[-_]?key|credential|session)\s*:\s*)([^\s,;<>]+)/gi, (_all, prefix: string, value: string) => `${prefix}${redactValue(value)}`)
    }
  }
  return {
    ...request,
    url: sanitizeRecordedUrl(request.url),
    headers: request.headers.map((header) => secretField.test(header.key)
      ? { ...header, value: keepReference(header.value) }
      : { ...header, value: recordedHeaderToken(header.key, header.value) ?? header.value }),
    cookies: request.cookies?.map((cookie) => ({ ...cookie, value: keepReference(cookie.value) })),
    auth,
    // Snapshot nested structures so subsequent composer edits cannot mutate a recording.
    params: request.params.map((value) => secretField.test(value.key) ? { ...value, value: keepReference(value.value) } : { ...value }),
    pathParams: request.pathParams?.map((value) => secretField.test(value.key) ? { ...value, value: keepReference(value.value) } : { ...value }),
    bodies: (request.bodies ?? []).map((body) => ({
      ...body,
      raw: redactBody(body.raw ?? ''),
      form: (body.form ?? []).map((value) => secretField.test(value.key) ? { ...value, value: keepReference(value.value) } : { ...value }),
    })),
    assertions: request.assertions?.map((value) => ({ ...value })),
    scripts: request.scripts ? { ...request.scripts } : undefined,
  }
}

export const useFlowRecorderStore = create<FlowRecorderState>((set, get) => ({
  recording: false,
  startedAt: null,
  calls: [],
  start: () => { responseSources = []; set({ recording: true, startedAt: new Date().toISOString(), calls: [] }) },
  stop: () => { responseSources = []; set({ recording: false, startedAt: null }) },
  cancel: () => { responseSources = []; set({ recording: false, startedAt: null, calls: [] }) },
  capture: (request, environment, response, vars) => {
    if (!get().recording) return
    const linked = linkRecordedRequest(request, responseSources, vars)
    responseSources.push(recordingSource(get().calls.length + 1, response))
    set((state) => ({
      calls: [...state.calls.map(call => ({ ...call, extractions: [
        ...(call.extractions ?? []),
        ...(linked.extractions.get(call.seq) ?? []).filter(mapping => !call.extractions?.some(existing => existing.name === mapping.name)),
      ] })), {
        id: uid(),
        seq: state.calls.length + 1,
        recordedAt: new Date().toISOString(),
        sourceRequestId: request.id || undefined,
        environmentId: environment?.id ?? null,
        environmentName: environment?.name ?? null,
        request: sanitizeRecordedRequest(linked.request),
        execution: {
          method: request.method,
          urlTemplate: sanitizeRecordedUrl(request.url),
          status: response.status || undefined,
          durationMs: response.ms,
          error: response.error?.message,
        },
      }],
    }))
  },
  take: () => {
    responseSources = []
    const calls = get().calls
    set({ recording: false, startedAt: null, calls: [] })
    return calls
  },
}))
