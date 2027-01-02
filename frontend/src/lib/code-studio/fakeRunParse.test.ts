import { describe, expect, it } from 'vitest'
import { parseHttpInput, parseInputs, parseTrace } from './fakeRunParse'
import type { FakeRunContext, FakeRunStep } from './fakeRunTypes'

const context: FakeRunContext = {
  language: 'go',
  target: { path: 'a.go', name: 'Quote', startLine: 10, code: 'l10\nl11\nl12\n' },
  called: [{ path: 'b.go', name: 'VAT', startLine: 5, code: 'l5\r\nl6' }, { path: 'a.go', name: 'helper', startLine: 30, code: 'l30' }],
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
      step({ stack: [{ function: 'x', path: 'c.go', line: 1 }] }),
      step({ path: 'b.go', line: 6, stack: [] }), step({ line: 30 }),
    ]
    expect(parseTrace(answer({ steps }), context)?.steps.map((s) => `${s.path}:${s.line}`)).toEqual(['b.go:6', 'a.go:30'])
  })

  it('drops a step with a field of the wrong type', () => {
    const steps = [
      null, 'x', step({ line: '11' }), step({ path: 1 }), step({ function: null }), step({ note: 2 }), step({ stack: 'x' }),
      step({ variables: {} }), step({ variables: [{ name: 'a', value: 1 }] }), step({ stack: [null] }), step({ note: 'good' }),
    ]
    expect(parseTrace(answer({ steps }), context)?.steps.map((s) => s.note)).toEqual(['good'])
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
    expect(parseTrace(answer({ returns: [12] }), context)).toBeNull()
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
    expect(parseTrace(answer({ assumptions: ['Not read: db.Query', 3, ' '] }), context)?.assumptions).toEqual(['Not read: db.Query'])
  })
})

describe('parseInputs', () => {
  it('parses bare and fenced answers', () => {
    const inputs = [{ name: 'receiver', type: '*Shop', value: '&Shop{}' }]
    expect(parseInputs(JSON.stringify({ inputs }))).toEqual(inputs)
    expect(parseInputs(`\`\`\`json\n${JSON.stringify({ inputs })}\n\`\`\``)).toEqual(inputs)
    expect(parseInputs('{"inputs":[]}')).toEqual([])
  })

  it('leaves a value that is not text empty for the user', () => {
    expect(parseInputs('{"inputs":[{"name":"n","type":"int","value":5},{"name":"m","type":"int"}]}'))
      .toEqual([{ name: 'n', type: 'int', value: '' }, { name: 'm', type: 'int', value: '' }])
  })

  it.each(['', 'no', '{}', '{"inputs":{}}', '{"inputs":[null]}', '{"inputs":[{"name":1,"type":"int","value":"1"}]}', '{"inputs":[{"name":"n","value":"1"}]}', '{"inputs":[{"name":"","type":"int"}]}'])(
    'rejects %j', (text) => expect(parseInputs(text)).toBeNull())
})

describe('parseHttpInput', () => {
  const request = { method: 'POST', path: '/orders?x=1', headers: { 'Content-Type': 'application/json' }, body: '{}' }

  it('parses a request, with optional headers and body', () => {
    expect(parseHttpInput(JSON.stringify(request))).toEqual(request)
    expect(parseHttpInput('```json\n{"method":"get","path":"/"}\n```')).toEqual({ method: 'GET', path: '/', headers: {}, body: '' })
  })

  it.each([
    { method: 1 }, { method: 'GET /' }, { path: 'http://example.com/x' }, { path: '//example.com' }, { path: undefined },
    { headers: [] }, { headers: { a: 1 } }, { body: { qty: 1 } },
  ])('rejects %j', (over) => expect(parseHttpInput(JSON.stringify({ ...request, ...over }))).toBeNull())

  it('rejects text that is not JSON', () => expect(parseHttpInput('POST /orders')).toBeNull())
})
