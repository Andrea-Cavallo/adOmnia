import { describe, expect, it } from 'vitest'
import { permissionChoices } from './permissionChoices'

describe('permissionChoices', () => {
  it('renders the agent\'s own options in order, including the always pair', () => {
    const choices = permissionChoices([
      { optionId: 'a1', kind: 'allow_once' },
      { optionId: 'a2', kind: 'allow_always' },
      { optionId: 'd1', kind: 'reject_once' },
      { optionId: 'd2', kind: 'reject_always' },
    ])
    expect(choices).toEqual([
      { optionId: 'a1', label: 'Allow', allow: true, always: false },
      { optionId: 'a2', label: 'Always allow', allow: true, always: true },
      { optionId: 'd1', label: 'Deny', allow: false, always: false },
      { optionId: 'd2', label: 'Always deny', allow: false, always: true },
    ])
  })

  it('falls back to binary allow/deny with no invented option ids when the agent sent none', () => {
    expect(permissionChoices(undefined)).toEqual([
      { optionId: null, label: 'Allow', allow: true, always: false },
      { optionId: null, label: 'Deny', allow: false, always: false },
    ])
    expect(permissionChoices([])[0].optionId).toBeNull()
  })

  it('prefers the agent\'s own label and treats unknown kinds as deny-side', () => {
    const choices = permissionChoices([
      { optionId: 'x1', name: 'Run it', kind: 'allow_once' },
      { optionId: 'x2', kind: 'ask_again' },
    ])
    expect(choices[0]).toMatchObject({ label: 'Run it', allow: true })
    expect(choices[1]).toMatchObject({ label: 'Deny', allow: false, always: false })
  })
})
