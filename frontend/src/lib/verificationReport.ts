import type { AssertionResult, ResponseData } from '@/lib/types'

/** The same closing line as `adomnia run --reporter markdown` and the MCP report. */
export const VERIFIED_FOOTER = 'Verified with [adOmnia](https://github.com/Andrea-Cavallo/adOmnia)'

export interface VerificationInput {
  method: string
  url: string
  response: ResponseData
  assertions: AssertionResult[]
}

const cell = (value: string): string => value.replace(/\r?\n|\r/g, ' ').replace(/[\\|]/g, '\\$&').trim()

/**
 * A short Markdown block to paste into a pull request: the request, its status and time, and
 * every assertion and script test. The query string is dropped: tokens and API keys hide there.
 */
export function verificationMarkdown({ method, url, response, assertions }: VerificationInput): string {
  const path = cell(url.split('?')[0]).replace(/`/g, "'")
  const checks = [
    ...assertions.map((result) => ({ name: result.label, passed: result.passed, note: result.passed ? '' : `expected ${result.expected}, got ${result.actual}` })),
    ...(response.scripts?.runs ?? []).flatMap((run) => [
      ...run.tests.map((test) => ({ name: test.name, passed: test.passed, note: test.error ?? '' })),
      ...(run.error ? [{ name: `${run.phase} script`, passed: false, note: run.error }] : []),
    ]),
  ]
  const failed = checks.filter((check) => !check.passed).length
  const ok = !response.error && response.status > 0 && response.status < 400 && failed === 0
  const lines = [
    `## API verification: \`${method.toUpperCase()} ${path}\``,
    '',
    `${ok ? '✅' : '❌'} **${response.status} ${cell(response.statusText)}** in ${response.ms} ms${response.error ? `: ${cell(response.error.message)}` : ''}`,
  ]
  if (checks.length > 0) {
    lines.push('', `${checks.length - failed} of ${checks.length} checks passed.`, '', '| | Check | Notes |', '|---|---|---|')
    for (const check of checks) lines.push(`| ${check.passed ? '✅' : '❌'} | ${cell(check.name)} | ${cell(check.note)} |`)
  }
  lines.push('', '---', VERIFIED_FOOTER, '')
  return lines.join('\n')
}
