import { describe, expect, it } from 'vitest'
import { exportContractReportHtml, exportContractReportMarkdown } from './contractValidator'
import type { ContractValidationResult } from '@/lib/types'

const result: ContractValidationResult = {
  valid: false,
  hasSpec: true,
  errors: [{ category: 'body', message: 'body mismatch: <script>alert(1)</script> at #/items/0/name' }],
  warnings: [{ category: 'unexpectedHeader', message: 'header <img src=x onerror=alert(1)> unexpected' }],
}

describe('exportContractReportHtml', () => {
  it('escapes server-controlled data before interpolating it into the HTML report', () => {
    const html = exportContractReportHtml(result, 'req <img src=x onerror=alert(1)>')
    expect(html).not.toContain('<script>')
    expect(html).not.toContain('<img src=x')
    expect(html).toContain('&lt;script&gt;')
    expect(html).toContain('&lt;img src=x onerror=alert(1)&gt;')
  })
})

describe('exportContractReportMarkdown', () => {
  it('neutralizes Markdown structure in server-controlled data', () => {
    const md = exportContractReportMarkdown(
      { ...result, errors: [{ category: 'body', message: 'x](https://evil.example) ### injected' }] },
      'req`evil`',
    )
    expect(md).toContain(String.raw`x\](https://evil.example)`)
    expect(md).not.toContain('### injected')
    expect(md).not.toContain('`evil`')
  })
})
