import { describe, expect, it } from 'vitest'
import {
  exchangeFieldExpressions,
  exchangeMapExpression,
  exchangeVariables,
  formatBody,
  isSensitiveKey,
  javaStringValue,
  mapKeysExpression,
  mapValueExpression,
  splitKeys,
} from './camelExchange'

describe('camelExchange', () => {
  it('finds Exchange variables by type or by the value shown by the debugger', () => {
    expect(exchangeVariables([
      { name: 'exchange', type: 'org.apache.camel.support.DefaultExchange', value: 'DefaultExchange@12' },
      { name: 'e', type: 'ExtendedExchange', value: '' },
      { name: 'other', type: 'java.lang.String', value: '"x"' },
      { name: 'ex', type: '', value: 'Exchange@4f[...]' },
      { name: 'exchangeFactory', type: 'org.apache.camel.spi.ExchangeFactory', value: '' },
    ])).toEqual(['exchange', 'e', 'ex'])
  })

  it('builds expressions that never consume the body', () => {
    const fields = exchangeFieldExpressions('exchange')
    expect(fields.get('body')).toBe('String.valueOf(exchange.getMessage().getBody())')
    expect([...fields.values()].join(' ')).not.toContain('getBody(String.class)')
    const headers = exchangeMapExpression('exchange', 'headers')
    expect(mapKeysExpression(headers)).toBe('String.join("|~|", exchange.getMessage().getHeaders().keySet())')
    expect(mapValueExpression(headers, 'a"b')).toBe('String.valueOf(exchange.getMessage().getHeaders().get("a\\"b"))')
  })

  it('reads the quoted strings returned by the Java debugger', () => {
    expect(javaStringValue('"line1\\nline \\"2\\" \\u00e8"')).toBe('line1\nline "2" è')
    expect(javaStringValue('42')).toBe('42')
    expect(splitKeys('"CamelHttpMethod|~|Authorization"').keys).toEqual(['CamelHttpMethod', 'Authorization'])
    expect(splitKeys('""').keys).toEqual([])
  })

  it('redacts secrets and pretty prints JSON bodies', () => {
    expect(isSensitiveKey('Authorization')).toBe(true)
    expect(isSensitiveKey('X-Api-Key')).toBe(true)
    expect(isSensitiveKey('CamelHttpMethod')).toBe(false)
    expect(formatBody('{"a":1}')).toEqual({ format: 'json', text: '{\n  "a": 1\n}' })
    expect(formatBody('{a=1, b=2}').format).toBe('text')
    expect(formatBody('<x/>').format).toBe('xml')
  })
})
