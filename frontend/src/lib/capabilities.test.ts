import { describe, expect, it } from 'vitest'
import { capabilityRisk, hasCapability } from './capabilities'

describe('capability model (frontend mirror)', () => {
  it('grants exact matches, star and case-insensitive entries', () => {
    expect(hasCapability(['project.read'], 'project.read')).toBe(true)
    expect(hasCapability(['*'], 'anything.at.all')).toBe(true)
    expect(hasCapability(['Project.Read'], 'project.read')).toBe(true)
    expect(hasCapability(['storage'], 'project.read')).toBe(false)
    expect(hasCapability(undefined, 'project.read')).toBe(false)
    expect(hasCapability(['*'], '')).toBe(false)
  })

  it('covers fs subtrees but not siblings', () => {
    expect(hasCapability(['fs.read:/data'], 'fs.read:/data/sub/file.txt')).toBe(true)
    expect(hasCapability(['fs.read:/data'], 'fs.read:/data')).toBe(true)
    expect(hasCapability(['fs.read:/data'], 'fs.read:/database/x')).toBe(false)
    expect(hasCapability(['fs.read:/data'], 'fs.write:/data/x')).toBe(false)
  })

  it('covers net wildcard subdomains only when declared', () => {
    expect(hasCapability(['net:*.example.com'], 'net:api.example.com')).toBe(true)
    expect(hasCapability(['net:*.example.com'], 'net:example.com')).toBe(true)
    expect(hasCapability(['net:*.example.com'], 'net:other.com')).toBe(false)
    expect(hasCapability(['net:example.com'], 'net:api.example.com')).toBe(false)
  })

  it('maps risks by exact capability and scope prefix', () => {
    expect(capabilityRisk('project.read')).toBe('low')
    expect(capabilityRisk('editor.write')).toBe('medium')
    expect(capabilityRisk('project.write')).toBe('high')
    expect(capabilityRisk('fs.read:/data')).toBe('high')
    expect(capabilityRisk('net:example.com')).toBe('medium')
    expect(capabilityRisk('process:git')).toBe('high')
    expect(capabilityRisk('something.new')).toBe('unknown')
  })
})
