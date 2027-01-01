import { describe, expect, it } from 'vitest'
import { isJsCallback, isJsFunctionValue } from './jsFunctionSymbols'

describe('isJsFunctionValue', () => {
  it.each([
    'f = () => {}', 'f = a => a', 'f = async (a, b) => {\n  return a\n}', 'f = async a => a',
    'f = <T,>(a: T): Promise<T> => a', 'f = async <T extends { a: () => void }>(\n  a: T,\n): Promise<T> => {\n}',
    'f: (a: number) => void = (a) => {}', 'f: Record<string, () => void> | null = (a = ")") => {}', 'f: Handler = e => e',
    'f = function () {}', 'f = async function* named() {}', 'f = function\n() {}', 'f = /* why */ () => 1', 'f = // why\n  () => 1',
    'f? = () => 1', 'f! = () => 1', "f = ({ a = '}' }, [b]) => a", 'f = (a: number) => (b: number) => a + b',
    'f = memo(() => {})', 'f = React.memo(function Card() {})', 'f = forwardRef<HTMLDivElement, Props>((props, ref) => null)',
    'f = memo(forwardRef((props, ref) => null))', 'f = useCallback(async () => {}, [])',
  ])('accepts %j', (text) => expect(isJsFunctionValue('f', text)).toBe(true))

  it.each([
    'f = 3', 'f', 'f: () => void', 'f?: (a: string) => void', 'f = a', 'f = a === b', 'f = g(() => 1)', 'f = [1].map((n) => n)', 'f = [() => 1]', 'f = { go: () => 1 }',
    'f = (() => 1)()', 'f = (a + b) * 2', 'f = on ? () => 1 : () => 2', 'f = (on) ? () => 1 : () => 2', "f = '() => 1'", 'f = `=> ${() => 1}`',
    'f = functionName', 'f = asyncTask', 'f = memo(Card)', 'f = memo', 'f = useMemo(() => 1, [])', 'f = new Map<string, () => void>()', 'f = ', 'f = (', 'f = () /* => */',
  ])('refuses %j', (text) => expect(isJsFunctionValue('f', text)).toBe(false))

  it('skips the name, whatever it contains', () => {
    expect(isJsFunctionValue("'a = b'", "'a = b' = () => 1")).toBe(true)
    expect(isJsFunctionValue('f', 'g = () => 1')).toBe(false)
  })
})

it('recognises the names the server gives to callbacks', () => {
  expect(isJsCallback('lines.filter() callback')).toBe(true)
  expect(isJsCallback('callback')).toBe(false)
})
