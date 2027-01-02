/** Presentation of debugger values: short package names and coloured pieces instead of Delve's raw text. */

const MAX_PREVIEW = 400
const PACKAGE_PATH = /(?:[\w.\-~]+\/)+(?=[\w\-]+\.)/g

/** `*example.com/shop/internal/api.Order` → `*api.Order`. */
export function shortType(type: string): string {
  return type.replace(PACKAGE_PATH, '')
}

/** Scope titles: `Globals (package example.com/shop/internal/api)` → `Globals · api`. */
export function shortScope(name: string): string {
  const match = /^(\w+) \(package (?:.*\/)?([^/)]+)\)$/.exec(name)
  return match ? `${match[1]} · ${match[2]}` : name
}

export type ValueTokenKind = 'string' | 'number' | 'keyword' | 'nil' | 'field' | 'text'
export interface ValueToken { text: string; kind: ValueTokenKind }

const TOKEN = /("(?:[^"\\]|\\.)*"?)|(<nil>|\bnil\b)|\b(true|false)\b|([A-Za-z_]\w*)(?=: ?)|((?<![\w.])-?\d[\w.]*)|((?:[\w.\-~]+\/)+(?=[\w\-]+\.))/g

/** The value without its leading type (shown beside the name), split into pieces to colour. */
export function valueTokens(value: string, type = ''): ValueToken[] {
  const short = [type, shortType(type)].filter(Boolean).find((prefix) => value.startsWith(`${prefix} `) || value.startsWith(`${prefix}(`))
  const text = (short ? value.slice(short.length).trimStart() : value).slice(0, MAX_PREVIEW)
  const tokens: ValueToken[] = []
  const push = (piece: string, kind: ValueTokenKind) => { if (piece) tokens.push({ text: piece, kind }) }
  let last = 0
  for (const match of text.matchAll(TOKEN)) {
    push(text.slice(last, match.index), 'text')
    last = match.index + match[0].length
    const kind: ValueTokenKind | null = match[1] ? 'string' : match[2] ? 'nil' : match[3] ? 'keyword' : match[4] ? 'field' : match[5] ? 'number' : null
    if (kind) push(match[0], kind) // a package path is dropped
  }
  push(text.slice(last), 'text')
  return tokens.length > 0 ? tokens : [{ text: '""', kind: 'string' }]
}

/** Structs, maps, slices and pointers to them read better on their own line under the name. */
export function isCompositeValue(value: string): boolean {
  return /[{[(]/.test(value) && !value.startsWith('"')
}
