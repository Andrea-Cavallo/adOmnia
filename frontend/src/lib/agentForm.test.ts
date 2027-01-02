import { describe, expect, it } from 'vitest'
import { agentFormContent, agentFormFields } from './agentForm'

describe('agent question form', () => {
  it('reads every kind of field in the order of the agent, with its preset', () => {
    const fields = agentFormFields({ required: ['n'], properties: {
      z: { type: 'string', title: 'Name', default: 'x' },
      pick: { type: 'string', enum: ['a', 'b'] },
      many: { type: 'array', items: { anyOf: [{ const: '1', title: 'One' }] }, default: ['1'] },
      yes: { type: 'boolean', default: true },
      n: { type: 'integer', minimum: 1, maximum: 5, default: 2 },
    } })
    expect(fields.map((field) => [field.key, field.kind, field.initial])).toEqual([['z', 'text', 'x'], ['pick', 'select', ''], ['many', 'multi', ['1']], ['yes', 'boolean', true], ['n', 'integer', '2']])
    expect(agentFormContent(fields, {})).toEqual({ content: { z: 'x', many: ['1'], yes: true, n: 2 } })
    expect(agentFormContent(fields, { n: '' })).toMatchObject({ field: 'n' })
    expect(agentFormContent(fields, { n: '1.5' })).toMatchObject({ error: 'Enter a whole number.' })
    expect(agentFormContent(fields, { n: '9' })).toMatchObject({ error: 'The highest value is 5.' })
  })
  it('survives a schema that is not one', () => {
    for (const schema of [null, 'x', [], { properties: 3 }, { properties: { a: null } }]) expect(() => agentFormContent(agentFormFields(schema), {})).not.toThrow()
  })
})
