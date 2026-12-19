import { getRunSuggestions, type GoIDERunConfiguration } from '@/lib/code-studio-api'
import { normalizePath } from '@/lib/code-studio/projectUnits'
import { cleanRunConfiguration, emptyRunConfiguration } from '@/lib/code-studio/runFormTypes'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { studioToast } from '@/stores/codeStudioToast'
import type { CodeStudioCommandId } from './codeStudioCommands'
import type { Suggestion } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/ide/run/models'

/** Kind che non avviano il servizio: una configurazione così non è la "Run" di un'unità. */
const NOT_A_START = new Set(['test', 'build', 'vet', 'tidy', 'generate', 'install', 'docker-build', 'docker-compose'])
const NOT_A_START_ARGUMENT = /^(test|package|compile|install|clean|verify|build|check)$/

const sameDir = (left: string | undefined, right: string): boolean =>
  (normalizePath(left ?? '').replace(/^\.$/, '')).toLowerCase() === normalizePath(right).replace(/^\.$/, '').toLowerCase()

/** La configurazione salvata che avvia l'unità: la prima (ordine della barra Run) nella sua cartella. */
export function savedStartConfiguration(configs: GoIDERunConfiguration[], unitDir: string): GoIDERunConfiguration | null {
  return configs.find((config) => sameDir(config.workingDirectory, unitDir) && !NOT_A_START.has(config.kind)
    && !(config.kind === 'command' && (config.programArguments ?? []).every((argument) => NOT_A_START_ARGUMENT.test(argument)))) ?? null
}

/** La proposta che avvia l'unità: le proposte arrivano già in ordine di preferenza (framework prima dello script). */
export function startSuggestion(suggestions: Suggestion[], unitDir: string): Suggestion | null {
  return suggestions.find((item) => item.action === 'run' && sameDir(item.configuration.workingDirectory, unitDir)) ?? null
}

async function startConfigurationFor(sessionId: string, unitDir: string): Promise<GoIDERunConfiguration | null> {
  const store = useCodeStudioStore.getState()
  const saved = savedStartConfiguration(store.runConfigsBySession[sessionId] ?? [], unitDir)
  if (saved) return saved
  const suggestion = startSuggestion((await getRunSuggestions(sessionId)) ?? [], unitDir)
  if (!suggestion) return null
  const draft = { ...emptyRunConfiguration(sessionId), ...(suggestion.configuration as unknown as Partial<GoIDERunConfiguration>), sessionId }
  return store.saveRunConfiguration(cleanRunConfiguration(draft))
}

/**
 * Run/Debug di un'unità dal suo nodo nell'albero: usa la configurazione dell'unità o salva quella
 * rilevata (FastAPI, Spring Boot, main Go…), la rende attiva e passa dal comando normale, così
 * segreti, Live Preview e debugger per linguaggio restano quelli della barra Run.
 */
export async function startUnit(sessionId: string, unitDir: string, command: Extract<CodeStudioCommandId, 'run.run' | 'debug.debug'>, onCommand: (id: CodeStudioCommandId) => void): Promise<void> {
  try {
    const config = await startConfigurationFor(sessionId, unitDir)
    if (!config) {
      studioToast(`Nothing to start was detected in ${unitDir || 'the project root'}. Add a configuration from Run › Edit Configurations.`, 'info')
      return
    }
    useCodeStudioStore.getState().selectRunConfiguration(config.id)
    // ponytail: i comandi leggono la configurazione attiva dal render del pannello (stesso attesa di adomnia:go-debug-start).
    await new Promise((resolve) => setTimeout(resolve, 60))
    onCommand(command)
  } catch (reason) {
    studioToast(reason instanceof Error ? reason.message : String(reason), 'info')
  }
}

/** Come startUnit, ma da fuori del pannello (▶ accanto al badge): il comando passa dall'evento del pannello. */
export function runUnitFromTree(sessionId: string, unitDir: string): void {
  void startUnit(sessionId, unitDir, 'run.run', (id) => document.dispatchEvent(new CustomEvent('adomnia:code-studio-command', { detail: id })))
}
