import { describe, expect, it } from 'vitest'
import { codeLines, parseHttpInput, parseInputs, parseTrace } from './fakeRunParse'
import type { FakeRunContext, FakeRunStep } from './fakeRunTypes'

const context: FakeRunContext = {
  language: 'go',
  target: { path: 'a.go', name: 'Quote', startLine: 10, code: 'l10\nl11\nl12\n' },
  called: [{ path: 'b.go', name: 'VAT', startLine: 5, code: 'l5\r\nl6' }, { path: 'a.go', name: 'helper', startLine: 30, code: 'l30' }],
  declared: [],
  unread: ['db.Query'],
}

const step = (over: Partial<Record<keyof FakeRunStep, unknown>> = {}) => ({
  path: 'a.go', line: 11, function: 'Quote', note: 'Adds the tax.',
  stack: [{ function: 'Quote', path: 'a.go', line: 11 }], variables: [{ name: 'tax', value: '2.2' }],
  ...over,
})
const answer = (over: Record<string, unknown> = {}) => JSON.stringify({ steps: [step()], returns: ['12.2', 'nil'], panic: null, assumptions: ['Country is IT'], ...over })

describe('parseTrace', () => {
  const expected = { steps: [step()], returns: ['12.2', 'nil'], panic: null, assumptions: ['Country is IT', 'Not read: db.Query'] }

  it('parses a bare answer and a fenced one', () => {
    expect(parseTrace(answer(), context)).toEqual(expected)
    expect(parseTrace(`\`\`\`json\n${answer()}\n\`\`\``, context)).toEqual(expected)
    expect(parseTrace(`Here it is:\n\n\`\`\`\n${answer()}\n\`\`\`\n`, context)).toEqual(expected)
  })

  it.each(['', 'Sure!', '{broken', '[]', 'null', '"text"', '{}', '```json\n{\n```'])('rejects %j', (text) => {
    expect(parseTrace(text, context)).toBeNull()
  })

  it('drops steps on files or lines that were not sent', () => {
    const steps = [
      step({ path: 'c.go' }), step({ line: 9 }), step({ line: 13 }), step({ line: 11.5 }), step({ path: 'b.go', line: 7, stack: [] }),
      step({ path: 'b.go', line: 6, stack: [] }), step({ line: 30 }),
    ]
    expect(parseTrace(answer({ steps }), context)?.steps.map((s) => `${s.path}:${s.line}`)).toEqual(['b.go:6', 'a.go:30'])
  })

  it('drops a step with a field of the wrong type', () => {
    const steps = [
      null, 'x', step({ line: '11' }), step({ path: 1 }), step({ function: null }), step({ note: 2 }), step({ stack: 'x' }),
      step({ variables: {} }), step({ variables: [{ name: 'a', value: {} }] }), step({ stack: [null] }), step({ note: 'good' }),
    ]
    expect(parseTrace(answer({ steps }), context)?.steps.map((s) => s.note)).toEqual(['good'])
  })

  it('drops only the stack frame that is outside the sent code', () => {
    const frame = { function: 'Quote', path: 'a.go', line: 11 }
    const stack = [frame, { function: 'x', path: 'c.go', line: 1 }, { function: 'y', path: 'a.go', line: 99 }]
    expect(parseTrace(answer({ steps: [step({ stack })] }), context)?.steps[0].stack).toEqual([frame])
    expect(parseTrace(answer({ steps: [step({ stack: [{ function: 1, path: 'a.go', line: 11 }] })] }), context)).toBeNull()
  })

  it('accepts values written without quotes, and a step without a stack', () => {
    const variables = [{ name: 'n', value: 2.5 }, { name: 'ok', value: false }, { name: 'err', value: null }]
    const text = JSON.stringify({ ...JSON.parse(answer({ returns: [12, true, null] })), steps: [{ ...step({ variables } as object), stack: undefined }] })
    const parsed = parseTrace(text, context)
    expect(parsed?.steps[0]).toMatchObject({ stack: [], variables: [{ value: '2.5' }, { value: 'false' }, { value: 'nil' }] })
    expect(parsed?.returns).toEqual(['12', 'true', 'nil'])
    expect(parseTrace(text, { ...context, language: 'python' })?.returns[2]).toBe('None')
    expect(parseTrace(answer({ returns: [200, null] }), context, true)?.returns).toEqual(['200', ''])
  })

  it('never changes a long number', () => {
    const text = answer({ returns: ['LONG', 'the id 9007199254740993 stays'] }).replace('"LONG"', '9007199254740993')
    expect(parseTrace(text, context)?.returns).toEqual(['9007199254740993', 'the id 9007199254740993 stays'])
    expect(parseTrace(text.replace('9007199254740993', '1e999'), context)).toBeNull()
  })

  it('keeps only the known fields', () => {
    const parsed = parseTrace(answer({ steps: [step({ extra: 'x' } as object)] }), context)
    expect(parsed?.steps).toEqual([step()])
  })

  it('has no trace without a valid step or a result', () => {
    expect(parseTrace(answer({ steps: [] }), context)).toBeNull()
    expect(parseTrace(answer({ steps: [step({ path: 'c.go' })] }), context)).toBeNull()
    expect(parseTrace(answer({ steps: 'x' }), context)).toBeNull()
    expect(parseTrace(answer({ returns: undefined }), context)).toBeNull()
    expect(parseTrace(answer({ returns: '12' }), context)).toBeNull()
    expect(parseTrace(answer({ returns: [[12]] }), context)).toBeNull()
    expect(parseTrace(answer({ returns: [{ a: 1 }] }), context)).toBeNull()
    expect(parseTrace(answer({ panic: 1 }), context)).toBeNull()
  })

  it('accepts a function that returns nothing', () => {
    expect(parseTrace(answer({ returns: [] }), context)?.returns).toEqual([])
  })

  it('reads a panic, with no return values', () => {
    const parsed = parseTrace(answer({ panic: 'index out of range', returns: undefined }), context)
    expect(parsed).toMatchObject({ panic: 'index out of range', returns: [] })
    expect(parseTrace(answer({ panic: 'boom' }), context)?.returns).toEqual([])
  })

  it('cuts after 60 steps and says so', () => {
    const many = (count: number) => parseTrace(answer({ steps: Array.from({ length: count }, () => step()) }), context)
    expect(many(60)?.assumptions).not.toContain('The trace was cut after 60 steps')
    expect(many(61)?.steps).toHaveLength(60)
    expect(many(61)?.assumptions).toContain('The trace was cut after 60 steps')
  })

  it('adds the unread functions whatever the AI says, once', () => {
    expect(parseTrace(answer({ assumptions: undefined }), context)?.assumptions).toEqual(['Not read: db.Query'])
    expect(parseTrace(answer({ assumptions: ['Not read: db.Query', ' '] }), context)?.assumptions).toEqual(['Not read: db.Query'])
  })
})

describe('parseTrace assumptions of another shape', () => {
  const claimed = (assumptions: unknown) => parseTrace(answer({ assumptions }), context)?.assumptions.filter((item) => !item.startsWith('Not read'))
  const unreadable = 'Some assumptions could not be read'

  it.each<[unknown, string[]]>([
    ['Country is IT', ['Country is IT']],
    ['  ', []],
    [null, []],
    [{ text: 'A' }, ['A']],
    [[{ assumption: 'B' }, { description: 'C' }, { note: 'D' }, 'E'], ['B', 'C', 'D', 'E']],
    [{ country: 'IT' }, [unreadable]],
    [3, [unreadable]],
    [true, [unreadable]],
    [['A', 3, ['B'], { x: 1 }], ['A', unreadable]],
  ])('reads %j', (shape, expected) => expect(claimed(shape)).toEqual(expected))
})

describe('parseTrace around the JSON', () => {
  const parsed = (text: string) => parseTrace(text, context)?.returns
  const ok = ['12.2', 'nil']

  it('tries every fenced block and accepts an uppercase tag', () => {
    expect(parsed(`\`\`\`go\nfunc f() {}\n\`\`\`\n\nResult:\n\`\`\`JSON\n${answer()}\n\`\`\``)).toEqual(ok)
    expect(parsed(`\`\`\`json\n{"example": 1}\n\`\`\`\n\`\`\`json\n${answer()}\n\`\`\``)).toEqual(ok)
  })

  it('accepts one object with prose around it', () => {
    expect(parsed(`Here is the "trace": ${answer({ returns: ok, assumptions: ['a } brace \\" {'] })} Hope it helps.`)).toEqual(ok)
  })

  it('rejects prose that is ambiguous or cut, and an array', () => {
    expect(parsed(`One: ${answer()} Two: ${answer()}`)).toBeUndefined()
    expect(parsed(`Here: ${answer().slice(0, -1)}`)).toBeUndefined()
    expect(parsed(`[${answer()}]`)).toBeUndefined()
    expect(parsed(`{broken, "inner": ${answer()}}`)).toBeUndefined()
  })
})

describe('parseTrace size limits', () => {
  const one = (over: Record<string, unknown>) => parseTrace(answer({ steps: [step(over)] }), context)
  const frame = { function: 'Quote', path: 'a.go', line: 11 }

  it('marks a cut text with an ellipsis', () => {
    const long = 'x'.repeat(5000)
    const parsed = one({ note: long, function: long, variables: [{ name: long, value: long }], stack: [{ ...frame, function: long }] })
    const first = parsed!.steps[0]
    for (const [text, max] of [[first.note, 1000], [first.function, 200], [first.variables[0].name, 200], [first.variables[0].value, 2000], [first.stack[0].function, 200]] as const) {
      expect(text).toHaveLength(max)
      expect(text.endsWith('\u2026')).toBe(true)
    }
    const assumption = parseTrace(answer({ assumptions: [long] }), context)!.assumptions[0]
    expect(assumption).toHaveLength(500)
    expect(assumption.endsWith('\u2026')).toBe(true)
  })

  it('states every cut list', () => {
    const parsed = one({
      stack: Array.from({ length: 31 }, () => frame),
      variables: Array.from({ length: 51 }, (_, i) => ({ name: `v${i}`, value: '1' })),
    })!
    expect(parsed.steps[0].stack).toHaveLength(30)
    expect(parsed.steps[0].variables).toHaveLength(50)
    expect(parsed.assumptions).toEqual(expect.arrayContaining(['Some stack frames were left out', 'Some variables were left out']))
    const many = parseTrace(answer({ assumptions: Array.from({ length: 31 }, (_, i) => `a${i}`) }), context)!
    expect(many.assumptions).toEqual([...Array.from({ length: 30 }, (_, i) => `a${i}`), 'Some assumptions were left out', 'Not read: db.Query'])
  })

  it('keeps returns and panic whole, or has no trace', () => {
    const limit = 'x'.repeat(100_000)
    expect(parseTrace(answer({ returns: [limit] }), context)?.returns).toEqual([limit])
    expect(parseTrace(answer({ returns: [`${limit}x`] }), context)).toBeNull()
    expect(parseTrace(answer({ returns: Array.from({ length: 21 }, () => '1') }), context)).toBeNull()
    expect(parseTrace(answer({ panic: `${limit}x` }), context)).toBeNull()
  })
})

describe('parseTrace of a handler', () => {
  const handler = (over: Record<string, unknown>) => parseTrace(answer(over), context, true)

  it('needs a numeric status and a body', () => {
    expect(handler({ returns: ['200', '{}'] })?.returns).toEqual(['200', '{}'])
    expect(handler({ panic: 'boom' })?.panic).toBe('boom')
    for (const returns of [[], ['200'], ['200', '{}', 'nil'], ['OK', '{}'], ['http.StatusOK', ''], ['20', '']]) {
      expect(handler({ returns })).toBeNull()
    }
    expect(parseTrace(answer({ returns: ['OK'] }), context)).not.toBeNull()
  })
})

describe('codeLines', () => {
  it('splits on both line endings and ignores the final ones', () => {
    expect(codeLines('a\r\n\nb\n\r\n')).toEqual(['a', '', 'b'])
    expect(codeLines('a')).toEqual(['a'])
  })
})

describe('parseInputs', () => {
  it('parses bare and fenced answers', () => {
    const inputs = [{ name: 'receiver', type: '*Shop', value: '&Shop{}' }]
    expect(parseInputs(JSON.stringify({ inputs }))).toEqual(inputs)
    expect(parseInputs(`\`\`\`json\n${JSON.stringify({ inputs })}\n\`\`\``)).toEqual(inputs)
    expect(parseInputs('{"inputs":[]}')).toEqual([])
  })

  it('reads plain values, and leaves the others empty for the user', () => {
    expect(parseInputs('{"inputs":[{"name":"n","type":"int","value":5},{"name":"m","type":"int"},{"name":"o","type":"T","value":{}},{"name":"p","type":"*T","value":null}]}')?.map(({ value }) => value))
      .toEqual(['5', '', '', ''])
  })

  it.each(['', 'no', '{}', '{"inputs":{}}', '{"inputs":[null]}', '{"inputs":[{"name":1,"type":"int","value":"1"}]}', '{"inputs":[{"name":"n","value":"1"}]}', '{"inputs":[{"name":"","type":"int"}]}'])(
    'rejects %j', (text) => expect(parseInputs(text)).toBeNull())
})

describe('parseHttpInput', () => {
  const request = { method: 'POST', path: '/orders?x=1', headers: { 'Content-Type': 'application/json' }, body: '{}' }

  it.each(['/\\evil.com', '/a\\b', '/a\nb', '/a\u0000', '/a\u007f', '//x'])('rejects the path %j', (path) => {
    expect(parseHttpInput(JSON.stringify({ ...request, path }))).toBeNull()
  })

  it('has size limits on inputs and requests', () => {
    const long = 'x'.repeat(100_001)
    expect(parseInputs(JSON.stringify({ inputs: [{ name: 'n', type: 't', value: long }] }))).toEqual([{ name: 'n', type: 't', value: '' }])
    expect(parseHttpInput(JSON.stringify({ ...request, body: long }))).toBeNull()
  })

  it('limits the number of headers and the length of their names', () => {
    const headers = (count: number, name = 'h') => Object.fromEntries(Array.from({ length: count }, (_, i) => [`${name}${i}`, 'v']))
    const parsed = (value: Record<string, string>) => parseHttpInput(JSON.stringify({ ...request, headers: value }))
    expect(parsed(headers(50))).not.toBeNull()
    expect(parsed(headers(51))).toBeNull()
    expect(parsed({ ['n'.repeat(200)]: 'v' })).not.toBeNull()
    expect(parsed({ ['n'.repeat(201)]: 'v' })).toBeNull()
  })

  it('parses a request, with optional headers and body', () => {
    expect(parseHttpInput(JSON.stringify({ ...request, headers: { 'X-Count': 2 }, body: null }))).toMatchObject({ headers: { 'X-Count': '2' }, body: '' })
    expect(parseHttpInput(JSON.stringify(request))).toEqual(request)
    expect(parseHttpInput('```json\n{"method":"get","path":"/"}\n```')).toEqual({ method: 'GET', path: '/', headers: {}, body: '' })
  })

  it.each([
    { method: 1 }, { method: 'GET /' }, { path: 'http://example.com/x' }, { path: '//example.com' }, { path: undefined },
    { headers: [] }, { headers: { a: [1] } }, { body: { qty: 1 } },
  ])('rejects %j', (over) => expect(parseHttpInput(JSON.stringify({ ...request, ...over }))).toBeNull())

  it('rejects text that is not JSON', () => expect(parseHttpInput('POST /orders')).toBeNull())
})
