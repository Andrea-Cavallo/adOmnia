import { describe, expect, it } from 'vitest'
import { maskText, REDACTED } from './mask'

describe('maskText (F-76e9ba3ad3)', () => {
  it('redacts bearer/basic credentials of any length', () => {
    expect(maskText('auth Bearer xyz ok')).toBe(`auth Bearer ${REDACTED} ok`)
    expect(maskText('auth Basic dXNlcjpwYXNz ok')).toBe(`auth Basic ${REDACTED} ok`)
  })

  it('redacts double-quoted values containing spaces', () => {
    expect(maskText('{"token": "abc def ghi"}')).toBe(`{"token": "${REDACTED}"}`)
  })

  it('redacts single-quoted values containing spaces', () => {
    expect(maskText("'password': 'it depends'")).toBe(`'password': '${REDACTED}'`)
  })

  it('redacts every DEFAULT_SENSITIVE_FIELDS key in free text', () => {
    expect(maskText('iban: IT60X5054811101000000123456')).toBe(`iban: ${REDACTED}`)
    expect(maskText('pan=1234567890123456')).toBe(`pan=${REDACTED}`)
    expect(maskText('phone: +393331234567')).toBe(`phone: ${REDACTED}`)
    expect(maskText('fiscalcode: RSSMRA80A01H501U')).toBe(`fiscalcode: ${REDACTED}`)
    expect(maskText('card_number: 4111111111111111')).toBe(`card_number: ${REDACTED}`)
    expect(maskText('codice_fiscale=RSSMRA80A01H501U')).toBe(`codice_fiscale=${REDACTED}`)
    expect(maskText('telephone: +393331234567')).toBe(`telephone: ${REDACTED}`)
  })

  it('leaves non-sensitive key-value text untouched', () => {
    expect(maskText('company: acme')).toBe('company: acme')
    expect(maskText('name: Ada')).toBe('name: Ada')
    expect(maskText('panel: settings')).toBe('panel: settings')
    expect(maskText('message: hello world')).toBe('message: hello world')
  })
})
