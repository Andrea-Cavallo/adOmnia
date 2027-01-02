import { describe, expect, it } from 'vitest'
import type { ResponseData } from '@/lib/types'
import { VERIFIED_FOOTER, verificationMarkdown } from './verificationReport'

const response: ResponseData = {
  status: 201, statusText: 'Created', headers: {}, body: '{}', contentType: 'application/json', ms: 42, size: 2,
  scripts: { mutations: {}, runs: [{ phase: 'tests', passed: false, durationMs: 1, logs: [], tests: [{ name: 'has id', passed: true }, { name: 'price | total \\| net', passed: false, error: 'expected 10\ngot 0' }] }] },
}

describe('verificationMarkdown', () => {
  it('lists status, checks and the footer without the query string', () => {
    const md = verificationMarkdown({
      method: 'post', url: 'https://api.test/orders?token=secret', response,
      assertions: [{ assertionId: 'a', label: 'status is 201', passed: true, expected: '201', actual: '201' }],
    })
    expect(md).toContain('## API verification: `POST https://api.test/orders`')
    expect(md).toContain('❌ **201 Created** in 42 ms')
    expect(md).toContain('2 of 3 checks passed.')
    expect(md).toContain('| ❌ | price \\| total \\\\\\| net | expected 10 got 0 |')
    expect(md).toContain(VERIFIED_FOOTER)
    expect(md).not.toContain('secret')
  })

  it('marks a clean response as passed and skips the empty table', () => {
    const md = verificationMarkdown({ method: 'GET', url: '/health', response: { ...response, status: 200, statusText: 'OK', scripts: undefined }, assertions: [] })
    expect(md).toContain('✅ **200 OK** in 42 ms')
    expect(md).not.toContain('| Check |')
  })
})
