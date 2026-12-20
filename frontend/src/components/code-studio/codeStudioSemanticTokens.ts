/** Legenda fissa dichiarata a Monaco: i token di gopls vengono rimappati per nome, qualunque sia la sua legenda. */
export const CLIENT_TOKEN_TYPES = [
  'namespace', 'type', 'class', 'enum', 'interface', 'struct', 'typeParameter', 'parameter', 'variable', 'property',
  'enumMember', 'event', 'function', 'method', 'macro', 'keyword', 'modifier', 'comment', 'string', 'number', 'regexp', 'operator', 'label',
  // In coda: gli indici esistenti non si spostano.
  'annotation',
  // Variabili locali di Java: tipo proprio per poterle colorare senza toccare le variabili di Go.
  'javaVariable',
] as const

/** Tipi di un server che il client mostra come un tipo vicino: JDT LS chiama `decorator` le @Annotation, i record Java sono classi, i membri di annotazione proprietà. */
const TYPE_ALIASES: Readonly<Record<string, string>> = { decorator: 'annotation', annotationMember: 'property', record: 'class', recordComponent: 'property' }

export const CLIENT_TOKEN_MODIFIERS = [
  'declaration', 'definition', 'readonly', 'static', 'deprecated', 'abstract', 'async', 'modification', 'documentation', 'defaultLibrary',
] as const

const TOKEN_FIELDS = 5

interface AbsoluteToken {
  line: number
  start: number
  length: number
  type: number
  modifiers: number
}

function decode(data: ArrayLike<number>): AbsoluteToken[] {
  const tokens: AbsoluteToken[] = []
  let line = 0
  let start = 0
  for (let index = 0; index + TOKEN_FIELDS <= data.length; index += TOKEN_FIELDS) {
    const deltaLine = data[index]
    line += deltaLine
    start = deltaLine === 0 ? start + data[index + 1] : data[index + 1]
    tokens.push({ line, start, length: data[index + 2], type: data[index + 3], modifiers: data[index + 4] })
  }
  return tokens
}

function encode(tokens: AbsoluteToken[]): Uint32Array {
  const data = new Uint32Array(tokens.length * TOKEN_FIELDS)
  let line = 0
  let start = 0
  tokens.forEach((token, index) => {
    const offset = index * TOKEN_FIELDS
    data[offset] = token.line - line
    data[offset + 1] = token.line === line ? token.start - start : token.start
    data[offset + 2] = token.length
    data[offset + 3] = token.type
    data[offset + 4] = token.modifiers
    line = token.line
    start = token.start
  })
  return data
}

function indexByName(names: readonly string[]): Map<string, number> {
  return new Map(names.map((name, index) => [name, index]))
}

/**
 * Converte i token di gopls nella legenda del client. I tipi sconosciuti vengono scartati
 * (le posizioni relative dei successivi restano corrette), i modificatori sconosciuti ignorati.
 */
/** Cosa il chiamante sa di un linguaggio e il server no: usato per Java, dove il tipo del token non basta. */
export interface SemanticRemapContext {
  importRanges?: readonly import('./codeStudioImportColors').ImportColorRange[]
  /** Il token che inizia qui (riga e colonna 0-based) è preceduto da `@`: è un'annotazione, qualunque tipo dica il server. */
  isAnnotationAt?: (line: number, start: number) => boolean
  /** Ritipa le variabili del server (`variable`) con questo tipo del client. */
  variableType?: string
  /** Lunghezza attuale della riga (0-based), -1 se non esiste: i token di una risposta già superata dalla digitazione vengono tagliati o scartati. */
  lineLength?: (line: number) => number
}

export function remapSemanticTokens(data: ArrayLike<number>, serverTypes: readonly string[], serverModifiers: readonly string[], context: SemanticRemapContext = {}): Uint32Array {
  const clientTypes = indexByName(CLIENT_TOKEN_TYPES)
  const clientModifiers = indexByName(CLIENT_TOKEN_MODIFIERS)
  const typeMap = serverTypes.map((name) => clientTypes.get(name) ?? clientTypes.get(TYPE_ALIASES[name] ?? '') ?? -1)
  const modifierMap = serverModifiers.map((name) => clientModifiers.get(name) ?? -1)
  const mapped: AbsoluteToken[] = []
  const imports = new Map<number, NonNullable<SemanticRemapContext['importRanges']>[number][]>()
  for (const range of context.importRanges ?? []) {
    const row = imports.get(range.line) ?? []
    row.push(range)
    imports.set(range.line, row)
  }
  for (const token of decode(data)) {
    const lineLength = context.lineLength?.(token.line)
    if (lineLength !== undefined && token.start >= lineLength) continue
    const length = lineLength === undefined ? token.length : Math.min(token.length, lineLength - token.start)
    if (imports.get(token.line)?.some(range => token.start < range.start + range.length && token.start + token.length > range.start)) continue
    let type = typeMap[token.type] ?? -1
    if (context.isAnnotationAt?.(token.line, token.start)) type = clientTypes.get('annotation') ?? type
    else if (context.variableType && serverTypes[token.type] === 'variable') type = clientTypes.get(context.variableType) ?? type
    if (type < 0) continue
    let modifiers = 0
    modifierMap.forEach((target, bit) => {
      if (target >= 0 && token.modifiers & (1 << bit)) modifiers |= 1 << target
    })
    mapped.push({ ...token, length, type, modifiers })
  }
  for (const range of context.importRanges ?? []) mapped.push({ ...range, type: clientTypes.get('string')!, modifiers: 0 })
  mapped.sort((a, b) => a.line - b.line || a.start - b.start)
  return encode(mapped)
}

/** Token riconosciuti senza server, nella legenda del client: passano poi da `remapSemanticTokens` come quelli del server. */
export function encodeSyntacticTokens(tokens: readonly import('@/lib/code-studio/goSyntacticTokens').SyntacticToken[]): Uint32Array {
  const clientTypes = indexByName(CLIENT_TOKEN_TYPES)
  return encode(tokens.map((token) => ({ line: token.line, start: token.start, length: token.length, type: clientTypes.get(token.kind)!, modifiers: 0 })))
}

const LITERAL_ARGUMENT = /^\s*(?:-?\.?\d|"|`|'|nil\b|true\b|false\b)/

/** Il nome del parametro si mostra solo quando l'argomento è un literal o nil. */
export function isLiteralArgument(lineText: string, column: number): boolean {
  return LITERAL_ARGUMENT.test(lineText.slice(Math.max(0, column - 1)))
}

const GO_CODE_BLOCK = /```go\n([\s\S]*?)\n```/

/** Estrae la firma o il tipo dalla hover di gopls (primo blocco di codice Go). */
export function typeInfoFromHover(markdown: string): string | null {
  const match = GO_CODE_BLOCK.exec(markdown)
  if (!match) return null
  const code = match[1].trim()
  return code.length > 0 ? code : null
}

/** Tentativi di semantic tokens dopo un errore di gopls (timeout mentre carica i pacchetti, file non ancora nel workspace). */
export const SEMANTIC_RETRY_LIMIT = 6
const SEMANTIC_RETRY_BASE_MS = 2_000
const SEMANTIC_RETRY_MAX_MS = 30_000

/** Attesa prima del tentativo `attempt` (0-based), o null se i tentativi sono finiti: 2, 4, 8, 16, 30, 30 s. */
export function semanticRetryDelay(attempt: number): number | null {
  if (attempt < 0 || attempt >= SEMANTIC_RETRY_LIMIT) return null
  return Math.min(SEMANTIC_RETRY_MAX_MS, SEMANTIC_RETRY_BASE_MS * 2 ** attempt)
}
