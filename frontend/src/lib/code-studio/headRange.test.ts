import { describe, expect, it } from 'vitest'
import { headRange } from './headRange'

const text = (...lines: string[]) => lines.join('\n') + '\n'
const ADD = ['func Add() {', '\tadd()', '}']
const SUB = ['func Sub() {', '\tsub()', '}']
const head = text('package shop', '', ...ADD, '', ...SUB)

describe('headRange', () => {
  it('does not give a new function the lines of a neighbour with the same ending', () => {
    const load = ['func Load() error {', '\tif err := read(); err != nil {', '\t\treturn err', '\t}', '\treturn nil', '}']
    const before = text('package shop', '', 'import "os"', '', ...load)
    const after = text('package shop', '', 'import "io"', '', ...load, '', 'func Save() error {', '\twrite()', '\treturn nil', '}')
    expect(headRange(before, after, 12)).toBeNull()
    expect(headRange(before, after, 5)).toEqual({ start: 5, end: 10 })
  })

  it('follows the function when lines move above it', () => {
    expect(headRange(head, `// one\n// two\n${head}`, 9)).toEqual({ start: 7, end: 9 })
    expect(headRange(head, text('package shop', '', ...SUB), 3)).toEqual({ start: 7, end: 9 })
  })

  it('takes the whole function of HEAD when the body was edited', () =>
    expect(headRange(head, text('package shop', '', 'func Add() {', '\tone()', '\ttwo()', '\tthree()', '}', '', ...SUB), 3)).toEqual({ start: 3, end: 5 }))

  it('is null for a changed signature, a new function and a file absent from HEAD', () => {
    expect(headRange(head, head.replace('func Sub()', 'func Sub(a int)'), 7)).toBeNull()
    expect(headRange(head, `${head}\nfunc New() {\n\tsub()\n}\n`, 11)).toBeNull()
    expect(headRange('', head, 3)).toBeNull()
    expect(headRange(head, head, 2)).toBeNull()
    expect(headRange(head, head, 99)).toBeNull()
  })

  it('does not reach a neighbour deleted in the same edit', () =>
    expect(headRange(head, text('package shop', '', 'func Add() {', '\tedited()', '}'), 3)).toEqual({ start: 3, end: 5 }))

  it('tells identical declarations apart by what contains them', () => {
    const type = (name: string, body: string) => [`class ${name} {`, '  close() {', `    ${body}()`, '  }', '}']
    const two = text(...type('A', 'a'), ...type('B', 'b'))
    expect(headRange(two, `// note\n${two}`, 3)).toEqual({ start: 2, end: 4 })
    expect(headRange(two, `// note\n${two}`, 8)).toEqual({ start: 7, end: 9 })
    expect(headRange(two, text(...type('B', 'b')), 2)).toEqual({ start: 7, end: 9 })
    expect(headRange(text(...type('A', 'a')), two, 2)).toEqual({ start: 2, end: 4 })
    expect(headRange(text(...type('A', 'a')), two, 7)).toBeNull()
    expect(headRange(text(...type('A', 'a')), text(...type('B', 'b')), 2)).toBeNull()
    expect(headRange(text(...type('A', 'a')), text('class A {', '}', ...type('B', 'b')), 4)).toBeNull()
  })

  it('reads the container above a brace, a label or a comment', () => {
    const type = (name: string) => [`class ${name}`, '    : public Base', '{', '// note', 'public:', '    void close()', '    {', '        run();', '    }', '};']
    expect(headRange(text(...type('A')), text(...type('B')), 6)).toBeNull()
    expect(headRange(text(...type('A'), ...type('B')), text(...type('B')), 6)).toEqual({ start: 16, end: 19 })
  })

  it('tells identical declarations in the same container apart by order, only when none was added or removed', () => {
    const twice = text('class A {', '  close() {', '    a()', '  }', '  close() {', '    b()', '  }', '}')
    expect(headRange(twice, `// note\n${twice}`, 6)).toEqual({ start: 5, end: 7 })
    expect(headRange(twice, text('class A {', '  close() {', '    b()', '  }', '}'), 2)).toBeNull()
  })

  it.each([
    ['a Go signature on several lines', ['func Add(', '\ta int,', ') error {', '\tadd()', '}', '', ...SUB], 5],
    ['Go results on several lines', ['func Add(', '\ta int,', ') (', '\tn int,', ') { // named', '\tadd()', '} // Add', ...SUB], 7],
    ['a Python def followed by another', ['def add():', '    a = 1', '', '    return a', '', '', 'def sub():', '    pass'], 4],
    ['a Python signature on several lines', ['def add(', '    a,', ') -> int:', '    return a', '', 'def sub():'], 4],
    ['a brace on its own line', ['void add()', '{', '    run();', '}', '', 'void sub()', '{', '}'], 4],
    ['parameters and brace on their own lines', ['void add(', '    int a', ')', '{', '    run();', '}', 'void sub()'], 6],
    ['a function before a bare block', [...ADD, '{', '\tother()', '}'], 3],
    ['else at the level of the declaration', ['if ready {', '\ta()', '} else {', '\tb()', '}', ...SUB], 5],
    ['a Ruby method', ['def add', '  1', 'end', 'def sub', 'end'], 3],
    ['a Python block before a variable named end', ['if ready:', '    run()', 'end = 5', 'stop = 1'], 2],
    ['a Lua function closed by "end)"', ['add(function()', '  run()', 'end)', 'sub()'], 3],
    ['an arrow function', ['export const add = (a: number) => {', '  return a', '}', '', 'export const sub = () => {', '}'], 3],
    ['an arrow function with parameters on several lines', ['const add = async <T,>(', '  a: T,', '): Promise<T> => {', '  return a', '}', 'const sub = 1'], 5],
    ['an arrow function without braces', ['const add = (a: number) =>', '  a + 1', '', 'const sub = 1'], 2],
    ['a wrapped component', ['export const Card = forwardRef<HTMLDivElement, Props>((props, ref) => {', '  return null', '})', '', 'const sub = 1'], 3],
    ['a function on one line', ['func Add() int { return 1 }', 'func Sub() int { return 2 }'], 1],
    ['a function without a following line', ['func Add() {', '\tadd()', '}'], 3],
  ])('finds the end of %s', (_case, lines, end) => {
    const source = text(...lines)
    expect(headRange(source, source, 1)).toEqual({ start: 1, end })
  })

  it('leaves the closing brace of the class out of a method on one line', () => {
    const source = text('class A {', '  close() {}', '}')
    expect(headRange(source, source, 2)).toEqual({ start: 2, end: 2 })
  })

  it('ignores line endings and trailing spaces, not the indentation', () => {
    const windows = head.replace(/\n/g, '\r\n')
    expect(headRange(windows, head, 7)).toEqual({ start: 7, end: 9 })
    expect(headRange(head, windows, 7)).toEqual({ start: 7, end: 9 })
    expect(headRange(head, head.replace('func Sub() {', 'func Sub() {  '), 7)).toEqual({ start: 7, end: 9 })
    expect(headRange(head, head.replace('func Sub() {', '\tfunc Sub() {'), 7)).toBeNull()
  })
})
