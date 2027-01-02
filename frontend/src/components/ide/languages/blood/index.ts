import { nativeDebugTargetOf } from '@/lib/code-studio/nativeDebug'
import type { IdeLanguageContribution } from '../../languages'
import { bloodLiveTemplates } from './liveTemplates'

/** ID of the backend language adapter (`internal/languages/declared/blood`). */
export const BLOOD_LANGUAGE_ID = 'blood'

/** Blood: runs with its toolchain, debugs a built executable under CodeLLDB, edits with `blood lsp`. */
export const BLOOD_LANGUAGE: IdeLanguageContribution = {
  id: BLOOD_LANGUAGE_ID,
  name: 'Blood',
  icon: 'blood',
  editorLanguages: ['blood'],
  languageServer: 'blood lsp',
  // Generic LSP features: each one starts only if the server announces it.
  heavyFeatures: false,
  semanticTokens: true,
  inlayHints: true,
  providedServer: true,
  runTemplates: [{ language: BLOOD_LANGUAGE_ID, kind: 'executable', label: 'Blood executable', group: 'Blood' }],
  canDebugRun: (config) => nativeDebugTargetOf(config) !== null,
  liveTemplates: bloodLiveTemplates,
  menu: { id: 'blood', label: 'Blood' },
  menuHeaderCommand: 'blood.selectToolchain',
}
