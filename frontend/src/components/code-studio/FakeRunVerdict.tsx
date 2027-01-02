/** Il confronto tra ciò che era simulato e ciò che è successo davvero. Non sa da dove vengono i valori. */
export interface Verdict {
  outcome: 'matches' | 'different' | 'not-comparable'
  /** matches null: i due valori si vedono, ma non sono stati confrontati. rounded: uguali a meno dell'arrotondamento. */
  rows: { label: string; type?: string; simulated: string; real: string; matches: boolean | null; rounded?: boolean }[]
  /** Perché non si può confrontare, o che cosa non è stato confrontato. */
  note: string | null
  location?: { path: string; line: number } | null
  /** Ciò che il programma ha scritto. */
  output?: string
}

const OUTCOMES = {
  matches: { label: 'Matches', tone: 'fake-run-success' },
  different: { label: 'Different', tone: 'fake-run-error' },
  'not-comparable': { label: 'Cannot compare', tone: 'fake-run-warning' },
}

function rowResult({ matches, rounded }: Verdict['rows'][number]): { label: string; tone: string } {
  if (matches === null) return { label: 'Not compared', tone: '' }
  if (!matches) return { label: 'Different', tone: 'fake-run-error' }
  return { label: rounded ? 'Same within rounding' : 'Same', tone: 'fake-run-success' }
}

/** Il primo valore che conta, su una riga: quello diverso, se c'è. */
function briefOf(rows: Verdict['rows']): string {
  const row = rows.find(({ matches }) => matches !== true) ?? rows[0]
  if (!row) return ''
  const more = rows.length > 1 ? ` (1 of ${rows.length} values)` : ''
  return `${row.label}: ${row.matches ? row.real : `simulated ${row.simulated}, real ${row.real}`}${more}`
}

/** Con meno spazio il verdetto comincia su una riga sola, così la simulazione resta in vista. */
const LOW_PANEL = 260
function foldWhenLow(details: HTMLDetailsElement | null): void {
  const height = details?.closest('.fake-run')?.clientHeight ?? 0
  if (details && height > 0 && height < LOW_PANEL) details.open = false
}

export function FakeRunVerdict({ verdict, onOpen }: { verdict: Verdict; onOpen: (path: string, line: number) => void }) {
  const { rows, note, location, output } = verdict
  const outcome = OUTCOMES[verdict.outcome]
  return <section className="fake-run-verdict" aria-label="Verdict" tabIndex={0}>
    <div role="status">
      <details ref={foldWhenLow} open>
        <summary><strong className={outcome.tone}>{outcome.label}</strong>{rows.length > 0 && <span className="fake-run-brief">{briefOf(rows)}</span>}{note && <span>{note}</span>}</summary>
        {location && <button type="button" className="cs-card-action" onClick={() => onOpen(location.path, location.line)}>{location.path}:{location.line}</button>}
        {rows.length > 0 && <table>
          <thead><tr><th scope="col"><span className="sr-only">Value</span></th><th scope="col">Simulated</th><th scope="col">Real</th><th scope="col"><span className="sr-only">Comparison</span></th></tr></thead>
          <tbody>{rows.map((row, index) => {
            const result = rowResult(row)
            return <tr key={index}><th scope="row">{row.label}{row.type && <span>{row.type}</span>}</th><td>{row.simulated}</td><td>{row.real}</td><td className={result.tone}>{result.label}</td></tr>
          })}</tbody>
        </table>}
        {output?.trim() && <details className="fake-run-output"><summary>Output</summary><pre className="fake-run-value">{output}</pre></details>}
      </details>
    </div>
  </section>
}
