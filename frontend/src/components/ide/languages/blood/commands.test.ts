import { describe, expect, it } from 'vitest'
import { categorySections, languageCategory, isCommandSupported, knownCommands } from '@/components/code-studio/codeStudioMenuModel'
import { commandAvailability, type CodeStudioCommandContext } from '@/components/code-studio/codeStudioCommands'
import { IDE_LANGUAGES } from '../../languages'
import { BLOOD_LANGUAGE } from '.'
import { BLOOD_LANGUAGE_COMMANDS } from './commands'

describe('Blood language commands', () => {
  it('belong to the Blood menu only', () => {
    expect(BLOOD_LANGUAGE_COMMANDS.map((command) => command.id)).toContain('blood.selectToolchain')
    for (const command of BLOOD_LANGUAGE_COMMANDS) {
      expect(command.requires).toEqual({ language: 'blood' })
      expect(command.menu).toBe('blood')
      expect(isCommandSupported(command, [{ id: 'go', name: 'Go' }])).toBe(false)
    }
    for (const language of IDE_LANGUAGES.filter((item) => item.id !== 'blood')) {
      const sections = categorySections(languageCategory(language), { units: [] })
      expect(JSON.stringify(sections), language.id).not.toContain('blood.selectToolchain')
    }
  })

  it('opens the page of Blood with the version choice', () => {
    expect(BLOOD_LANGUAGE.menuHeaderCommand).toBe('blood.selectToolchain')
    expect(knownCommands(['blood.selectToolchain'], [{ id: 'blood', name: 'Blood' }], 1)).toHaveLength(1)
  })

  it('needs a trusted project for every command that runs blood', () => {
    const context = { hasSession: true, authorized: false, hasGo: false } as CodeStudioCommandContext
    for (const command of BLOOD_LANGUAGE_COMMANDS.filter((item) => item.id !== 'blood.effect')) {
      expect(commandAvailability(command.id, context), command.id).toMatch(/Trust this project/)
      expect(commandAvailability(command.id, { ...context, authorized: true }), command.id).toBe(true)
    }
    expect(commandAvailability('blood.effect', context)).toBe(true)
  })

  it('lints the project and fixes what it can', () => {
    expect(BLOOD_LANGUAGE_COMMANDS.filter((command) => command.group === 'Lint & Quality').map((command) => command.label)).toEqual(['Lint Project', 'Fix Lint Problems…'])
  })

  it('keeps what Blood had as a declared language', () => {
    expect(BLOOD_LANGUAGE).toMatchObject({ languageServer: 'blood lsp', heavyFeatures: false, semanticTokens: true, inlayHints: true, providedServer: true })
    expect(BLOOD_LANGUAGE.runTemplates).toEqual([{ language: 'blood', kind: 'executable', label: 'Blood executable', group: 'Blood' }])
    expect(BLOOD_LANGUAGE.canDebugRun?.({ kind: 'command', language: 'blood' } as never)).toBe(false)
  })
})
