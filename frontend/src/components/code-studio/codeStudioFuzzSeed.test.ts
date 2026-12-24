import { describe, expect, it } from 'vitest'
import type { GoIDEFuzzInputContent } from '@/lib/code-studio-api'
import { fuzzSeedCall } from './CodeStudioFuzzPanel'
import { fuzzSeedCopy } from './codeStudioFuzzSeed'

function content(values: Array<{ type: string; literal: string; expression?: string }>): GoIDEFuzzInputContent {
  return {
    values: values.map((value) => ({ expression: value.type + '(' + value.literal + ')', ...value })),
    raw: '',
  } as GoIDEFuzzInputContent
}

describe('fuzzSeedCall', () => {
  it('ignores the corpus expression and rebuilds only validated type/literal pairs', () => {
    const input = content([{ type: 'int', literal: '1', expression: 'int(1)); payload(); f.Add((2' }])
    expect(fuzzSeedCall(input)).toBe('f.Add(int(1))')
  })

  it('supports the Go corpus primitive, character, float and bit forms', () => {
    const input = content([
      { type: 'string', literal: String.raw`"hello\xbd\n"` },
      { type: '[]byte', literal: String.raw`"\xff"` },
      { type: 'bool', literal: 'true' },
      { type: 'int', literal: '-23' },
      { type: 'int8', literal: '-2' },
      { type: 'int', literal: '077' },
      { type: 'uint64', literal: '0xffffffffffffffff' },
      { type: 'byte', literal: "'K'" },
      { type: 'byte', literal: String.raw`'\x00'` },
      { type: 'rune', literal: "'œ'" },
      { type: 'rune', literal: '0x41' },
      { type: 'float32', literal: '-0' },
      { type: 'float64', literal: '+Inf' },
      { type: 'float32', literal: 'NaN' },
      { type: 'float64', literal: '-0x1.8p+2' },
      { type: 'math.Float64frombits', literal: '0x7ff8000000000002' },
      { type: 'math.Float32frombits', literal: '2143289345' },
    ])
    expect(fuzzSeedCall(input)).toBe(
      'f.Add(' + input.values.map((value) => `${value.type}(${value.literal})`).join(', ') + ')',
    )
  })

  it.each([
    { type: 'int', literal: '1); payload(); f.Add((2' },
    { type: 'string', literal: '"a"); payload(); f.Add(("b' },
    { type: 'bool', literal: 'true || payload()' },
    { type: 'uint', literal: '-1' },
    { type: 'int8', literal: '128' },
    { type: 'int', literal: '08' },
    { type: 'int', literal: '20*5' },
    { type: 'byte', literal: "'☃'" },
    { type: 'rune', literal: String.raw`'\uD800'` },
    { type: 'string', literal: String.raw`"\uD800"` },
    { type: 'float64', literal: '1; payload()' },
    { type: 'math.Float64frombits', literal: '-1' },
    { type: '[]byte', literal: '"unterminated' },
    { type: 'os.Exec', literal: '"x"' },
  ])('rejects invalid or executable literal $type($literal)', ({ type, literal }) => {
    expect(fuzzSeedCall(content([{ type, literal, expression: 'int(1)' }]))).toBeNull()
  })

  it('returns null when there are no values', () => {
    expect(fuzzSeedCall(content([]))).toBeNull()
  })

  it('requires tooling permission before exposing executable copy text', () => {
    const copy = fuzzSeedCopy(content([{ type: 'int', literal: '1' }]), false)
    expect(copy.disabled).toBe(true)
    expect(copy.title).toContain('Trust the project')
  })

  it('disables invalid literals and enables validated copy in an authorized project', () => {
    expect(fuzzSeedCopy(content([{ type: 'int', literal: '1); payload()' }]), true).disabled).toBe(true)
    const valid = fuzzSeedCopy(content([{ type: 'int', literal: '1' }]), true)
    expect(valid).toMatchObject({ text: 'f.Add(int(1))', disabled: false })
  })
})
