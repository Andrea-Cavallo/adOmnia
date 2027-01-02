/** Dalla richiesta simulata a quella vera: controlli, indirizzo finale e tab della richiesta. */
import { ROUTE_METHODS } from '@/lib/entities/routeRequest'
import { isLocalPath } from '@/lib/code-studio/fakeRunParse'
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import { substJsonVars, substVars } from '@/lib/substVars'
import { blankBody, blankRequest, uid, type HttpMethod, type KVRow, type RequestItem } from '@/lib/types'
import { isVaultRef } from '@/lib/vaultRefs'

const VARIABLE = /\{\{([^{}]+)\}\}/g
/** "{id}" di una route, non "{{id}}" di un ambiente. */
const PLACEHOLDER = /(?<!\{)\{([^{}]+)\}(?!\})/
/** Li decide il trasporto: uno scritto a mano non parte. */
const TRANSPORT_HEADERS = ['host', 'content-length', 'transfer-encoding', 'trailer']
const WITHOUT_BODY = ['GET', 'HEAD', 'OPTIONS']

/** Perché questa richiesta non si può nemmeno simulare. */
export function pathProblem({ path }: HttpInput): string | null {
  if (!path) return 'Choose a route, or write a path.'
  return isLocalPath(path) ? null : 'The path must start with a single "/", without a host.'
}

function headerProblem(headers: Record<string, string>): string | null {
  const wrong = Object.entries(headers).find(([name, value]) => !/^[\w!#$%&'*+.^`|~-]+$/.test(name) || /[\r\n\0]/.test(value))
  if (wrong) return `The header "${wrong[0]}" has characters that cannot be sent.`
  const names = Object.keys(headers)
  const ruled = names.find((name) => TRANSPORT_HEADERS.includes(name.toLowerCase()))
  if (ruled) return `adOmnia cannot send the header "${ruled}" as it is written. Remove it, then simulate again.`
  const repeated = names.find((name, index) => names.slice(0, index).some((other) => other.toLowerCase() === name.toLowerCase()))
  return repeated ? `The header "${repeated}" is there twice: only one would be sent.` : null
}

/** Perché questa richiesta non si può inviare così com'è. */
export function sendProblem(http: HttpInput): string | null {
  const { method, path, headers, body } = http
  const wrongPath = pathProblem(http)
  if (wrongPath) return wrongPath
  if (!ROUTE_METHODS.includes(method as HttpMethod)) return `adOmnia cannot send a ${method} request.`
  const placeholder = PLACEHOLDER.exec(path.split(/[?#]/)[0])
  if (placeholder) return `Replace ${placeholder[0]} in the path with a value.`
  if (body && WITHOUT_BODY.includes(method)) return `A ${method} request is sent without a body. Remove the body, then simulate again.`
  return headerProblem(headers)
}

/** Un corpo JSON, anche con una variabile senza virgolette al posto di un valore. */
function isJson(text: string): boolean {
  try {
    JSON.parse(text.replace(VARIABLE, '0'))
    return true
  } catch {
    return false
  }
}

export interface ResolvedRequest {
  /** La richiesta che parte: ciò che si conferma è ciò che si invia. */
  sent: HttpInput
  /** Le variabili custodite nel Vault: in sent resta il loro nome, e si risolvono all'invio. */
  secrets: Record<string, string>
  usesVariables: boolean
}

/** Risolve le variabili una volta sola. Lancia un errore se una non ha valore. */
export function resolvedRequest({ method, path, headers, body }: HttpInput, vars: Record<string, string>): ResolvedRequest {
  const isSecret = (name: string) => isVaultRef(vars[name] ?? '')
  const shown = Object.fromEntries(Object.entries(vars).map(([name, value]) => [name, isSecret(name) ? `{{${name}}}` : value]))
  const secrets: Record<string, string> = {}
  let usesVariables = false
  const resolve = (text: string, where: string, substitute = substVars) => {
    if (!text.includes('{{')) return text
    const resolved = substitute(text, shown)
    usesVariables ||= resolved !== text
    for (const [variable, written] of resolved.matchAll(VARIABLE)) {
      const name = written.trim()
      if (!isSecret(name)) throw new Error(`The variable ${variable} in ${where} has no value in the active environment.`)
      secrets[name] = vars[name]
      usesVariables = true
    }
    return resolved
  }
  const sentHeaders: Record<string, string> = {}
  for (const [written, value] of Object.entries(headers)) {
    const name = resolve(written, 'the headers')
    if (Object.keys(sentHeaders).includes(name)) throw new Error(`The header "${name}" is there twice.`)
    sentHeaders[name] = resolve(value, `the header "${name}"`)
  }
  const sent = { method: resolve(method, 'the method'), path: resolve(path, 'the path'), headers: sentHeaders, body: resolve(body, 'the body', isJson(body) ? substJsonVars : substVars) }
  return { sent, secrets, usesVariables }
}

/** L'indirizzo finale; un percorso non può portare fuori dal servizio. */
export function urlOnService(base: string, path: string): string {
  const url = `${base}${path}`
  if (!path.startsWith('/') || new URL(url).origin !== new URL(base).origin) throw new Error('The path leads outside the service: nothing was sent.')
  return url
}

const row = (key: string, value: string): KVRow => ({ id: uid(), key, value, enabled: true })

/** Una richiesta nuova, mai una salvata. Non segue i redirect: si confronta la risposta dell'handler. */
export function requestFor({ method, headers, body }: HttpInput, url: string, name: string): RequestItem {
  return {
    ...blankRequest(method as HttpMethod, name),
    url,
    headers: Object.entries(headers).map(([key, value]) => row(key, value)),
    bodies: [{ ...blankBody(), ...(body ? { type: 'raw', lang: isJson(body) ? 'json' : 'text', raw: body } : { type: 'none' }) }],
    followRedirects: false,
  }
}

/** La richiesta confermata, per l'invio: senza variabili il testo non si rilegge, e parte come è scritto. */
export function asConfirmed(request: RequestItem, secrets: Record<string, string>): RequestItem {
  return Object.keys(secrets).length > 0 ? request : { ...request, bodies: request.bodies.map((body) => ({ ...body, lang: 'text' })) }
}

/** La richiesta come si legge nella conferma. */
export function requestText({ headers, body }: HttpInput): string {
  const lines = Object.entries(headers).map(([name, value]) => `${name}: ${value}`).join('\n')
  return [lines, body].filter(Boolean).join('\n\n')
}
