import { describe, expect, it } from 'vitest'
import { ripgrepVersionLabel } from './SearchEngineSettings'

describe('ripgrep version label', () => {
  it('does not repeat the ripgrep prefix from rg --version', () => {
    expect(ripgrepVersionLabel('ripgrep 14.1.1 (rev 4649aa9708)')).toBe('ripgrep 14.1.1 (rev 4649aa9708)')
  })

  it('adds the prefix when the status only carries a version number', () => {
    expect(ripgrepVersionLabel('14.1.1')).toBe('ripgrep 14.1.1')
  })

  it('falls back to the bare name', () => {
    expect(ripgrepVersionLabel('')).toBe('ripgrep')
  })
})
