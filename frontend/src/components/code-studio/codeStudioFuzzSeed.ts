import type { GoIDEFuzzInputContent } from '@/lib/code-studio-api'

type FuzzValue = GoIDEFuzzInputContent['values'][number]

const SIGNED_BITS: Record<string, number> = { int: 64, int8: 8, int16: 16, int32: 32, int64: 64, rune: 32 }
const UNSIGNED_BITS: Record<string, number> = { uint: 64, uint8: 8, uint16: 16, uint32: 32, uint64: 64, byte: 8 }
const INTEGER_PATTERN = /^-?(?:0[xX][0-9a-fA-F]+(?:_[0-9a-fA-F]+)*|0[bB][01]+(?:_[01]+)*|0[oO][0-7]+(?:_[0-7]+)*|0[0-7]*(?:_[0-7]+)*|[1-9][0-9]*(?:_[0-9]+)*)$/
const DECIMAL_DIGITS = '[0-9]+(?:_[0-9]+)*'
const HEX_DIGITS = '[0-9a-fA-F]+(?:_[0-9a-fA-F]+)*'
const FLOAT_PATTERN = new RegExp(`^-?(?:(?:${DECIMAL_DIGITS}(?:\\.(?:${DECIMAL_DIGITS})?)?|\\.${DECIMAL_DIGITS})(?:[eE][+-]?${DECIMAL_DIGITS})?|0[xX]${HEX_DIGITS}(?:\\.(?:${HEX_DIGITS})?)?[pP][+-]?${DECIMAL_DIGITS})$`)
const SIMPLE_ESCAPES: Record<string, number> = { a: 7, b: 8, f: 12, n: 10, r: 13, t: 9, v: 11, '\\': 92 }

function validRune(value: number): boolean {
  return value >= 0 && value <= 0x10ffff && !(value >= 0xd800 && value <= 0xdfff)
}

function parseInteger(literal: string): bigint | null {
  if (literal.length > 4096 || !INTEGER_PATTERN.test(literal)) return null
  const negative = literal.startsWith('-')
  const unsigned = negative ? literal.slice(1) : literal
  const clean = unsigned.replace(/_/g, '')
  try {
    let value: bigint
    if (/^0[xX]/.test(clean)) value = BigInt(`0x${clean.slice(2)}`)
    else if (/^0[bB]/.test(clean)) value = BigInt(`0b${clean.slice(2)}`)
    else if (/^0[oO]/.test(clean)) value = BigInt(`0o${clean.slice(2)}`)
    else if (clean.length > 1 && clean.startsWith('0')) value = BigInt(`0o${clean.slice(1)}`)
    else value = BigInt(clean)
    return negative ? -value : value
  } catch {
    return null
  }
}

function withinSigned(value: bigint, bits: number): boolean {
  const limit = 1n << BigInt(bits - 1)
  return value >= -limit && value < limit
}

function withinUnsigned(value: bigint, bits: number): boolean {
  return value >= 0n && value < (1n << BigInt(bits))
}

function readEscape(literal: string, start: number, quote: string): { value: number; next: number } | null {
  const marker = literal[start + 1]
  if (!marker) return null
  if (marker === quote) return { value: quote.codePointAt(0)!, next: start + 2 }
  if (Object.prototype.hasOwnProperty.call(SIMPLE_ESCAPES, marker)) return { value: SIMPLE_ESCAPES[marker], next: start + 2 }
  if (marker === 'x' || marker === 'u' || marker === 'U') {
    const count = marker === 'x' ? 2 : marker === 'u' ? 4 : 8
    const digits = literal.slice(start + 2, start + 2 + count)
    if (digits.length !== count || !/^[0-9a-fA-F]+$/.test(digits)) return null
    const value = Number.parseInt(digits, 16)
    if (marker !== 'x' && !validRune(value)) return null
    return { value, next: start + 2 + count }
  }
  if (/^[0-7]$/.test(marker)) {
    const digits = literal.slice(start + 1, start + 4)
    if (digits.length !== 3 || !/^[0-7]{3}$/.test(digits)) return null
    const value = Number.parseInt(digits, 8)
    return value <= 255 ? { value, next: start + 4 } : null
  }
  return null
}

function parseQuoted(literal: string, quote: '"' | "'"): number[] | null {
  if (literal.length < 2 || !literal.startsWith(quote) || !literal.endsWith(quote)) return null
  const values: number[] = []
  const end = literal.length - 1
  let index = 1
  while (index < end) {
    if (literal[index] === '\\') {
      const escaped = readEscape(literal, index, quote)
      if (!escaped || escaped.next > end) return null
      values.push(escaped.value)
      index = escaped.next
      continue
    }
    const value = literal.codePointAt(index)!
    const width = value > 0xffff ? 2 : 1
    if (value === quote.codePointAt(0) || value < 0x20 || value === 0x7f || value === 0x2028 || value === 0x2029 || !validRune(value)) return null
    values.push(value)
    index += width
  }
  return index === end ? values : null
}

function validString(literal: string): boolean {
  return parseQuoted(literal, '"') !== null
}

function validCharacter(literal: string, type: 'byte' | 'rune'): boolean {
  const values = parseQuoted(literal, "'")
  if (!values || values.length !== 1) return false
  return type === 'byte' ? values[0] <= 255 : validRune(values[0])
}

function validFloat(literal: string): boolean {
  if (literal === 'NaN' || literal === '+Inf' || literal === '-Inf') return true
  return literal.length <= 4096 && FLOAT_PATTERN.test(literal)
}

function seedExpression(value: FuzzValue): string | null {
  const type = value.type.trim()
  const literal = value.literal.trim()
  if (!type || !literal || literal.length > 1_000_000) return null
  if (type === 'string' || type === '[]byte') return validString(literal) ? `${type}(${literal})` : null
  if (type === 'bool') return literal === 'true' || literal === 'false' ? `${type}(${literal})` : null
  if (type === 'byte' || type === 'rune') {
    if (literal.startsWith("'")) return validCharacter(literal, type) ? `${type}(${literal})` : null
    const integer = parseInteger(literal)
    if (integer === null) return null
    const valid = type === 'byte' ? withinUnsigned(integer, 8) : withinSigned(integer, 32)
    return valid ? `${type}(${literal})` : null
  }
  if (Object.prototype.hasOwnProperty.call(SIGNED_BITS, type)) {
    const integer = parseInteger(literal)
    return integer !== null && withinSigned(integer, SIGNED_BITS[type]) ? `${type}(${literal})` : null
  }
  if (Object.prototype.hasOwnProperty.call(UNSIGNED_BITS, type)) {
    const integer = literal.startsWith('-') ? null : parseInteger(literal)
    return integer !== null && withinUnsigned(integer, UNSIGNED_BITS[type]) ? `${type}(${literal})` : null
  }
  if (type === 'float32' || type === 'float64') return validFloat(literal) ? `${type}(${literal})` : null
  if (type === 'math.Float32frombits' || type === 'math.Float64frombits') {
    const integer = literal.startsWith('-') ? null : parseInteger(literal)
    const bits = type === 'math.Float32frombits' ? 32 : 64
    return integer !== null && withinUnsigned(integer, bits) ? `${type}(${literal})` : null
  }
  return null
}

/** Build executable seed code only from validated corpus types and literals, never from Expression. */
export function fuzzSeedCall(content: GoIDEFuzzInputContent): string | null {
  if (!content.values.length) return null
  const expressions = content.values.map(seedExpression)
  return expressions.every((value): value is string => value !== null) ? `f.Add(${expressions.join(', ')})` : null
}

export function fuzzSeedCopy(content: GoIDEFuzzInputContent | null, authorized: boolean): { text: string | null; disabled: boolean; title: string } {
  const text = content ? fuzzSeedCall(content) : null
  const title = !authorized
    ? 'Trust the project to copy executable seed code'
    : !content?.values.length
      ? 'No corpus values to copy'
      : !text
        ? 'Copy disabled: the corpus contains an invalid or unsupported Go literal'
        : 'Copy as an f.Add(...) seed for the fuzz function'
  return { text, disabled: !authorized || !text, title }
}
