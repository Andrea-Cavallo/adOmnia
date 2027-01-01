const CLOSING = /^(?:[})\]]|end\b)/
// Una riga di chiusura che riapre: ") error {", "} else {", "):", ") (", ") =>".
const REOPENING = /(?:[{([:=]|=>)$/

const indentOf = (line: string) => line.length - line.trimStart().length

function linesOf(text: string): string[] {
  return text.split(/\r?\n/).map((line) => line.trimEnd())
}

/**
 * Ultima riga (indice 0-based) del blocco che comincia a start, trovata dall'indentazione. Una riga a
 * colonna 0 dentro la funzione (stringa su più righe, etichetta Go) accorcia il blocco: mancherà
 * qualche commit, ma non ne arriveranno di altre funzioni.
 */
function blockEnd(lines: string[], start: number): number {
  const base = indentOf(lines[start])
  let end = start
  for (let index = start + 1; index < lines.length; index++) {
    const line = lines[index]
    if (!line) continue
    const indent = indentOf(line)
    // Una riga meno indentata è del blocco esterno, per esempio la chiusura della classe.
    if (indent < base) break
    const text = line.trimStart()
    if (indent === base && text !== '{') {
      if (!CLOSING.test(text)) break
      const reopens = REOPENING.test(text.replace(/\s*(?:\/\/|#).*$/, ''))
      // I parametri possono chiudersi su una riga e il corpo aprirsi su quella dopo.
      const bodyFollows = text.startsWith(')') && lines[index + 1]?.trimStart() === '{'
      if (!reopens && !bodyFollows) return index
    }
    end = index
  }
  return end
}

/**
 * Righe (1-based) che in HEAD occupa la funzione dichiarata a declarationLine nel testo attuale: Git
 * conosce solo quelle. null se la dichiarazione non c'è in HEAD o non si sa quale sia: nessuna storia
 * è meglio di quella di un'altra funzione.
 */
export function headRange(headText: string, currentText: string, declarationLine: number): { start: number; end: number } | null {
  const current = linesOf(currentText)
  const declaration = current[declarationLine - 1]
  if (!declaration) return null
  const sameLine = (lines: string[]) => lines.flatMap((line, index) => (line === declaration ? [index] : []))
  const head = linesOf(headText)
  const inHead = sameLine(head)
  const inCurrent = sameLine(current)
  // Dichiarazioni identiche, come close() in due classi: l'ordine vale solo se nessuna è nata o sparita.
  if (inHead.length !== inCurrent.length) return null
  const start = inHead[inCurrent.indexOf(declarationLine - 1)]
  return { start: start + 1, end: blockEnd(head, start) + 1 }
}
