import { describe, expect, it } from 'vitest'
import { isCompositeValue, shortScope, shortType, valueTokens } from './debugValueFormat'

const text = (value: string, type?: string) => valueTokens(value, type).map((token) => token.text).join('')

describe('debug value format', () => {
  it('shortens package paths', () => {
    expect(shortType('*example.com/orders-api/internal/api.NewOrder')).toBe('*api.NewOrder')
    expect(shortType('map[string]net/http.Header')).toBe('map[string]http.Header')
    expect(shortScope('Globals (package example.com/orders-api/internal/api)')).toBe('Globals · api')
    expect(shortScope('Locals')).toBe('Locals')
  })
  it('colours the fields of a struct and drops its repeated type', () => {
    const tokens = valueTokens('example.com/x/api.NewOrder {Customer: "Grace", Quantity: 2, Paid: true}', 'example.com/x/api.NewOrder')
    expect(tokens.map((token) => token.text).join('')).toBe('{Customer: "Grace", Quantity: 2, Paid: true}')
    expect(tokens.filter((token) => token.kind !== 'text')).toEqual([
      { text: 'Customer', kind: 'field' }, { text: '"Grace"', kind: 'string' },
      { text: 'Quantity', kind: 'field' }, { text: '2', kind: 'number' },
      { text: 'Paid', kind: 'field' }, { text: 'true', kind: 'keyword' },
    ])
  })
  it('never changes what is inside a string', () => {
    expect(text('"https://example.com/a/b.html: nil 42"', 'string')).toBe('"https://example.com/a/b.html: nil 42"')
  })
  it('handles empty, nil and scalar values', () => {
    expect(valueTokens('', 'string')).toEqual([{ text: '""', kind: 'string' }])
    expect(valueTokens('nil')).toEqual([{ text: 'nil', kind: 'nil' }])
    expect(valueTokens('-3.5')).toEqual([{ text: '-3.5', kind: 'number' }])
    expect(isCompositeValue('[]int len: 2, cap: 2, [1,2]')).toBe(true)
    expect(isCompositeValue('"{a}"')).toBe(false)
  })
})
