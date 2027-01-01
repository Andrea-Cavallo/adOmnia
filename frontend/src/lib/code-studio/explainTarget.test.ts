import { describe, expect, it } from 'vitest'
import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'
import { explainKey, explainTargetAt, type ExplainTarget } from './explainTarget'

function node(name: string, kind: number, startLine: number, endLine: number, children: GoIDESymbolNode[] = []): GoIDESymbolNode {
  return {
    name,
    kind,
    range: { startLine, startColumn: 1, endLine, endColumn: 2 },
    selectionRange: { startLine, startColumn: 6, endLine: startLine, endColumn: 6 + name.length },
    children,
  } as GoIDESymbolNode
}

const lines = ['type Cart struct {', 'func total() int {', '  return sum()', '}', '}']
const target: ExplainTarget = { name: 'total', kind: 'function', line: 2, column: 6, startLine: 2, endLine: 4, body: 'func total() int {\n  return sum()\n}' }

describe('explainTargetAt', () => {
  it('takes the innermost callable', () =>
    expect(explainTargetAt([node('Cart', 5, 1, 9), node('total', 6, 2, 4), node('sum', 13, 3, 3)], lines, 'go')?.name).toBe('total'))

  it('is null outside a callable', () => expect(explainTargetAt([node('Cart', 5, 1, 9)], lines, 'go')).toBeNull())

  it('describes the declaration', () =>
    expect(explainTargetAt([node('total', 12, 2, 4)], lines, 'go')).toEqual(target))

  it('names methods and constructors', () => {
    expect(explainTargetAt([node('total', 6, 2, 4)], lines, 'go')?.kind).toBe('method')
    expect(explainTargetAt([node('Cart', 9, 2, 4)], lines, 'go')?.kind).toBe('constructor')
  })
})

describe('explainTargetAt in TypeScript', () => {
  const source = [
    'export const ship = (lines: Line[]) => {',
    '  return lines.filter((line) => line.on)',
    '}',
    'class Cart {',
    '  add = async () => {',
    '    await save()',
    '  }',
    '  size = 3',
    '}',
    'export const Card = memo(() => {',
    '  return null',
    '})',
  ]
  const at = (name: string, kind: number, startLine: number, endLine: number, startColumn = 14): GoIDESymbolNode => ({
    ...node(name, kind, startLine, endLine),
    selectionRange: { startLine, startColumn, endLine: startLine, endColumn: startColumn + name.length },
  })
  const ship = at('ship', 14, 1, 3)
  const callback = at('lines.filter() callback', 12, 2, 2, 23)

  it('takes the constant, field or wrapped component that holds a function', () => {
    expect(explainTargetAt([ship], source, 'typescript')).toMatchObject({ name: 'ship', kind: 'function', line: 1, column: 14, startLine: 1, endLine: 3 })
    expect(explainTargetAt([at('Cart', 5, 4, 9, 7), at('add', 7, 5, 7, 3)], source, 'typescript')).toMatchObject({ name: 'add', kind: 'method' })
    expect(explainTargetAt([at('Card', 14, 10, 12), at('memo() callback', 12, 10, 12, 26)], source, 'javascript')).toMatchObject({ name: 'Card', kind: 'function' })
  })

  it('shows the enclosing named function inside a callback', () => {
    expect(explainTargetAt([ship, callback], source, 'typescript')?.name).toBe('ship')
    expect(explainTargetAt([callback], source, 'typescript')).toBeNull()
  })

  it('leaves plain values out, and every variable of other languages', () => {
    expect(explainTargetAt([at('Cart', 5, 4, 9, 7), at('size', 7, 8, 8, 3)], source, 'typescript')).toBeNull()
    expect(explainTargetAt([ship], source, 'go')).toBeNull()
  })
})

describe('explainKey', () => {
  const scoped = { ...target, scope: 'Cart#0/total#0' }

  it('keeps the key when the function only moves', () =>
    expect(explainKey('/p', 'a.go', scoped)).toBe(explainKey('/p', 'a.go', { ...scoped, line: 90, startLine: 90, endLine: 92 })))

  it('separates identical functions with the same name', () =>
    expect(explainKey('/p', 'a.go', { ...scoped, scope: 'Order#0/total#0' })).not.toBe(explainKey('/p', 'a.go', scoped)))

  it('changes the key with the body, file or project', () => {
    const key = explainKey('/p', 'a.go', scoped)
    expect(explainKey('/p', 'a.go', { ...scoped, body: scoped.body + ' ' })).not.toBe(key)
    expect(explainKey('/p', 'b.go', scoped)).not.toBe(key)
    expect(explainKey('/q', 'a.go', scoped)).not.toBe(key)
  })
})
