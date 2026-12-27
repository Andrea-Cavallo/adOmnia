import { readFileSync, appendFileSync } from 'node:fs'
import { pathToFileURL } from 'node:url'

function escapeData(value) {
  return String(value ?? '').replaceAll('%', '%25').replaceAll('\r', '%0D').replaceAll('\n', '%0A')
}

function escapeProperty(value) {
  return escapeData(value).replaceAll(':', '%3A').replaceAll(',', '%2C')
}

export function renderSummary(report) {
  if (!report || typeof report !== 'object' || !Array.isArray(report.results)) {
    throw new Error('invalid adOmnia JSON report')
  }
  const lines = [
    '## adOmnia API tests',
    '',
    `**${report.collection || 'Collection'}**: ${report.passed || 0} passed, ${report.failed || 0} failed, ${report.skipped || 0} skipped, ${report.total || 0} total.`,
    '',
  ]
  const relevant = report.results.filter((result) => result.outcome !== 'passed').slice(0, 100)
  if (relevant.length > 0) {
    lines.push('| Outcome | Request | Status | Details |', '| --- | --- | ---: | --- |')
    for (const result of relevant) {
      const name = String(result.name || result.id || 'request').replaceAll('|', '\\|')
      const details = String(result.message || '').replaceAll('|', '\\|')
      lines.push(`| ${escapeData(result.outcome)} | ${name} | ${result.status || ''} | ${details} |`)
    }
    if (relevant.length < report.results.filter((result) => result.outcome !== 'passed').length) {
      lines.push('', 'Only the first 100 non-passing results are shown.')
    }
  }
  return lines.join('\n') + '\n'
}

export function renderAnnotations(report) {
  if (!report || typeof report !== 'object' || !Array.isArray(report.results)) {
    throw new Error('invalid adOmnia JSON report')
  }
  const lines = []
  for (const result of report.results) {
    if (result.outcome === 'skipped') {
      lines.push(`::notice title=${escapeProperty(result.name || 'adOmnia request skipped')}::${escapeData(result.message || result.outcome)}`)
      continue
    }
    if (result.outcome !== 'failed') continue
    const title = escapeProperty(`adOmnia: ${result.name || result.id || 'request failed'}`)
    const message = escapeData(`${result.method || ''} ${result.url || ''} ${result.message || 'request failed'}`.trim())
    const properties = [`title=${title}`]
    if (result.file) properties.unshift(`file=${escapeProperty(result.file)}`)
    lines.push(`::error ${properties.join(',')}::${message}`)
  }
  return lines
}

function main() {
  const path = process.argv[2]
  if (!path) throw new Error('usage: node report.mjs <adomnia-report.json>')
  const report = JSON.parse(readFileSync(path, 'utf8'))
  const summary = renderSummary(report)
  if (process.env.GITHUB_STEP_SUMMARY) {
    appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary, 'utf8')
  } else {
    process.stdout.write(summary)
  }
  for (const line of renderAnnotations(report)) process.stdout.write(line + '\n')
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) main()
