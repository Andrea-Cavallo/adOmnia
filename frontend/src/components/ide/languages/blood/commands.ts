import type { CodeStudioCommand } from '@/components/code-studio/codeStudioCommands'
import { BLOOD_LANGUAGE_ID } from '.'

export type BloodLanguageCommandId = 'blood.selectToolchain'

const requires = { language: BLOOD_LANGUAGE_ID }

/** Commands of the "Blood" menu, shown only when the backend registers Blood. */
export const BLOOD_LANGUAGE_COMMANDS: ReadonlyArray<CodeStudioCommand> = ([
  { id: 'blood.selectToolchain', menu: 'blood', label: 'Select Blood Version…', group: 'Toolchains' },
] satisfies ReadonlyArray<Omit<CodeStudioCommand, 'requires'>>).map((command) => ({ ...command, requires }))
