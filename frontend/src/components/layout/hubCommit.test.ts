import { describe, expect, it } from 'vitest'
import { parseLogLine, remoteLabel } from './hubCommit'

describe('hubCommit', () => {
  it('parses a git log line with parentheses in the subject', () => {
    expect(parseLogLine('f0a87e3 feat(api): refresh (8 hours ago)')).toEqual({ hash: 'f0a87e3', subject: 'feat(api): refresh', age: '8 hours ago' })
    expect(parseLogLine('')).toBeNull()
    expect(parseLogLine(undefined)).toBeNull()
  })
  it('shortens a remote URL', () => {
    expect(remoteLabel('https://github.com/Andrea-Cavallo/adOmnia.git')).toBe('github.com/Andrea-Cavallo/adOmnia')
  })
})
