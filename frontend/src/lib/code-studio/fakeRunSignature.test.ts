import { describe, expect, it } from 'vitest'
import type { ExplainTarget } from './explainTarget'
import { alignInputs, keepValues, sameSignature, signatureInputs } from './fakeRunSignature'

/** La funzione con il nome alla prima occorrenza di name. */
function target(name: string, body: string): ExplainTarget {
  const lines = body.split('\n')
  const first = lines.findIndex((line) => line.includes(name))
  return { name, kind: 'function', line: 10 + first, column: lines[first].indexOf(name) + 1, startLine: 10, endLine: 9 + lines.length, body }
}
const fields = (language: string, name: string, body: string) => signatureInputs(target(name, body), language)?.map((input) => `${input.name}|${input.type}`) ?? null

describe('signatureInputs', () => {
  it.each([
    ['go', 'Add', 'func Add(a, b int, name string) int {\n}', ['a|int', 'b|int', 'name|string']],
    ['go', 'Quote', 'func (s *Shop) Quote(ctx context.Context, f func(a, b int) error, rest ...Order) {}', ['receiver|*Shop', 'ctx|context.Context', 'f|func(a, b int) error', 'rest|...Order']],
    ['go', 'Push', 'func (Stack[T]) Push(int, chan string) {}', ['receiver|Stack[T]', 'arg1|int', 'arg2|chan string']],
    ['go', 'Map', 'func Map[K comparable, V any](\n\tm map[K]V, // the map, all of it\n\tout chan<- V,\n) {}', ['m|map[K]V', 'out|chan<- V']],
    ['go', 'Now', 'func Now() int { return f(1) }', []],
    ['java', 'total', '@GetMapping("/x")\npublic <T> int total(@Param("a, b") final Map<String, Integer> m, String... names) {}', ['m|Map<String, Integer>', 'names|String...']],
    ['typescript', 'total', 'export const total = async <T,>({ a, b }: Props, cb?: (x: number) => void, n = 1): Promise<void> => {}', ['{ a, b }|Props', 'cb|(x: number) => void', 'n|']],
    ['javascript', 'twice', 'const twice = x => x * 2', ['x|']],
    ['python', 'pay', 'def pay(self, amount: float = 1.0, *, note="a, )", **extra):  # (x\n    pass', ['receiver|', 'amount|float', 'note|', 'extra|']],
    ['rust', 'get', "fn get<'a>(&'a mut self, key: &'a str, n: Vec<u8>) -> u8 {}", ['receiver|', "key|&'a str", 'n|Vec<u8>']],
    ['typescript', 'foo', "function foo(url = 'http://x', retries: number) {}", ['url|', 'retries|number']],
    ['typescript', 'foo', 'function foo(a = (1 > 2), b: string = "x,y", c = `,)`, d = \')\') {}', ['a|', 'b|string', 'c|', 'd|']],
    ['typescript', 'foo', 'foo(this: Shop, @Param("a, b") id: string, @Body() dto: Dto, private readonly n = new Map<string, number>()) {}', ['id|string', 'dto|Dto', 'n|']],
    ['java', 'foo', 'void foo(int x[], @Pattern(regexp = "(a|b)") String c, char d) {}', ['x|int[]', 'c|String', 'd|char']],
    ['cpp', 'foo', 'void foo(void (*cb)(int), const std::string &s, int n = 3) {}', ['cb|void (*)(int)', 's|const std::string &', 'n|int']],
    ['cpp', 'foo', 'void foo(struct Foo f, const std::vector<int>& v, unsigned long n) {}', ['f|struct Foo', 'v|const std::vector<int>&', 'n|unsigned long']],
    ['c', 'foo', 'int foo(void) {}', []],
    ['python', 'foo', 'def foo(a="""x, ) # "quoted" """, b: str = \'#\', c=\'\'\',)\'\'\'): pass', ['a|', 'b|str', 'c|']],
  ])('reads %s %s', (language, name, body, expected) => expect(fields(language, name, body)).toEqual(expected))

  it.each([
    ['typescript', 'function foo(a = x < 3, b = y > 4) {}'],
    ['typescript', 'function foo(a = /[,)]/, b: string) {}'],
    ['typescript', 'function foo(a = x<y, b = z>w) {}'],
    ['typescript', "function foo(a = 'open, b) {}"],
    ['c', 'int foo(int, char *name);'],
    ['c', 'int foo(char *format, ...) {}'],
    ['go', 'func foo(a int,, b int) {}'],
    ['python', 'def foo(key=lambda a, b: a, c=1): pass'],
    ['cpp', 'void foo(std::string, int n) {}'],
    ['cpp', 'void foo(struct Foo, int n) {}'],
    ['cpp', 'void foo(const Foo, int n) {}'],
    ['cpp', 'void foo(const std::vector<int>&) {}'],
    ['cpp', 'void foo(unsigned wchar_t) {}'],
    ['cpp', 'void foo(Foo[3], int n) {}'],
    ['c', 'void foo(const Foo[3]) {}'],
  ])('gives up on the whole signature when a part is unreadable: %s %s', (language, body) => expect(fields(language, 'foo', body)).toBeNull())

  it('is null when there is no readable signature', () => {
    expect(fields('typescript', 'Card', 'const Card = memo(() => null)')).toBeNull()
    expect(fields('go', 'Add', 'func Add(a int')).toBeNull()
  })
})

describe('values of the fields', () => {
  const signature = [{ name: 'a', type: 'int', value: '' }, { name: 'b', type: 'int', value: '' }]
  const input = (name: string, value: string, type = 'int') => ({ name, type, value })

  it('takes proposed values by name, then by place, and leaves the missing ones empty', () => {
    expect(alignInputs(signature, [input('b', '2'), input('a', '1')]).map(({ value }) => value)).toEqual(['1', '2'])
    expect(alignInputs(signature, [input('x', '1'), input('y', '2')]).map(({ value }) => value)).toEqual(['1', '2'])
    expect(alignInputs(signature, [input('b', '2')]).map(({ value }) => value)).toEqual(['', '2'])
  })

  it('keeps only values of unchanged parameters', () =>
    expect(keepValues(signature, [input('a', '1'), input('b', '"x"', 'string')]).map(({ value }) => value)).toEqual(['1', '']))

  it('compares names and types, not values', () => {
    expect(sameSignature(signature, [input('a', '9'), input('b', '8')])).toBe(true)
    expect(sameSignature(signature, [input('a', ''), input('b', '', 'string')])).toBe(false)
    expect(sameSignature(signature, null)).toBe(false)
    expect(sameSignature([], null)).toBe(false)
    expect(sameSignature(null, null)).toBe(true)
  })
})
