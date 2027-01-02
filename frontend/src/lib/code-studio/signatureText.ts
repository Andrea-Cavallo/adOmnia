/** Testo di una firma con stringhe e commenti mascherati: le posizioni restano le stesse, così si cerca in masked e si legge da plain. */

export interface SignatureText { plain: string; masked: string }

const SLASH_COMMENTS = String.raw`\/\*[\s\S]*?\*\/|\/\/[^\n]*`
const LINE_QUOTES = String.raw`"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'`
const TRIPLE_DOUBLE = String.raw`"""(?:\\[\s\S]|(?!""")[\s\S])*"""`
const TRIPLE_SINGLE = String.raw`'''(?:\\[\s\S]|(?!''')[\s\S])*'''`

// Stringhe prima dei commenti: 'http://x' non contiene un commento. L'ordine dà la precedenza alle virgolette triple.
const TOKENS = new Map<string, string>([
  ['python', `${TRIPLE_DOUBLE}|${TRIPLE_SINGLE}|${LINE_QUOTES}|#[^\\n]*`],
  ['go', String.raw`${LINE_QUOTES}|` + `\`[^\`]*\`|${SLASH_COMMENTS}`],
  // L'apostrofo apre anche i lifetime: &'a str.
  ['rust', String.raw`r(#*)"[\s\S]*?"\1|"(?:\\[\s\S]|[^"\\])*"|'(?:\\[^']*|[^'\\])'|` + SLASH_COMMENTS],
])
const OTHER_TOKENS = String.raw`${TRIPLE_DOUBLE}|${LINE_QUOTES}|` + `\`(?:\\\\[\\s\\S]|[^\`\\\\])*\`|${SLASH_COMMENTS}`

// Qui < e > non racchiudono tipi: in Go sono canali, in Python confronti.
const NO_ANGLES = new Set(['go', 'python'])
const CLOSERS = new Map([['(', ')'], ['[', ']'], ['{', '}'], ['<', '>']])

export function maskText(text: string, language: string): SignatureText {
  const blank = (token: string, fill: string) => token.replace(/[^\n]/g, fill)
  const isComment = (token: string) => token.startsWith('/') || (language === 'python' && token.startsWith('#'))
  const tokens = new RegExp(TOKENS.get(language) ?? OTHER_TOKENS, 'g')
  return {
    plain: text.replace(tokens, (token) => (isComment(token) ? blank(token, ' ') : token)),
    masked: text.replace(tokens, (token) => (isComment(token) ? blank(token, ' ') : '_'.repeat(token.length))),
  }
}

export function sliceText({ plain, masked }: SignatureText, start: number, end?: number): SignatureText {
  const piece = masked.slice(start, end)
  const from = start + piece.length - piece.trimStart().length
  const to = from + piece.trim().length
  return { plain: plain.slice(from, to), masked: masked.slice(from, to) }
}

/** < apre un tipo solo se è attaccato al nome e a ciò che segue; altrimenti è "minore di". */
const opensType = (text: string, index: number): boolean => index === 0 || (/[\w$.]/.test(text[index - 1]) && /[^\s\d=]/.test(text[index + 1] ?? ' '))

/**
 * Profondità di ogni carattere fino alla chiusura della parentesi con cui comincia il testo; end è il suo
 * indice. null se le parentesi non tornano o se < e > sono ambigui: meglio nessuna firma che una sbagliata.
 */
function depths(masked: string, language: string): { depth: number[]; end: number } | null {
  const angles = !NO_ANGLES.has(language)
  const open: string[] = []
  const depth: number[] = []
  for (let index = 0; index < masked.length; index++) {
    const char = masked[index]
    const closesAngle = char === '>' && open[open.length - 1] === '<' && !/[=-]/.test(masked[index - 1])
    if (closesAngle || ')]}'.includes(char)) {
      if (CLOSERS.get(open.pop() ?? '') !== char) return null
    }
    // "a = x<y, b = z>w": quello che sembra un tipo contiene un'assegnazione. Fuori dai parametri è un default di tipo.
    if (char === '=' && masked[index + 1] !== '>' && open.length > 1 && open[open.length - 1] === '<') return null
    depth.push(open.length)
    if ('([{'.includes(char)) open.push(char)
    else if (char === '<' && angles) {
      if (!opensType(masked, index)) return null
      open.push(char)
    }
    if (open.length === 0) return { depth, end: index }
  }
  return null
}

/** Indice della chiusura della parentesi con cui comincia il testo; -1 se non si trova. */
export const closingIndex = ({ masked }: SignatureText, language: string): number => depths(masked, language)?.end ?? -1

/** Le parti tra i separatori di primo livello; null se il testo non si legge. */
export function splitText(text: SignatureText, separator: ',' | ':' | '=', language: string): SignatureText[] | null {
  const read = depths(`(${text.masked})`, language)
  if (!read || read.end !== text.masked.length + 1) return null
  const parts: SignatureText[] = []
  let start = 0
  for (let index = 0; index < text.masked.length; index++) {
    if (text.masked[index] !== separator || read.depth[index + 1] !== 1 || (separator === '=' && text.masked[index + 1] === '>')) continue
    parts.push(sliceText(text, start, index))
    start = index + 1
  }
  return [...parts, sliceText(text, start)]
}
