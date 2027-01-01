import type { CodeStudioCommand } from '@/components/code-studio/codeStudioCommands'
import { GO_LANGUAGE_ID } from '.'

export type GoLanguageCommandId =
  | 'go.toolchains' | 'go.detect' | 'go.dependencies' | 'go.renameModule' | 'go.goWork' | 'go.tidy' | 'go.trust'
  | 'go.updateAll' | 'go.updatePatch' | 'go.modDownload' | 'go.modVerify'
  | 'go.lspStart' | 'go.lspRestart' | 'go.lspStop' | 'go.lspInstall' | 'go.lspLog'
  | 'go.toolVet' | 'go.toolGenerate' | 'go.toolFix' | 'go.toolModWhy' | 'go.toolModGraph' | 'go.toolDoc'
  | 'go.installGolangci' | 'go.installStaticcheck' | 'go.installDelve' | 'go.toolPaths'

/** Work on a Remote SSH server too: see `CodeStudioCommand.remote`. */
const REMOTE = new Set<string>(['go.trust', 'go.tidy', 'go.installDelve', 'go.lspInstall', 'go.lspLog', 'go.lspRestart', 'go.lspStart', 'go.lspStop'])
const requires = { language: GO_LANGUAGE_ID }

/** Comandi del menu Go: contribuiti dall'adapter, disponibili solo se il backend registra Go. */
export const GO_LANGUAGE_COMMANDS: ReadonlyArray<CodeStudioCommand> = ([
  { id: 'go.toolchains', menu: 'go', label: 'Go SDKs & Toolchains…', group: 'SDK & Toolchains' },
  { id: 'go.detect', menu: 'go', label: 'Detect Go SDK', group: 'SDK & Toolchains' },
  { id: 'go.renameModule', menu: 'go', label: 'Rename Module and Update Imports…', group: 'Modules & Workspace' },
  { id: 'go.dependencies', menu: 'go', label: 'Module Dependencies…', group: 'Modules & Workspace', separatorBefore: true },
  { id: 'go.goWork', menu: 'go', label: 'Go Workspace (go.work)…', group: 'Modules & Workspace' },
  { id: 'go.tidy', menu: 'go', label: 'go mod tidy…', group: 'Modules & Workspace' },
  { id: 'go.updateAll', menu: 'go', label: 'Update All Dependencies…', group: 'Modules & Workspace', subgroup: 'Update & Download' },
  { id: 'go.updatePatch', menu: 'go', label: 'Update Patch Versions…', group: 'Modules & Workspace', subgroup: 'Update & Download' },
  { id: 'go.modDownload', menu: 'go', label: 'Download Modules…', group: 'Modules & Workspace', subgroup: 'Update & Download' },
  { id: 'go.modVerify', menu: 'go', label: 'Verify Modules', group: 'Modules & Workspace', subgroup: 'Update & Download' },
  { id: 'go.toolVet', menu: 'go', label: 'Go Tools: go vet…', group: 'Go Tools', separatorBefore: true },
  { id: 'go.toolGenerate', menu: 'go', label: 'Go Tools: go generate…', group: 'Go Tools' },
  { id: 'go.toolFix', menu: 'go', label: 'Go Tools: go fix…', group: 'Go Tools' },
  { id: 'go.toolModWhy', menu: 'go', label: 'Go Tools: go mod why…', group: 'Go Tools' },
  { id: 'go.toolModGraph', menu: 'go', label: 'Go Tools: go mod graph…', group: 'Go Tools' },
  { id: 'go.toolDoc', menu: 'go', label: 'Go Tools: go doc…', group: 'Go Tools' },
  { id: 'go.trust', menu: 'go', label: 'Trust Project Tools', group: 'SDK & Toolchains', separatorBefore: true },
  { id: 'go.lspStart', menu: 'go', label: 'Start Language Server (gopls)', group: 'Language Server', separatorBefore: true },
  { id: 'go.lspRestart', menu: 'go', label: 'Restart Language Server', group: 'Language Server' },
  { id: 'go.lspStop', menu: 'go', label: 'Stop Language Server', group: 'Language Server' },
  { id: 'go.lspInstall', menu: 'go', label: 'Install gopls…', group: 'Language Server' },
  { id: 'go.lspLog', menu: 'go', label: 'Language Server Log…', group: 'Language Server' },
  { id: 'go.installGolangci', menu: 'go', label: 'Install golangci-lint…', group: 'Go Tools', subgroup: 'Install Linters', separatorBefore: true },
  { id: 'go.installStaticcheck', menu: 'go', label: 'Install staticcheck…', group: 'Go Tools', subgroup: 'Install Linters' },
  { id: 'go.installDelve', menu: 'go', label: 'Install Delve (debugger)…', group: 'Run & Debug' },
  { id: 'go.toolPaths', menu: 'go', label: 'Tool Paths (gopls, linter, dlv)…', group: 'SDK & Toolchains' },
] satisfies ReadonlyArray<Omit<CodeStudioCommand, 'requires'>>).map((command) => ({ ...command, requires, remote: REMOTE.has(command.id) }))
