import * as GoIDEBindings from '../../bindings/github.com/Andrea-Cavallo/adOmnia/goide'

// Archify in Diagram Studio: contratto tipizzato dei binding JSON. La CLI gira dietro le
// quinte sul progetto attivo di Code Studio; qui solo status, installazione su conferma,
// analisi e lettura del workbench HTML.

export interface ArchifyStatus {
  installed: boolean
  managed: boolean
  version?: string
  current: boolean
  dir: string
  packageDir: string
  cliFile: string
  nodeFound: boolean
  nodeVersion?: string
}

export interface ArchifyInstallPlan {
  command: string
  note: string
  dir: string
}

export interface ArchifySummary {
  findings: number
  errors: number
  warnings: number
  infos: number
  language: string
  adapter: string
  files: number
}

export interface ArchifyResult {
  status: string
  htmlPath: string
  outDir: string
  durationMs: number
  summary: ArchifySummary
}

const parse = <T>(json: string): T => JSON.parse(json) as T

export const archifyStatus = async (): Promise<ArchifyStatus> => parse(await GoIDEBindings.ArchifyStatus())
export const archifyInstallPlan = async (): Promise<ArchifyInstallPlan> => parse(await GoIDEBindings.ArchifyInstallPlan())
export const archifyInstall = async (): Promise<ArchifyStatus> => parse(await GoIDEBindings.ArchifyInstall(true))
export const archifyAnalyze = async (sessionId: string): Promise<ArchifyResult> => parse(await GoIDEBindings.ArchifyAnalyze(sessionId))
export const archifyResultHTML = (sessionId: string): Promise<string> => GoIDEBindings.ArchifyResultHTML(sessionId)
export const archifyOpenResult = (sessionId: string): Promise<void> => GoIDEBindings.ArchifyOpenResult(sessionId)
