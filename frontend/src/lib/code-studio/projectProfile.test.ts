import { describe, expect, it } from 'vitest'
import { projectProfile } from './projectProfile'

const root = 'C:workshop'
const names = { typescript: 'TypeScript / JavaScript', html: 'HTML' }
const unit = (language: string, kind: string, folder = '') => ({ language, kind, root: folder ? `${root}\${folder}` : root, name: '', manifest: '' })

describe('projectProfile', () => {
  it('keeps the Go summary for Go projects', () => {
    const profile = projectProfile({ rootPath: root, units: [{ ...unit('go', 'module'), manifest: `${root}go.mod` }] }, names)
    expect(profile).toMatchObject({ hasGo: true, primaryLanguage: 'go', summary: '1 module · go.mod' })
  })

  it('keeps the explorer footer compact for mixed projects', () => {
    const units = [{ ...unit('go', 'module'), manifest: `${root}go.mod` }, unit('typescript', 'node', 'web'), unit('typescript', 'node', 'admin')]
    expect(projectProfile({ rootPath: root, units }, { typescript: 'TS / JS' }, true).summary).toBe('1 module · go.mod · 2 TS / JS')
  })

  it('describes a Node app without mentioning Go', () => {
    const profile = projectProfile({ rootPath: root, units: [unit('typescript', 'node')] }, names)
    expect(profile).toMatchObject({ hasGo: false, primaryLanguage: 'typescript', summary: '1 TypeScript / JavaScript app' })
  })

  it('describes Maven and Gradle projects as Java projects', () => {
    const profile = projectProfile({ rootPath: root, units: [unit('java', 'maven', 'billing'), unit('java', 'gradle', 'ledger')] }, { java: 'Java' })
    expect(profile).toMatchObject({ hasGo: false, primaryLanguage: 'java', summary: '2 Java projects' })
  })

  it('counts several units of the same kind and mixes languages', () => {
    const profile = projectProfile({ rootPath: root, units: [unit('go', 'module', 'orders'), unit('typescript', 'node', 'web'), unit('typescript', 'node', 'admin'), unit('html', 'static', 'docs')] }, names)
    expect(profile.summary).toBe('1 module · folder mode · 2 TypeScript / JavaScript apps · 1 HTML site')
  })

  it('falls back to folder mode when nothing is recognised', () => {
    expect(projectProfile({ rootPath: root, units: [] })).toEqual({ hasGo: false, primaryLanguage: null, summary: '0 modules · folder mode' })
  })
})
