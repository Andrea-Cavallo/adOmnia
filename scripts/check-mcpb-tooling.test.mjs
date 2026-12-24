import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = fileURLToPath(new URL('../', import.meta.url))
const read = (path) => readFileSync(join(root, path), 'utf8').replace(/\r\n/g, '\n')
const json = (path) => JSON.parse(read(path))

function job(source, name) {
  const lines = source.split('\n')
  const start = lines.indexOf(`  ${name}:`)
  assert.notEqual(start, -1, `job ${name} not found`)
  const next = lines.findIndex((line, index) => index > start && /^  [a-z][a-z0-9-]*:$/.test(line))
  return lines.slice(start + 1, next === -1 ? undefined : next).join('\n')
}

for (const [workflow, name] of [['.github/workflows/build.yml', 'bundle'], ['.github/workflows/release.yml', 'release']]) {
  test(`${workflow} installs mcpb from the frozen local toolchain`, () => {
    const source = read(workflow)
    const publishing = job(source, name)
    assert.doesNotMatch(source, /npx\s+--yes\s+@anthropic-ai\/mcpb/)
    assert.match(publishing, /npm ci --prefix build\/mcpb --ignore-scripts/)
    assert.match(publishing, /build\/mcpb\/node_modules\/\.bin\/mcpb pack/)
    assert.ok(publishing.indexOf('npm ci --prefix build/mcpb') < publishing.indexOf('build/mcpb/node_modules/.bin/mcpb pack'))
  })

  test(`${workflow} does not persist credentials in the publishing checkout`, () => {
    assert.match(job(read(workflow), name), /persist-credentials:\s*false/)
  })
}

test('the complete mcpb dependency tree is locked with integrity', () => {
  const manifest = json('build/mcpb/package.json')
  assert.equal(manifest.dependencies['@anthropic-ai/mcpb'], '2.1.2')
  const lock = json('build/mcpb/package-lock.json')
  const locked = lock.packages['node_modules/@anthropic-ai/mcpb']
  assert.equal(locked.version, '2.1.2')
  assert.match(locked.resolved, /^https:\/\/registry\.npmjs\.org\//)
  assert.match(locked.integrity, /^sha512-/)
  const unlocked = Object.entries(lock.packages).filter(([path, entry]) => path && entry.resolved && !entry.integrity)
  assert.deepEqual(unlocked.map(([path]) => path), [], 'every registry dependency must have an integrity hash')
})
