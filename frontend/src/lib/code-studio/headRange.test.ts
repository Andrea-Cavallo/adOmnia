import { describe, expect, it } from 'vitest'
import { headRange } from './headRange'

const text = (...lines: string[]) => lines.join('\n') + '\n'
const head = text('package shop', '', 'func Add() {', '\tadd()', '}', '', 'func Sub() {', '\tsub()', '}')

describe('headRange', () => {
  it('keeps the range of an unchanged file, whatever its line endings', () => {
    expect(headRange(head, head, 7, 9)).toEqual({ start: 7, end: 9 })
    expect(headRange(head.replace(/\n/g, '\r\n'), head, 7, 9)).toEqual({ start: 7, end: 9 })
    expect(headRange(head, head.replace(/\n/g, '\r\n'), 7, 9)).toEqual({ start: 7, end: 9 })
  })

  it('follows lines added and removed above', () => {
    expect(headRange(head, `// one\n// two\n${head}`, 9, 11)).toEqual({ start: 7, end: 9 })
    expect(headRange(head, text('package shop', '', 'func Sub() {', '\tsub()', '}'), 3, 5)).toEqual({ start: 7, end: 9 })
  })

  it('keeps the history of an edited function', () => {
    const grown = text('package shop', '', 'func Add() {', '\tadd()', '\tmore()', '\tagain()', '}', '', 'func Sub() {', '\tsub()', '}')
    expect(headRange(head, grown, 3, 7)).toEqual({ start: 3, end: 5 })
    expect(headRange(head, head.replace('func Sub()', 'func Sub(a int)'), 7, 9)).toEqual({ start: 7, end: 9 })
    expect(headRange(head, head.replace('\tsub()', '\tother()'), 7, 9)).toEqual({ start: 7, end: 9 })
  })

  it('does not reach a function deleted right after an edited one', () =>
    expect(headRange(head, text('package shop', '', 'func Add() {', '\tedited()', '}'), 3, 5)).toEqual({ start: 3, end: 5 }))

  it('is null for a function absent from HEAD', () => {
    const added = text('package shop', '', 'func Add() {', '\tadd()', '}', '', 'func New() {', '\tfresh()', '}', '', 'func Sub() {', '\tsub()', '}')
    expect(headRange(head, added, 7, 9)).toBeNull()
    expect(headRange('', head, 3, 5)).toBeNull()
  })

  it('does not take a shared brace as proof of history', () =>
    // Sub è stata sostituita: di New esiste in HEAD solo la parentesi finale.
    expect(headRange(head, head.replace('func Sub() {\n\tsub()', 'func New() {\n\tfresh()'), 7, 9)).toBeNull())
})
