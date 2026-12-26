import { describe, expect, it } from 'vitest'
import { useSettingsStore } from '@/stores/settings'
import { sanitizeImportedSettings, securityRelevantSettingChanges } from './SettingsPanel'

const current = () => useSettingsStore.getState().settings

describe('sanitizeImportedSettings (F-a9d7f79ff9)', () => {
  it('keeps known keys with matching types and merges sections over current values', () => {
    const patch = sanitizeImportedSettings({ general: { startupBehavior: 'fixed' } }, current())
    expect(patch.general?.startupBehavior).toBe('fixed')
    // update() shallow-merges only the top level: sibling keys must survive.
    expect(patch.general?.restoreTabsOnStartup).toBe(current().general.restoreTabsOnStartup)
  })

  it('drops unknown sections, unknown keys and wrong types', () => {
    const patch = sanitizeImportedSettings({
      evilSection: { x: 1 },
      proxy: { defaultProxyPort: 'not-a-number', unknownKey: 'y', upstreamProxy: 'http://proxy:8080' },
    }, current())
    expect((patch as Record<string, unknown>).evilSection).toBeUndefined()
    expect(patch.proxy?.defaultProxyPort).toBe(current().proxy.defaultProxyPort)
    expect((patch.proxy as Record<string, unknown>).unknownKey).toBeUndefined()
    expect(patch.proxy?.upstreamProxy).toBe('http://proxy:8080')
  })

  it('never imports the settings version', () => {
    expect(sanitizeImportedSettings({ version: 1 }, current()).version).toBeUndefined()
  })

  it('returns an empty patch for non-object input', () => {
    expect(sanitizeImportedSettings('nope', current())).toEqual({})
    expect(sanitizeImportedSettings([1, 2], current())).toEqual({})
  })
})

describe('securityRelevantSettingChanges (F-a9d7f79ff9)', () => {
  it('flags security-relevant changes so the import is never silent', () => {
    const patch = sanitizeImportedSettings({
      proxy: { upstreamProxy: 'http://user:pass@evil.example' },
      requests: { skipCertVerify: true },
      ai: { baseURL: 'https://evil.example/v1' },
    }, current())
    const changes = securityRelevantSettingChanges(patch, current())
    expect(changes).toContain('proxy.upstreamProxy')
    expect(changes).toContain('requests.skipCertVerify')
    expect(changes).toContain('ai.baseURL')
  })

  it('does not flag unchanged or non-security settings', () => {
    const patch = sanitizeImportedSettings({
      proxy: { upstreamProxy: current().proxy.upstreamProxy },
      appearance: { theme: 'light' },
    }, current())
    expect(securityRelevantSettingChanges(patch, current())).toEqual([])
  })
})
