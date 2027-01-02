/** Segreti della simulazione: nascosti in ciò che parte, rimessi solo in ciò che l'utente vede. */
import { PRIVATE_KEY_BLOCK, isSecretName } from '@/lib/aiRedaction'
import type { FakeRunContext, FakeRunInput, FakeRunSource, FakeRunTrace, HttpInput } from './fakeRunTypes'

type Convert = (text: string) => string

// Valori che non rivelano nulla: nasconderli cambierebbe la simulazione.
const PLAIN_VALUE = /^\s*(?:nil|null|None|undefined|true|false|""|''|``)?\s*$/

/** Una chiave su più righe diventa un solo segnaposto: le righe vuote tengono validi i numeri di riga. */
function redactCode(redact: Convert, code: string): string {
  return redact(code.replace(PRIVATE_KEY_BLOCK, (block) => redact(block) + '\n'.repeat(block.split('\n').length - 1)))
}

/** Il valore da solo non dice di essere una password: lo dice il nome. Le virgolette restano fuori dal segnaposto. */
export function redactNamed(redact: Convert, name: string, value: string): string {
  if (!isSecretName(name) || PLAIN_VALUE.test(value)) return redact(value)
  const key = 'secret = '
  return redact(value).split('\n').map((line) => {
    const [, before, secret, after] = /^([\s"'`=:]*)(.*?)(["'`]?\s*)$/.exec(line) ?? ['', '', line, '']
    return secret ? before + redact(key + secret).slice(key.length) + after : line
  }).join('\n')
}

/** I segreti che l'AI ha usato nella risposta: una volta rimessi in un valore, da soli non si riconoscono più. */
export function secretsIn(answer: string, restore: Convert): string[] {
  return [...new Set(answer.match(/ADOMNIA_REDACTED_\d+/g))].map((placeholder) => restore(placeholder)).filter((secret) => !secret.startsWith('ADOMNIA_REDACTED_'))
}

/** redact che nasconde anche i segreti già incontrati, ovunque compaiano. */
export function redactKnown(redact: Convert, secrets: readonly string[]): Convert {
  const longestFirst = [...secrets].sort((a, b) => b.length - a.length)
  return (text) => redact(longestFirst.reduce((result, secret) => result.split(secret).join(redactNamed(redact, 'secret', secret)), text))
}

/** Parametri di query o di un form: "?token=…", "user=a&password=…". */
const redactParameters = (redact: Convert, text: string): string =>
  redact(text.replace(/(^|[?&])([\w.~%[\]-]+)=([^&#\s]*)/g, (_match, before: string, name: string, value: string) => `${before}${name}=${redactNamed(redact, name, value)}`))

export function redactContext(redact: Convert, context: FakeRunContext): FakeRunContext {
  const source = (item: FakeRunSource): FakeRunSource => ({ ...item, code: redactCode(redact, item.code) })
  return { ...context, target: source(context.target), called: context.called.map((item) => source(item)) }
}

export function redactInputs(redact: Convert, inputs: FakeRunInput[]): FakeRunInput[] {
  return inputs.map(({ name, type, value }) => ({ name, type, value: redactNamed(redact, name, value) }))
}

export function redactHttp(redact: Convert, { method, path, headers, body }: HttpInput): HttpInput {
  return {
    method,
    path: redactParameters(redact, path),
    headers: Object.fromEntries(Object.entries(headers).map(([name, value]) => [name, redactNamed(redact, name, value)])),
    body: redactParameters(redact, body),
  }
}

export function restoreHttp(restore: Convert, { method, path, headers, body }: HttpInput): HttpInput {
  return { method, path: restore(path), headers: Object.fromEntries(Object.entries(headers).map(([name, value]) => [name, restore(value)])), body: restore(body) }
}

export function restoreTrace(restore: Convert, trace: FakeRunTrace): FakeRunTrace {
  return {
    steps: trace.steps.map((step) => ({
      ...step,
      note: restore(step.note),
      variables: step.variables.map(({ name, value }) => ({ name, value: restore(value) })),
    })),
    returns: trace.returns.map((value) => restore(value)),
    panic: trace.panic === null ? null : restore(trace.panic),
    assumptions: trace.assumptions.map((value) => restore(value)),
  }
}
