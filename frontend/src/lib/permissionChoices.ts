import type { MilkPermissionOption } from './milk-api'

/** One option of a permission request, rendered for the user. */
export interface MilkPermissionChoice {
  /** null when the agent sent no usable options: the UI falls back to binary allow/deny. */
  optionId: string | null
  label: string
  allow: boolean
  always: boolean
}

/**
 * The agent's own options in the order it offered them, or the binary
 * Allow/Deny pair when it sent none — never invented option ids.
 */
export function permissionChoices(options: MilkPermissionOption[] | undefined): MilkPermissionChoice[] {
  const choices = (options ?? []).map((option) => {
    const kind = option.kind ?? ''
    const label = option.name?.trim() || (kind === 'allow_always' ? 'Always allow' : kind === 'reject_always' ? 'Always deny' : kind.startsWith('allow') ? 'Allow' : 'Deny')
    return { optionId: option.optionId, label, allow: kind.startsWith('allow'), always: kind.endsWith('_always') }
  })
  return choices.length ? choices : [
    { optionId: null, label: 'Allow', allow: true, always: false },
    { optionId: null, label: 'Deny', allow: false, always: false },
  ]
}
