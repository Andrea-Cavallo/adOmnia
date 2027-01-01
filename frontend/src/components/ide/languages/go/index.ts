import { goRunTemplates } from './runTemplates'
import { goLiveTemplates } from './liveTemplates'
import { GO_LANGUAGE_ID } from '@/lib/code-studio/goLanguage'
import { goSyntacticTokens } from '@/lib/code-studio/goSyntacticTokens'
import type { IdeLanguageContribution } from '../../languages'

export { GO_LANGUAGE_ID }

export const GO_LANGUAGE: IdeLanguageContribution = {
  id: GO_LANGUAGE_ID,
  remoteDebug: true,
  liveTemplates: goLiveTemplates,
  name: 'Go',
  icon: 'go',
  fileIcon: name => name.endsWith('.go') ? { kind: 'gopher', test: name.endsWith('_test.go') }
    : /^(go\.(mod|work|sum)|go\.work\.sum)$/.test(name) ? { kind: 'goModule', generated: name.endsWith('.sum') } : undefined,
  runTemplates: goRunTemplates,
  canDebugRun: config => config.kind === 'package' || config.kind === 'build',
  editorLanguages: ['go'],
  syntacticTokens: goSyntacticTokens,
  languageServer: 'gopls',
  implementationMarkers: true,
  menu: { id: 'go', label: 'Go' },
  menuHeaderCommand: 'go.toolchains',
  // The Run, View and Code commands that drive the Go toolchain, gopls or Delve.
  menuCommands: {
    'run.buildPackage': 'Build', 'run.buildAll': 'Build', 'run.vetPackage': 'Build', 'run.vetAll': 'Build', 'run.generateAll': 'Build', 'run.install': 'Build',
    'run.testPackage': 'Testing & Benchmarks', 'run.testChanged': 'Testing & Benchmarks', 'run.benchPackage': 'Testing & Benchmarks',
    'run.testCoverage': 'Testing & Benchmarks', 'run.testRace': 'Testing & Benchmarks', 'run.testAll': 'Testing & Benchmarks',
    'run.runRace': 'Run & Debug', 'debug.remote': 'Run & Debug',
    'view.profile': 'Analysis', 'view.trace': 'Analysis', 'view.goroutines': 'Analysis', 'view.fuzz': 'Analysis',
    'code.gofumpt': 'Language Server', 'code.staticcheck': 'Language Server', 'code.vulncheck': 'Language Server',
  },
}
