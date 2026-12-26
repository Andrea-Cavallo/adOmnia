import assert from 'node:assert/strict'
import { test } from 'node:test'
import { greet } from './index.ts'

test('greets', () => {
  assert.equal(greet('remote'), 'hello remote')
})
