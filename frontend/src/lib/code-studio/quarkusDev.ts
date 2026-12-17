/** Quarkus dev mode nella console Run: riconoscerlo dal comando e conoscerne gli endpoint `/q/*`. */

/** È un'esecuzione `mvn quarkus:dev` / `gradle quarkusDev` (o la CLI `quarkus dev`). */
export function isQuarkusDevCommand(command: string): boolean {
  return /(^|\s|:)quarkus:dev(\s|$)/.test(command) || /(^|\s|:)quarkusDev(\s|$)/.test(command) || /(^|[\\/\s])quarkus(\.exe|\.cmd)?\s+dev(\s|$)/.test(command)
}

export interface QuarkusDevKey {
  key: string
  label: string
  title: string
}

/** I tasti del dev mode utili da un clic: Quarkus li legge dallo stdin del processo. */
export const QUARKUS_DEV_KEYS: readonly QuarkusDevKey[] = [
  { key: 'r', label: 'Run tests', title: 'Continuous testing: start it, or re-run all tests (key r)' },
  { key: 'f', label: 'Failed tests', title: 'Re-run only the failed tests (key f)' },
  { key: 's', label: 'Restart', title: 'Force a restart of the application (key s)' },
  { key: 'l', label: 'Live reload', title: 'Toggle live reload (key l)' },
]

export interface QuarkusDevLinks {
  devUi: string
  health: string
  swaggerUi: string
  openApi: string
}

/** Gli endpoint di sviluppo serviti da Quarkus sotto la root non applicativa `/q`. */
export function quarkusDevLinks(serverURL: string): QuarkusDevLinks {
  const base = serverURL.replace(/\/+$/, '')
  return {
    devUi: `${base}/q/dev-ui`,
    health: `${base}/q/health`,
    swaggerUi: `${base}/q/swagger-ui`,
    openApi: `${base}/q/openapi?format=json`,
  }
}
