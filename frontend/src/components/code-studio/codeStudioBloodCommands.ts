import { BLOOD_LANGUAGE_ID } from '@/components/ide/languages/blood'
import { openBloodToolchainDialog } from './CodeStudioBloodToolchain'
import type { CodeStudioCommandId } from './codeStudioCommands'
import { lintLanguage, previewLintFix } from './codeStudioLanguageLint'

/** Commands of the Blood menu. False when the command belongs to another language. */
export function runBloodCommand(id: CodeStudioCommandId, sessionId: string | null): boolean {
  if (!id.startsWith('blood.')) return false
  if (sessionId && id === 'blood.selectToolchain') openBloodToolchainDialog(sessionId)
  if (sessionId && id === 'blood.lint') void lintLanguage(sessionId, BLOOD_LANGUAGE_ID)
  if (sessionId && id === 'blood.lintFix') void previewLintFix(sessionId, BLOOD_LANGUAGE_ID)
  return true
}
