import type { CodeStudioCommand } from '@/components/code-studio/codeStudioCommands'
import { BLOOD_LANGUAGE_ID } from '.'

export type BloodLanguageCommandId = 'blood.lint' | 'blood.lintFix' | 'blood.selectToolchain' | 'blood.effect'

const requires = { language: BLOOD_LANGUAGE_ID }

/** Commands of the "Blood" menu, shown only when the backend registers Blood. */
export const BLOOD_LANGUAGE_COMMANDS: ReadonlyArray<CodeStudioCommand> = ([
  { id: 'blood.lint', menu: 'blood', label: 'Lint Project', group: 'Lint & Quality' },
  { id: 'blood.lintFix', menu: 'blood', label: 'Fix Lint Problems…', group: 'Lint & Quality' },
  { id: 'blood.selectToolchain', menu: 'blood', label: 'Select Blood Version…', group: 'Toolchains' },
  { id: 'blood.effect', menu: 'blood', label: 'Blood Effect While Running', group: 'Appearance' },
] satisfies ReadonlyArray<Omit<CodeStudioCommand, 'requires'>>).map((command) => ({ ...command, requires }))
