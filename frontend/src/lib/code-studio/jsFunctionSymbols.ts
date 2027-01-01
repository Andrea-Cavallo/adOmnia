// JavaScript e TypeScript: il server dichiara come costante o proprietà anche una variabile che contiene
// una funzione, e dà un nome a ogni callback. Qui si distinguono guardando il testo della dichiarazione.

const OPEN = '([{<'
const CLOSE = ')]}>'
/** Funzioni di React che restituiscono la funzione ricevuta come primo argomento. */
const WRAPPER = /^(?:React\.)?(?:memo|forwardRef|useCallback)\b/
const IDENTIFIER = /^[\p{ID_Start}$_][\p{ID_Continue}$]*/u

/** Il nome che typescript-language-server dà a una funzione anonima passata come argomento. */
export function isJsCallback(name: string): boolean {
  return name.endsWith(' callback')
}

/** La dichiarazione (dal nome in poi) assegna una funzione: `f = () => …`, `f: T = function …`, `f = memo(() => …)`. */
export function isJsFunctionValue(name: string, declaration: string): boolean {
  if (!declaration.startsWith(name)) return false
  const text = withoutLiterals(declaration.slice(name.length))
  const assign = topLevel(text, 0, (index) => text[index] === '=' && text[index + 1] !== '=' && text[index + 1] !== '>')
  return assign >= 0 && isFunctionExpression(text.slice(assign + 1))
}

/** Stringhe e commenti diventano spazi: parentesi, frecce e uguali al loro interno non contano. */
function withoutLiterals(text: string): string {
  return text.replace(/\/\*[\s\S]*?\*\/|\/\/[^\n]*|'(?:\\.|[^'\\\n])*'|"(?:\\.|[^"\\\n])*"|`(?:\\[\s\S]|[^`\\])*`/g, (match) => (match.startsWith('/') ? ' ' : "''"))
}

/** Primo indice fuori da ogni parentesi che soddisfa found; -1 se non c'è. La punta di `=>` non chiude niente. */
function topLevel(text: string, from: number, found: (index: number) => boolean): number {
  let depth = 0
  for (let index = from; index < text.length; index++) {
    if (depth === 0 && found(index)) return index
    if (text[index] === '>' && text[index - 1] === '=') continue
    if (OPEN.includes(text[index])) depth++
    else if (CLOSE.includes(text[index])) depth--
    if (depth < 0) return -1
  }
  return -1
}

/** Ciò che segue la parentesi aperta all'inizio di text; null se non si chiude. */
function afterGroup(text: string): string | null {
  const close = topLevel(text, 1, (index) => CLOSE.includes(text[index]) && !(text[index] === '>' && text[index - 1] === '='))
  return close < 0 ? null : text.slice(close + 1).trimStart()
}

function isFunctionExpression(expression: string): boolean {
  const text = expression.trimStart()
  const wrapper = WRAPPER.exec(text)
  if (wrapper) {
    const rest = text.slice(wrapper[0].length).trimStart()
    const call = rest.startsWith('<') ? afterGroup(rest) : rest
    return !!call?.startsWith('(') && isFunctionExpression(call.slice(1))
  }
  const body = text.replace(/^async\b(?!\s*=>)\s*/, '')
  if (/^function\b/.test(body)) return true
  const params = body.startsWith('<') ? afterGroup(body) : body
  if (params === null) return false
  if (!params.startsWith('(')) {
    const single = IDENTIFIER.exec(params)
    return !!single && params.slice(single[0].length).trimStart().startsWith('=>')
  }
  const after = afterGroup(params)
  // Dopo i parametri c'è la freccia, oppure il tipo restituito e poi la freccia.
  return !!after && (after.startsWith('=>') || (after.startsWith(':') && after.includes('=>')))
}
