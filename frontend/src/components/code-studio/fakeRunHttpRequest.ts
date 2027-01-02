/** Dalla richiesta simulata a quella vera: controlli, indirizzo finale e tab della richiesta. */
import { ROUTE_METHODS } from '@/lib/entities/routeRequest'
import { isLocalPath } from '@/lib/code-studio/fakeRunParse'
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import { substVars } from '@/lib/substVars'
import { blankBody, blankRequest, uid, type HttpMethod, type KVRow, type RequestItem } from '@/lib/types'
import { isVaultRef } from '@/lib/vaultRefs'

const VARIABLE = /\{\{([^{}]+)\}\}/g
/** "{id}" di una route, non "{{id}}" di un ambiente. */
const PLACEHOLDER = /(?<!\{)\{([^{}]+)\}(?!\})/
const WITHOUT_BODY = ['GET', 'HEAD', 'OPTIONS']

/** Perché questa richiesta non si può nemmeno simulare. */
export function pathProblem({ path }: HttpInput): string | null {
  if (!path) return 'Choose a route, or write a path.'
  return isLocalPath(path) ? null : 'The path must start with a single "/", without a host.'
}

function headerProblem(headers: Record<string, string>): string | null {
  const wrong = Object.entries(headers).find(([name, value]) => !/^[\w!#$%&'*+.^`|~-]+$/.test(name) || /[\r\n\0]/.test(value))
  return wrong ? `The header "${wrong[0]}" has characters that cannot be sent.` : null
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

/**
 * Il percorso che parte, con le variabili già risolte: ciò che si conferma è ciò che si invia. Una variabile
 * custodita nel Vault resta con il suo nome e si risolve all'invio. Lancia un errore se una non ha valore.
 */
export function resolvedPath(path: string, vars: Record<string, string>): string {
  const secret = (name: string) => isVaultRef(vars[name] ?? '')
  const resolved = substVars(path, Object.fromEntries(Object.entries(vars).map(([name, value]) => [name, secret(name) ? `{{${name}}}` : value])))
  const unknown = [...resolved.matchAll(VARIABLE)].find(([, name]) => !secret(name.trim()))
  if (unknown) throw new Error(`The variable ${unknown[0]} in the path has no value in the active environment.`)
  return resolved
}

/** L'indirizzo finale; un percorso non può portare fuori dal servizio. */
export function urlOnService(base: string, path: string): string {
  const url = `${base}${path}`
  if (!path.startsWith('/') || new URL(url).origin !== new URL(base).origin) throw new Error('The path leads outside the service: nothing was sent.')
  return url
}

const row = (key: string, value: string): KVRow => ({ id: uid(), key, value, enabled: true })

function isJson(text: string): boolean {
  try {
    JSON.parse(text)
    return true
  } catch {
    return false
  }
}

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

/** La richiesta come si legge nella conferma. */
export function requestText({ headers, body }: HttpInput): string {
  const lines = Object.entries(headers).map(([name, value]) => `${name}: ${value}`).join('\n')
  return [lines, body].filter(Boolean).join('\n\n')
}
