import { expect, it } from 'vitest'
import { findRequest } from './agentAppSync'
import { blankRequest } from './types'

it('an agent update finds the request by id, then by name and method, folders included', () => {
  const pay = blankRequest('POST', 'Pay')
  const list = blankRequest('GET', 'List')
  const tree = [list, { id: 'f', name: 'Folder', type: 'folder' as const, children: [pay] }]
  expect(findRequest(tree, { id: pay.id, name: 'x', method: 'GET' })).toBe(pay)
  expect(findRequest(tree, { name: 'Pay', method: 'POST' })).toBe(pay)
  expect(findRequest(tree, { name: 'Pay', method: 'GET' })).toBeNull()
})
