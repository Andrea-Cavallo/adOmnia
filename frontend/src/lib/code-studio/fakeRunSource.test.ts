import { expect, it } from 'vitest'
import type { GoIDESymbolNode } from '@/lib/code-studio-lsp-api'
import { currentLine, locateCode, relocateTarget, targetByScope, wholeLines } from './fakeRunSource'
import type { ScopedExplainTarget } from './explainTarget'

const body = 'func Add() {\n}'
const target: ScopedExplainTarget = { name: 'Add', scope: 'Add#0', kind: 'function', line: 1, column: 6, startLine: 1, endLine: 2, body }

it('finds code as whole lines, nearest first', () => {
  expect(locateCode(body, body, 1)).toBe(1)
  expect(locateCode(`a\r\n\r\nfunc Add() {\r\n}\r\n`, body, 1)).toBe(3)
  expect(locateCode(`${body}\nx\n${body}\n`, body, 5)).toBe(4)
  expect(locateCode(`${body}()`, body, 1)).toBeNull()
  expect(locateCode('const f = () => x.trim()', 'const f = () => x', 1)).toBeNull()
})

it('follows a function moved by edits around it, not one that changed', () => {
  expect(relocateTarget(target, `// new\n${body}\n`)).toMatchObject({ line: 2, startLine: 2, endLine: 3 })
  expect(relocateTarget(target, body)).toBe(target)
  expect(relocateTarget(target, 'func Add() {\n\tx()\n}')).toBeNull()
})

it('reads whole lines only when the buffer says the same', () => {
  expect(wholeLines('x\nfunc Add() {\n} // end\n', body, 2)).toBe('func Add() {\n} // end')
  expect(wholeLines('x\nfunc Edited() {\n}', body, 2)).toBeNull()
})

it('maps a line of the code that was read to its line now', () => {
  const source = { path: 'a.go', name: 'Add', startLine: 1, code: body }
  expect(currentLine(`x\n${body}`, source, 2)).toBe(3)
  expect(currentLine('x', source, 2)).toBeNull()
})

it('finds an edited function by its scope', () => {
  const node = (name: string, startLine: number, endLine: number, children: GoIDESymbolNode[] = []) => ({
    name, kind: 12, children, range: { startLine, startColumn: 1, endLine, endColumn: 2 }, selectionRange: { startLine, startColumn: 6, endLine: startLine, endColumn: 9 },
  }) as GoIDESymbolNode
  const buffer = 'func a/b() {\n\tAdd() {\n\t\tnew()\n\t}\n}\n'
  const symbols = [node('a/b', 1, 5, [node('Add', 2, 4)])]
  expect(targetByScope(symbols, 'a/b#0/Add#0', buffer, 'go')).toMatchObject({ name: 'Add', startLine: 2, scope: 'a/b#0/Add#0', body: '\tAdd() {\n\t\tnew()\n\t}' })
  expect(targetByScope(symbols, 'Gone#0', buffer, 'go')).toBeNull()
})
