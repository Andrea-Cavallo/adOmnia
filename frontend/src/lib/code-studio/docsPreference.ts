// 'shown' se l'utente ha aperto Docs; il vecchio 'hidden' e l'assenza valgono chiuso.
const DOCS_KEY = 'adomnia.codeStudio.contextDocs'

export function loadDocsOpen(): boolean {
  try { return localStorage.getItem(DOCS_KEY) === 'shown' } catch { return false }
}

export function saveDocsOpen(open: boolean): void {
  try {
    if (open) localStorage.setItem(DOCS_KEY, 'shown')
    else localStorage.removeItem(DOCS_KEY)
  } catch { /* La scelta resta valida per la sessione. */ }
}
