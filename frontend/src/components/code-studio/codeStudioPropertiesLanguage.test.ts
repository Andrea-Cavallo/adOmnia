// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
// @ts-expect-error -- the ESM entry has no own typings; it is the same API as 'monaco-editor'
import * as monaco from 'monaco-editor/esm/vs/editor/editor.api'
import { PROPERTIES_LANGUAGE } from './codeStudioPropertiesLanguage'

monaco.languages.register({ id: 'properties-test' })
monaco.languages.setMonarchTokensProvider('properties-test', PROPERTIES_LANGUAGE)

/** Each line as "text|type" tokens, without the language postfix. */
function tokens(text: string): string[][] {
  const lines = text.split('\n')
  return monaco.editor.tokenize(text, 'properties-test').map((row: { offset: number; type: string }[], line: number) => row.map((token, index) =>
    `${lines[line].slice(token.offset, row[index + 1]?.offset)}|${token.type.replace(/\.properties-test$/, '')}`))
}

describe('application.properties colours', () => {
  it('colours the whole dotted key, not only its last word', () => {
    expect(tokens('quarkus.kafka.devservices.image-name = quay.io/strimzi:0.114.0')[0])
      .toEqual(['quarkus.kafka.devservices.image-name|key', ' = |delimiter', 'quay.io/strimzi:0.114.0|string'])
  })

  it('separates the profile, placeholders, numbers and booleans', () => {
    const rows = tokens(['%test,prod.camel.component.kafka.brokers=${kafka.bootstrap.servers}', 'timer.period = 10000', 'flag=true', '# comment'].join('\n'))
    expect(rows[0]).toEqual(['%test,prod.|type', 'camel.component.kafka.brokers|key', '=|delimiter', '${kafka.bootstrap.servers}|variable'])
    expect(rows[1][rows[1].length - 1]).toBe('10000|number')
    expect(rows[2][rows[2].length - 1]).toBe('true|keyword')
    expect(rows[3]).toEqual(['# comment|comment'])
  })

  it('ends a value at its line, unless a backslash continues it', () => {
    const rows = tokens(['empty.key=', 'next.key=x', 'list=a, ' + String.fromCharCode(92), '  b', 'after=y'].join('\n'))
    expect(rows[0]).toEqual(['empty.key|key', '=|delimiter'])
    expect(rows[1][0]).toBe('next.key|key')
    expect(rows[3]).toEqual(['  b|string'])
    expect(rows[4][0]).toBe('after|key')
  })
})
