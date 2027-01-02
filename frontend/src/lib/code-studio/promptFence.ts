/** Chiude `text` in un blocco con più backtick di ogni sequenza al suo interno, che quindi non può chiuderlo. */
export function fenced(text: string, info = ''): string {
  const fence = '`'.repeat(Math.max(3, ...Array.from(text.matchAll(/`+/g), (match) => match[0].length + 1)))
  return `${fence}${info}\n${text}\n${fence}`
}
