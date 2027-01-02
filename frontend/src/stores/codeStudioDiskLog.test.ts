import { beforeEach, expect, it } from 'vitest'
import { changedOnDiskAt, changedOnDiskSince, logDiskChanges, useDiskLog } from './codeStudioDiskLog'

const log = (relativePath: string, kind: 1 | 2 | 3 = 2) => logDiskChanges('s', { changes: [{ path: '', relativePath, kind }], overflow: false, limited: false })

beforeEach(() => useDiskLog.setState({ s: undefined }))

it('knows a file by its path, or by a folder that was deleted or made again', () => {
  log('tax/vat.go')
  log('old', 3)
  log('touched')
  for (const path of ['tax/vat.go', 'old/deep/a.go']) expect(changedOnDiskAt('s', path)).toBeGreaterThan(0)
  for (const path of ['tax/other.go', 'touched/a.go', 'older/a.go']) expect(changedOnDiskAt('s', path)).toBe(0)
  expect(changedOnDiskAt('z', 'tax/vat.go')).toBe(0)
})

it('finds a change after a moment, among the files that count', () => {
  const before = Date.now() - 10_000
  log('notes.md')
  const counts = (path: string) => path.endsWith('.go')
  expect(changedOnDiskSince('s', before, counts)).toBeNull()
  log('tax/vat.go')
  expect(changedOnDiskSince('s', before, counts)).toBe('tax/vat.go')
  expect(changedOnDiskSince('s', Date.now() + 1, counts)).toBeNull()
  for (let index = 0; index <= 5000; index++) log(`f${index}.md`)
  expect(changedOnDiskSince('s', before, counts)).toBe('')
})
