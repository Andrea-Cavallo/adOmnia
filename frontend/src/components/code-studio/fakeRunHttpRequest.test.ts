import { describe, expect, it } from 'vitest'
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import { pathProblem, requestFor, resolvedRequest, sendProblem, urlOnService } from './fakeRunHttpRequest'

const http = (changes: Partial<HttpInput> = {}): HttpInput => ({ method: 'POST', path: '/orders/42', headers: { 'X-Team': 'a' }, body: '{"n":1}', ...changes })

describe('the request to verify', () => {
  it('refuses what cannot be sent as it was simulated', () => {
    expect(sendProblem(http())).toBeNull()
    expect(sendProblem(http({ path: '/orders/{{id}}?q={x}' }))).toBeNull()
    expect(sendProblem(http({ path: '/orders/{id}' }))).toContain('{id}')
    expect(sendProblem(http({ method: 'GRPC' }))).toContain('GRPC')
    expect(sendProblem(http({ method: 'GET' }))).toContain('without a body')
    expect(sendProblem(http({ headers: { 'X-A': 'a\r\nHost: evil' } }))).toContain('X-A')
    for (const name of ['Host', 'content-length', 'Transfer-Encoding', 'Trailer']) expect(sendProblem(http({ headers: { [name]: '1' } }))).toContain(name)
    expect(sendProblem(http({ headers: { 'X-A': '1', 'x-a': '2' } }))).toContain('x-a')
    for (const path of ['', 'orders', '//evil.example/x', 'https://evil.example/x', String.raw`/\evil.example`]) expect(pathProblem(http({ path }))).not.toBeNull()
  })

  it('keeps the address on the service whatever the path says', () => {
    for (const path of ['/a', '//evil.example/x', '/@evil.example', '/../..', '/:80@evil']) expect(new URL(urlOnService('http://localhost:8080', path)).host).toBe('localhost:8080')
    for (const path of ['@evil.example/x', '.evil.example/', '1/x']) expect(() => urlOnService('http://localhost:8080', path)).toThrow('outside the service')
  })

  it('resolves the variables once, names the ones in the Vault and refuses an unknown one', () => {
    const path = (text: string, vars: Record<string, string>) => resolvedRequest(http({ path: text }), vars).sent.path
    expect(path('/o/{{id}}', { id: '7' })).toBe('/o/7')
    expect(path('/o/{{ key }}', { key: 'vault:abc' })).toBe('/o/{{key}}')
    expect(path('/o/{{$uuid7}}', {})).not.toContain('{{')
    expect(() => path('/o/{{nope}}', {})).toThrow('{{nope}}')
    // Un valore che nomina un'altra variabile: all'invio diventerebbe qualcosa che non si è visto.
    expect(() => path('/o/{{id}}', { id: '{{other}}', other: '1' })).toThrow('{{other}}')
    expect(() => resolvedRequest(http({ headers: { '{{a}}': '1', 'X-A': '2' } }), { a: 'X-A' })).toThrow('X-A')
  })

  it('leaves a body without variables exactly as it is written', () => {
    const body = String.raw`{"a":"\u00e9","n":1.0}`
    expect(resolvedRequest(http({ body }), { a: '1' })).toMatchObject({ sent: { body }, usesVariables: false, secrets: {} })
  })

  it('is a new request with the same headers and body, and does not follow redirects', () => {
    const request = requestFor(http(), 'http://localhost:1/orders/42', 'Fake Run: create')
    expect(request).toMatchObject({ method: 'POST', followRedirects: false, headers: [{ key: 'X-Team', value: 'a', enabled: true }], bodies: [{ type: 'raw', lang: 'json', raw: '{"n":1}' }] })
    expect(requestFor(http(), '', '').id).not.toBe(request.id)
    expect(requestFor(http({ body: 'a=1' }), '', '').bodies[0].lang).toBe('text')
    expect(requestFor(http({ body: '' }), '', '').bodies[0].type).toBe('none')
  })
})
