import { describe, expect, it, vi } from 'vitest'
import type { GoIDEEditorDocument } from '@/stores/codeStudio'

vi.mock('./codeStudioLanguageFeatures', () => ({ documentForModel: vi.fn() }))

import { canHoldBreakpoints } from './codeStudioDebugEditor'

const file = (language: string, external = false) => ({ document: { language, external } }) as unknown as GoIDEEditorDocument

describe('files that accept breakpoints', () => {
  it.each(['go', 'java', 'python', 'rust', 'typescript', 'javascript'])('%s, which has a debugger', (language) => {
    expect(canHoldBreakpoints(file(language))).toBe(true)
  })

  it('not a file without a debugger, nor one outside the project', () => {
    expect(['json', 'css', 'markdown', 'plaintext'].filter((language) => canHoldBreakpoints(file(language)))).toEqual([])
    expect(canHoldBreakpoints(file('go', true))).toBe(false)
    expect(canHoldBreakpoints(null)).toBe(false)
  })
})
