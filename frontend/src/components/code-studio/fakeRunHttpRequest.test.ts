import { describe, expect, it } from 'vitest'
import type { HttpInput } from '@/lib/code-studio/fakeRunTypes'
import { pathProblem, requestFor, resolvedPath, sendProblem, urlOnService } from './fakeRunHttpRequest'

const http = (changes: Partial<HttpInput> = {}): HttpInput => ({ method: 'POST', path: '/orders/42', headers: { 'X-Team': 'a' }, body: '{"n":1}', ...changes })

describe('the request to verify', () => {
  it('refuses what cannot be sent as it was simulated', () => {
    expect(sendProblem(http())).toBeNull()
    expect(sendProblem(http({ path: '/orders/{{id}}?q={x}' }))).toBeNull()
    expect(sendProblem(http({ path: '/orders/{id}' }))).toContain('{id}')
    expect(sendProblem(http({ method: 'GRPC' }))).toContain('GRPC')
    expect(sendProblem(http({ method: 'GET' }))).toContain('without a body')
    expect(sendProblem(http({ headers: { 'X-A': 'a\r\nHost: evil' } }))).toContain('X-A')
    for (const path of ['', 'orders', '//evil.example/x', 'https://evil.example/x', String.raw`/\evil.example`]) expect(pathProblem(http({ path }))).not.toBeNull()
  })

  it('keeps the address on the service whatever the path says', () => {
    for (const path of ['/a', '//evil.example/x', '/@evil.example', '/../..', '/:80@evil']) expect(new URL(urlOnService('http://localhost:8080', path)).host).toBe('localhost:8080')
    for (const path of ['@evil.example/x', '.evil.example/', '1/x']) expect(() => urlOnService('http://localhost:8080', path)).toThrow('outside the service')
  })

  it('resolves the variables once, names the ones in the Vault and refuses an unknown one', () => {
    expect(resolvedPath('/o/{{id}}', { id: '7' })).toBe('/o/7')
    expect(resolvedPath('/o/{{ key }}', { key: 'vault:abc' })).toBe('/o/{{key}}')
    expect(resolvedPath('/o/{{$uuid7}}', {})).not.toContain('{{')
    expect(() => resolvedPath('/o/{{nope}}', {})).toThrow('{{nope}}')
  })

  it('is a new request with the same headers and body, and does not follow redirects', () => {
    const request = requestFor(http(), 'http://localhost:1/orders/42', 'Fake Run: create')
    expect(request).toMatchObject({ method: 'POST', followRedirects: false, headers: [{ key: 'X-Team', value: 'a', enabled: true }], bodies: [{ type: 'raw', lang: 'json', raw: '{"n":1}' }] })
    expect(requestFor(http(), '', '').id).not.toBe(request.id)
    expect(requestFor(http({ body: 'a=1' }), '', '').bodies[0].lang).toBe('text')
    expect(requestFor(http({ body: '' }), '', '').bodies[0].type).toBe('none')
  })
})
