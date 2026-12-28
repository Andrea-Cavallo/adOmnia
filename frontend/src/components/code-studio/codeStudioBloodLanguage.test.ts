// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
// @ts-expect-error -- the ESM entry has no own typings; it is the same API as 'monaco-editor'
import * as monaco from 'monaco-editor/esm/vs/editor/editor.api'
import { BLOOD_LANGUAGE } from './codeStudioBloodLanguage'

monaco.languages.register({ id: 'blood' })
monaco.languages.setMonarchTokensProvider('blood', BLOOD_LANGUAGE)

const tokenize = (text: string): Array<Array<{ offset: number; type: string }>> => monaco.editor.tokenize(text, 'blood')

/** Token type of the first occurrence of `word` in the last line. */
function typeOf(text: string, word: string): string {
  const lines = text.split('\n')
  const offset = lines[lines.length - 1].indexOf(word)
  return [...tokenize(text)[lines.length - 1]].reverse().find((token) => token.offset <= offset)!.type
}

describe('Blood grammar', () => {
  it('colours declarations, types, attributes and calls', () => {
    const line = 'pub fn page(rows: u64) -> Option<User> { load(0xFFu8) }'
    expect(typeOf(line, 'fn')).toContain('keyword')
    expect(typeOf(line, 'page')).toContain('entity.name.function')
    expect(typeOf(line, 'u64')).toBe('type.blood')
    expect(typeOf(line, 'User')).toContain('type.identifier')
    expect(typeOf(line, '0xFFu8')).toContain('number')
    expect(typeOf('@http.get(path: "/")', '@http')).toContain('annotation')
    expect(typeOf('/// docs', '///')).toContain('comment.doc')
  })
  it('returns to the string after a nested interpolation', () => {
    const line = 'let a = "x ${f({ 1 })} tail" + rest'
    expect(typeOf(line, 'f(')).toContain('entity.name.function')
    expect(typeOf(line, 'tail')).toContain('string')
    expect(typeOf(line, 'rest')).toContain('identifier')
  })
  it('closes raw and block strings only on their own terminator', () => {
    expect(typeOf('let a = r#"say "hi" ok"# + rest', 'ok')).toContain('string')
    expect(typeOf('let a = r#"say "hi" ok"# + rest', 'rest')).toContain('identifier')
    expect(typeOf('let a = """\n  one "two"\n  """ + rest', 'rest')).toContain('identifier')
    expect(typeOf('let a = """\n  one "two" three', 'three')).toContain('string')
  })
  it('does not leak an unclosed string and keeps task words as names', () => {
    expect(typeOf('let a = "open\nlet b = 1', 'let')).toContain('keyword')
    expect(typeOf('let source = race {', 'race')).toContain('keyword')
    expect(typeOf('let all = race', 'all')).toContain('identifier')
  })
})
