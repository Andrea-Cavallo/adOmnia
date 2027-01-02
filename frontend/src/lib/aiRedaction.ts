// Redazione dei segreti nel testo inviato a un provider AI. È reversibile: ogni segreto diventa un
// segnaposto e restore() lo rimette nella risposta, così una correzione proposta non lo cancella.

/** Una chiave privata PEM, l'unico segreto su più righe. */
export const PRIVATE_KEY_BLOCK = /-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----/g

// Solo pattern ad alta precisione: nel codice un falso positivo cambierebbe il contesto per l'AI.
const SECRET_PATTERNS: RegExp[] = [
  PRIVATE_KEY_BLOCK,
  /eyJ[A-Za-z0-9\-_]{20,}\.[A-Za-z0-9\-_]{20,}\.[A-Za-z0-9\-_]*/g,
  /\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{36,}\b/g,
  /\bgithub_pat_[A-Za-z0-9_]{36,}\b/g,
  /\b(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{24,}\b/g,
  /\bsk-(?:proj-|ant-)?[A-Za-z0-9\-_]{20,}\b/g,
  /\bxox[bprs]-[A-Za-z0-9-]{10,}\b/g,
  /\bAKIA[0-9A-Z]{16}\b/g,
  /\bAIza[0-9A-Za-z\-_]{35}\b/g,
]

// Password nelle connection string: si sostituisce solo la password, l'URL resta leggibile.
const CONNECTION_PASSWORD = /((?:mongodb(?:\+srv)?|mysql|postgres(?:ql)?|redis|rediss|amqps?|mssql|sqlserver):\/\/[^:@\s/"'`]+:)([^@\s"'`]+)(@)/gi

// Nomi di campo sensibili, con prefisso/suffisso flessibili e forme camelCase / snake_case.
const SENSITIVE_KEY = '(?:password|passwd|passphrase|secret|token|apikey|api[_-]?key|access[_-]?key|private[_-]?key|credential|client[_-]?secret|authorization)'

const SENSITIVE_NAME = new RegExp(`${SENSITIVE_KEY}|cookie`, 'i')

/** Il nome di un campo, parametro o header il cui valore è probabilmente un segreto. */
export const isSecretName = (name: string): boolean => SENSITIVE_NAME.test(name)

// Valore quotato, chiave opzionalmente quotata (JSON/JS/YAML): password: "x", "password": "x", apiKey = 'x'.
// Ciò che precede la parola chiave non serve: cercarlo rende lentissima una riga come "tokentokentoken…".
const SENSITIVE_QUOTED = new RegExp(`(${SENSITIVE_KEY}[A-Za-z_0-9]*["'\`]?\\s*(?::=|=|:)\\s*)(["'\`])([^"'\`\\n]{4,})\\2`, 'gi')

// Inizio di un commento o di un elenco: //, #, *, -, --, ; e combinazioni ("// - "). Dopo * e - serve
// uno spazio: "*token = next()" è codice. Ogni serie di #, / o ; si prende intera (lookahead negativo): divisa in
// più modi, una riga "########" richiederebbe un tempo esponenziale.
const LINE_MARKERS = '(?:(?://+(?!/)!?|#+(?!#)|--|;+(?!;)|/\\*+|\\*+(?=[ \\t])|[-+](?=[ \\t]))[ \\t]*)*'

// Valore nudo su una riga (.env / YAML), anche commentata: PASSWORD=value, // - password: value. Il valore non può iniziare
// con una virgoletta né con '=' / ':', così non ri-redatta un segnaposto già quotato e non spezza ":= ".
const SENSITIVE_UNQUOTED = new RegExp(`^([ \\t]*${LINE_MARKERS}[A-Za-z_]*${SENSITIVE_KEY}[A-Za-z_0-9]*[ \\t]*(?::=|=|:)[ \\t]*)([^"'\`\\s=:][^\\r\\n]*)`, 'gim')

const PLACEHOLDER = /ADOMNIA_REDACTED_\d+/g

// Parametri di query o userinfo che portano credenziali in un URL.
const SECRET_PARAM = /token|secret|password|passwd|passphrase|api[-_ ]?key|apikey|authorization|cookie|credential|access[-_ ]?key|private[-_ ]?key|signature|sig|auth/i

// Rimuove le credenziali da un URL prima di inviarlo all'AI: userinfo, parametri di
// query sensibili (i nomi restano, i valori no) e fragment.
export function redactUrlForAI(url: string): string {
  if (!url) return url
  try {
    const parsed = new URL(url)
    parsed.username = ''
    parsed.password = ''
    for (const key of parsed.searchParams.keys()) {
      if (SECRET_PARAM.test(key)) parsed.searchParams.set(key, '{{SECRET}}')
    }
    parsed.hash = ''
    return parsed.toString()
  } catch {
    // URL template ({{baseUrl}}/…) che URL non riesce a parsare: maschera solo lo userinfo.
    return url.replace(/\/\/[^@/\s]+@/, '//')
  }
}

/** redact(text) cerca i segreti; redact.hide(text) nasconde proprio quel testo, per chi sa già che è un segreto. */
export type AIRedact = ((text: string) => string) & { hide: (text: string) => string }

export interface AIRedactor {
  /** Sostituisce i segreti con segnaposto; lo stesso segreto ha sempre lo stesso segnaposto. */
  redact: AIRedact
  /** Rimette i segreti originali al posto dei segnaposto, anche nella risposta dell'AI. */
  restore: (text: string) => string
  /** Numero di segreti distinti nascosti finora. */
  count: () => number
}

/** Un redattore per richiesta: più file condividono i segnaposto, la risposta si ripristina con restore. */
export function createAIRedactor(): AIRedactor {
  // Sempre il testo vero, senza segnaposto di altri segreti: restore resta una sola sostituzione.
  const secrets: string[] = []
  let received = 0
  const secretOf = (placeholder: string): string | undefined => secrets[Number(placeholder.slice('ADOMNIA_REDACTED_'.length)) - 1]
  /**
   * Un segreto può contenere il segnaposto di uno trovato prima. Quello vero viene da un testo ricevuto, quindi
   * non è mai più lungo di tutto il ricevuto: se lo è, i segnaposto erano scritti nel testo e restano così.
   */
  const expand = (secret: string): string => {
    let length = secret.length
    for (const [placeholder] of secret.matchAll(PLACEHOLDER)) {
      length += (secretOf(placeholder)?.length ?? placeholder.length) - placeholder.length
      if (length > received) return secret
    }
    return secret.replace(PLACEHOLDER, (placeholder) => secretOf(placeholder) ?? placeholder)
  }
  const hide = (found: string): string => {
    // Un testo già passato di qui: il segnaposto resta quello, altrimenti restore() non risale al segreto.
    if (/^ADOMNIA_REDACTED_\d+$/.test(found)) return found
    const secret = expand(found)
    let index = secrets.indexOf(secret)
    if (index < 0) index = secrets.push(secret) - 1
    return `ADOMNIA_REDACTED_${index + 1}`
  }
  const redact = (input: string): string => {
    received += input.length
    let text = input.replace(SENSITIVE_QUOTED, (_match, prefix: string, quote: string, value: string) => `${prefix}${quote}${hide(value)}${quote}`)
    text = text.replace(SENSITIVE_UNQUOTED, (_match, prefix: string, value: string) => `${prefix}${hide(value)}`)
    text = text.replace(CONNECTION_PASSWORD, (_match, prefix: string, password: string, at: string) => `${prefix}${hide(password)}${at}`)
    for (const pattern of SECRET_PATTERNS) text = text.replace(pattern, (secret) => hide(secret))
    return text
  }
  const hideText = (input: string): string => {
    received += input.length
    return input && hide(input)
  }
  return {
    redact: Object.assign(redact, { hide: hideText }),
    restore: (output) => output.replace(PLACEHOLDER, (placeholder) => secretOf(placeholder) ?? placeholder),
    count: () => secrets.length,
  }
}
