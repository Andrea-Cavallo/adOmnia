/** CSV/text settings shared by the export and import dialogs (backend `textOptions`). */
export interface TextOptions {
  delimiter: string
  noHeader: boolean
  encoding: string
  dateFormat: string
  nullText?: string
}

export const DEFAULT_TEXT_OPTIONS: TextOptions = { delimiter: ',', noHeader: false, encoding: 'utf-8', dateFormat: 'iso' }

export const FIELD = 'h-7 rounded-md border border-border-2 bg-surface-0 px-2 text-[11.5px] text-text-1 outline-none focus:border-accent'
export const LABEL = 'flex flex-col gap-1 text-[10.5px] font-medium uppercase tracking-wide text-text-4'
export const BTN = 'flex h-7 items-center gap-1.5 rounded-md border border-border-2 px-2.5 text-[11.5px] text-text-2 hover:bg-surface-3 hover:text-text-1 disabled:opacity-40'
export const PRIMARY = 'flex h-7 items-center gap-1.5 rounded-md bg-accent px-3 text-[11.5px] font-semibold text-white hover:bg-accent-hover disabled:opacity-40'

const DELIMITERS = [[',', 'Comma ,'], [';', 'Semicolon ;'], ['tab', 'Tab'], ['|', 'Pipe |']] as const
const ENCODINGS = [['utf-8', 'UTF-8'], ['utf-8-bom', 'UTF-8 with BOM (Excel)'], ['utf-16le', 'UTF-16 LE'], ['windows-1252', 'Windows-1252'], ['iso-8859-1', 'ISO-8859-1']] as const
const DATES = [['iso', 'ISO 8601 (2024-05-31T14:30:00Z)'], ['datetime', '2024-05-31 14:30:00'], ['date', '2024-05-31'], ['eu', '31/05/2024 14:30:00'], ['us', '05/31/2024 14:30:00'], ['unix', 'Unix seconds']] as const

export function TextOptionsFields({ value, onChange, csv, nullText }: {
  value: TextOptions
  onChange: (next: TextOptions) => void
  csv: boolean
  nullText?: boolean
}) {
  const set = (patch: Partial<TextOptions>) => onChange({ ...value, ...patch })
  return (
    <div className="grid grid-cols-2 gap-2.5">
      {csv && <>
        <label className={LABEL}>Delimiter
          <select className={FIELD} value={value.delimiter} onChange={(e) => set({ delimiter: e.target.value })}>
            {DELIMITERS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
          </select>
        </label>
        <label className={LABEL}>Encoding
          <select className={FIELD} value={value.encoding} onChange={(e) => set({ encoding: e.target.value })}>
            {ENCODINGS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
          </select>
        </label>
      </>}
      <label className={LABEL}>Date / time format
        <select className={FIELD} value={value.dateFormat} onChange={(e) => set({ dateFormat: e.target.value })}>
          {DATES.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
        </select>
      </label>
      {csv && nullText && <label className={LABEL}>NULL written as
        <input className={FIELD} value={value.nullText ?? ''} placeholder="(empty)" onChange={(e) => set({ nullText: e.target.value })} />
      </label>}
      {csv && <label className="col-span-2 flex items-center gap-2 text-[11.5px] text-text-2">
        <input type="checkbox" checked={!value.noHeader} onChange={(e) => set({ noHeader: !e.target.checked })} /> First line holds the column names
      </label>}
    </div>
  )
}
