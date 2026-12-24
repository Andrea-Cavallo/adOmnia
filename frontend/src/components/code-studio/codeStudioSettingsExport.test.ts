import { describe, expect, it } from 'vitest'
import type { GoIDEToolchainSettings } from '@/lib/code-studio-api'
import { codeStudioSettingsReport, redactSetting, type CodeStudioSettingsReportInput } from './codeStudioSettingsExport'

const input: CodeStudioSettingsReportInput = {
  projectName: 'billing',
  trusted: true,
  toolchain: {
    global: { goBinary: '', environment: { GOPROXY: 'https://user:s3cret@proxy.corp/go', GITHUB_TOKEN: 'ghp_x' } },
    project: { goBinary: 'C:/go/bin/go.exe', environment: { GOPROXY: 'off', GOTOOLCHAIN: 'local', GOSUMDB: 'off' } },
  } as unknown as GoIDEToolchainSettings,
  ai: { enabled: true, provider: 'openai', model: 'gpt', baseURL: 'https://k:v@llm.corp', apiKey: 'sk-live', credentialMode: 'environment', modelUpdatePolicy: 'manual', gatewayEnabled: false, gatewayPort: 0, workspaceActionsEnabled: false } as CodeStudioSettingsReportInput['ai'],
  linter: { kind: 'golangci-lint', available: true, configPath: '/repo/.golangci.yml' },
  exportedAt: '2026-10-02T12:00:00Z',
}

describe('settings report', () => {
  it('never contains secrets and summarises the network mode', () => {
    const text = codeStudioSettingsReport(input)
    for (const secret of ['s3cret', 'ghp_x', 'sk-live', 'k:v@', '/repo/']) expect(text).not.toContain(secret)
    const report = JSON.parse(text)
    expect(report.toolchain.global.environment).toEqual({ GITHUB_TOKEN: '[redacted]', GOPROXY: 'https://proxy.corp' })
    expect(report.toolchain.project.networkMode).toBe('airgapped')
    expect(report.toolchain.effective).toBe('project')
    expect(report.ai).toMatchObject({ apiKeyStored: true, baseURL: 'https://llm.corp', credentialMode: 'environment' })
    expect(report.linter).toEqual({ kind: 'golangci-lint', available: true, projectConfig: true })
  })
  it('redacts by name, token value and URL origin', () => {
    expect(redactSetting('NPM_AUTH', 'abc')).toBe('[redacted]')
    expect(redactSetting('GITHUB_PAT', 'pat-value')).toBe('[redacted]')
    expect(redactSetting('GLPAT', 'pat-value')).toBe('[redacted]')
    expect(redactSetting('UNUSUAL_NAME', 'glpat-abcdefgh123456')).toBe('[redacted]')
    expect(redactSetting('baseURL', 'https://user:pass@example.com/private/path?token=abc#fragment')).toBe('https://example.com')
    expect(redactSetting('GOPRIVATE', 'git.corp/*')).toBe('git.corp/*')
  })

  it('omits environment values outside the explicit reportable allowlist', () => {
    const text = codeStudioSettingsReport({
      ...input,
      toolchain: {
        ...input.toolchain,
        global: {
          goBinary: '',
          environment: {
            CUSTOM_VALUE: 'arbitrary-secret',
            GOPROXY: 'https://user:pass@example.com/private/path?token=abc',
          },
        },
      } as GoIDEToolchainSettings,
    })
    const report = JSON.parse(text)
    expect(report.toolchain.global.environment).toEqual({ CUSTOM_VALUE: '[redacted]', GOPROXY: 'https://example.com' })
    expect(text).not.toContain('arbitrary-secret')
    expect(text).not.toContain('private/path')
    expect(text).not.toContain('token=abc')
  })
})
