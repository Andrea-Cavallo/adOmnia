import test from 'node:test'
import assert from 'node:assert/strict'
import { renderAnnotations, renderSummary } from './report.mjs'

const report = {
  collection: 'Payments',
  total: 3,
  passed: 1,
  failed: 1,
  skipped: 1,
  results: [
    { id: '1', name: 'OK', outcome: 'passed' },
    { id: '2', name: 'Create payment', method: 'POST', url: 'https://example.test/pay', outcome: 'failed', status: 500, message: 'bad\nnews' },
    { id: '3', name: 'Later', outcome: 'skipped', message: 'not sent' },
  ],
}

test('summary contains real totals and non-passing results', () => {
  const summary = renderSummary(report)
  assert.match(summary, /1 passed, 1 failed, 1 skipped, 3 total/)
  assert.match(summary, /Create payment/)
  assert.doesNotMatch(summary, /\| OK \|/)
})

test('annotations escape workflow command data and attach failed request files', () => {
  const file = 'api/collection/folders/a:b,c.request.json'
  const lines = renderAnnotations({ ...report, results: [{ ...report.results[1], file }, report.results[2]] })
  assert.equal(lines.length, 2)
  assert.match(lines[0], /^::error file=api\/collection\/folders\/a%3Ab%2Cc.request.json,title=/)
  assert.match(lines[0], /bad%0Anews/)
  assert.match(lines[1], /^::notice title=/)
  assert.doesNotMatch(lines[1], /file=/)
})

test('annotations remain compatible with reports that have no file field', () => {
  const lines = renderAnnotations(report)
  assert.equal(lines.length, 2)
  assert.match(lines[0], /^::error title=/)
  assert.doesNotMatch(lines[0], /file=/)
})

test('invalid reports are rejected', () => {
  assert.throws(() => renderSummary({}), /invalid adOmnia JSON report/)
  assert.throws(() => renderAnnotations(null), /invalid adOmnia JSON report/)
})
