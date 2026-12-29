import { expect, it } from 'vitest'
import { applies, severity, type Notice } from './liveActivity'

const update: Notice = {
  repo: 'C:/team', root: 'C:/team', Branch: 'main', at: 1, Head: 'abcd', Base: '1234',
  Author: 'Dev', Subject: 'Payments', Files: ['payments/src/index.ts', 'orders/go.mod'],
  Overlap: ['orders/go.mod'], New: false, Current: true, Diverged: false,
}

it('only highlights changed microservices and scopes local overlap to the right folder', () => {
  expect(applies(update, 'c:\\TEAM\\payments')).toBe(true)
  expect(applies(update, 'C:/team/pay')).toBe(false)
  expect(applies(update, 'C:/team/users')).toBe(false)
  expect(severity(update, 'C:/team/orders')).toBe('overlap')
  expect(severity(update, 'C:/team/payments')).toBe('incoming')
})

it('does not count a separately opened nested checkout as an update to its parent', () => {
  const unrelated = { ...update, repo: 'C:/team/_study/other', root: 'C:/team/_study/other' }
  expect(applies(unrelated, 'C:/team')).toBe(false)
  expect(applies(unrelated, 'C:/team/_study')).toBe(false)
  expect(applies(unrelated, 'C:/team/payments')).toBe(false)
  expect(applies({ ...update, repo: 'C:/team/payments' }, 'C:/team')).toBe(true)
  expect(applies({ ...update, repo: 'C:/team/payments' }, 'C:/team/orders')).toBe(false)
})
