import { describe, expect, it } from 'vitest'
import { templateSnippet } from '@/lib/code-studio/liveTemplates'
import { BLOOD_LANGUAGE as BLOOD_LANGUAGE_GRAMMAR } from '@/components/code-studio/codeStudioBloodLanguage'
import { BLOOD_LANGUAGE } from '.'

/** What the template inserts when every field keeps its suggested text. */
const inserted = (body: string) => templateSnippet(body)
  .replace(/\$\{\d+:([^}]*)\}/g, '$1')
  .replace(/\$\d/g, '')
  .replace(/\\(.)/g, '$1')

describe('Blood live templates', () => {
  const templates = BLOOD_LANGUAGE.liveTemplates ?? []

  it('cover the definitions and the control flow of the language', () => {
    expect(templates.map((template) => template.abbreviation)).toEqual(['fn', 'pfn', 'test', 'struct', 'enum', 'match', 'for', 'impl', 'trait', 'main'])
    expect(templates.every((template) => template.languages.length === 1 && template.languages[0] === 'blood')).toBe(true)
    expect(new Set(templates.map((template) => template.id)).size).toBe(templates.length)
  })

  it('balance their braces and place the caret', () => {
    for (const { body, id } of templates) {
      const text = inserted(body)
      expect(text.split('{').length, id).toBe(text.split('}').length)
      expect(text.split('(').length, id).toBe(text.split(')').length)
      expect(body, id).toContain('$END$')
    }
  })

  it('never suggest a keyword as a name, which would not parse', () => {
    const { declarations, control } = BLOOD_LANGUAGE_GRAMMAR as unknown as Record<string, readonly string[]>
    const reserved = new Set([...declarations, ...control])
    for (const { body, id } of templates) {
      for (const [, name] of body.matchAll(/\$([A-Z_]+)\$/g)) expect(reserved.has(name.toLowerCase()), `${id}: ${name}`).toBe(false)
    }
  })

  it('write the entry point as the reference does', () => {
    const main = templates.find((template) => template.abbreviation === 'main')
    expect(inserted(main?.body ?? '')).toBe('pub fn main() needs { std.sys.Stdio } fails { std.sys.IoError } {\n\t\n}')
  })
})
