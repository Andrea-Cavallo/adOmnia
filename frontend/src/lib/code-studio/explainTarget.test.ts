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
    expect(explainTargetAt([node('Cart', 5, 1, 9), node('total', 6, 2, 4), node('sum', 13, 3, 3)], lines)?.name).toBe('total'))

  it('is null outside a callable', () => expect(explainTargetAt([node('Cart', 5, 1, 9)], lines)).toBeNull())

  it('describes the declaration', () =>
    expect(explainTargetAt([node('total', 12, 2, 4)], lines)).toEqual(target))

  it('names methods and constructors', () => {
    expect(explainTargetAt([node('total', 6, 2, 4)], lines)?.kind).toBe('method')
    expect(explainTargetAt([node('Cart', 9, 2, 4)], lines)?.kind).toBe('constructor')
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
