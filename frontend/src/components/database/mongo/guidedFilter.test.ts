import { describe, expect, it } from 'vitest'
import { buildGuidedFilter, type FilterRule } from './guidedFilter'

const rule = (patch: Partial<FilterRule>): FilterRule => ({ id: '1', field: 'name', operator: 'eq', value: 'Alice', type: 'auto', ...patch })
describe('Mongo guided searches', () => {
  it('combines multiple constraints on the same field without overwriting either', () => {
    expect(JSON.parse(buildGuidedFilter([rule({ field: 'age', operator: 'gte', value: '18' }), rule({ field: 'age', operator: 'lt', value: '65' })], 'all'))).toEqual({ $and: [{ age: { $gte: 18 } }, { age: { $lt: 65 } }] })
  })
  it('combines alternatives and nested field paths', () => {
    expect(JSON.parse(buildGuidedFilter([rule({ field: 'address.city', value: 'Roma' }), rule({ field: 'active', value: 'true' })], 'any'))).toEqual({ $or: [{ 'address.city': 'Roma' }, { active: true }] })
  })
  it('treats text search as literal input, not executable regex', () => {
    expect(JSON.parse(buildGuidedFilter([rule({ operator: 'contains', value: 'a.*[x]' })], 'all'))).toEqual({ name: { $regex: 'a\\.\\*\\[x\\]', $options: 'i' } })
  })
  it('preserves leading-zero codes and explicitly selected text', () => {
    expect(JSON.parse(buildGuidedFilter([rule({ value: '00123' })], 'all'))).toEqual({ name: '00123' })
    expect(JSON.parse(buildGuidedFilter([rule({ value: '123', type: 'text' })], 'all'))).toEqual({ name: '123' })
  })
  it('supports missing fields and BSON types', () => {
    expect(JSON.parse(buildGuidedFilter([rule({ operator: 'missing' })], 'all'))).toEqual({ name: { $exists: false } })
    expect(JSON.parse(buildGuidedFilter([rule({ field: '_id', type: 'objectid', value: '507f1f77bcf86cd799439011' })], 'all'))).toEqual({ _id: { $oid: '507f1f77bcf86cd799439011' } })
    expect(JSON.parse(buildGuidedFilter([rule({ type: 'date', value: '2026-11-29' })], 'all'))).toEqual({ name: { $date: '2026-11-29T00:00:00.000Z' } })
  })
  it('rejects invalid values and operator injection', () => {
    expect(() => buildGuidedFilter([rule({ field: '$where' })], 'all')).toThrow('valid document field')
    expect(() => buildGuidedFilter([rule({ type: 'number', value: 'abc' })], 'all')).toThrow('valid number')
    expect(() => buildGuidedFilter([rule({ type: 'boolean', value: 'yes' })], 'all')).toThrow('true or false')
    expect(() => buildGuidedFilter([rule({ type: 'objectid', value: 'abc' })], 'all')).toThrow('24')
  })
})
