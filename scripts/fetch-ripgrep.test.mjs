import { test } from 'node:test'
import assert from 'node:assert/strict'
import { existsSync, rmSync } from 'node:fs'
import { makeWorkDir } from './fetch-ripgrep.mjs'

test('the staging dir is created with mkdtemp: unpredictable and not shared', () => {
  const first = makeWorkDir()
  const second = makeWorkDir()
  try {
    assert.notEqual(first, second, 'two runs must not share a predictable directory')
    assert.ok(existsSync(first), 'mkdtemp creates the directory')
    assert.match(first, /adomnia-ripgrep-/)
    assert.ok(!first.includes(String(process.pid)), 'the pid must not be part of the name')
  } finally {
    rmSync(first, { recursive: true, force: true })
    rmSync(second, { recursive: true, force: true })
  }
})
