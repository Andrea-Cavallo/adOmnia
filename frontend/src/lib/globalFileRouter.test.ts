import { describe, expect, it } from 'vitest'
import { routeGlobalDropFile } from './globalFileRouter'

function textFile(name: string, text = '# Caffè') {
  return { name, text: async () => text } as File
}

describe('Hub file drops', () => {
  it.each([
    ['README.MD', 'markdown'], ['guida.Markdown', 'markdown'],
    ['diagram.mmd', 'mermaid'], ['diagram.MERMAID', 'mermaid'],
    ['service.proto', 'proto'], ['query.SQL', 'sql'], ['paper.tex', 'latex'],
    ['example.wsdl', 'wsdl'], ['trace.har', 'har'], ['env.yaml', 'environment'],
    ['workspace.adomnia', 'collection'], ['requests.bru', 'collection'],
    ['api.json', 'collection'], ['api.yml', 'collection'],
  ])('routes %s and preserves its content', async (name, kind) => {
    expect(await routeGlobalDropFile(textFile(name))).toEqual({ name, kind, text: '# Caffè' })
  })

  it('keeps API examples inside Markdown while detecting standalone HAR files', async () => {
    const example = JSON.stringify({ log: { entries: [] } })
    expect((await routeGlobalDropFile(textFile('Example.md', example))).kind).toBe('markdown')
    expect((await routeGlobalDropFile(textFile('Example.json', example))).kind).toBe('har')
    expect((await routeGlobalDropFile(textFile('SOAP.md', '<definitions xmlns="wsdl"><service /></definitions>'))).kind).toBe('markdown')
  })

  it('opens certificates and keys in the Certificate Inspector, by extension or by PEM armor', async () => {
    const cert = ['-----BEGIN CERTIFICATE-----', 'MIIB', '-----END CERTIFICATE-----', ''].join(String.fromCharCode(10))
    for (const name of ['ca.pem', 'server.CRT', 'client.key', 'request.csr', 'chain.cer']) {
      expect(await routeGlobalDropFile(textFile(name, cert))).toEqual({ name, kind: 'pem', text: cert })
    }
    expect((await routeGlobalDropFile(textFile('tls.key.bak', cert))).kind).toBe('pem')
    expect((await routeGlobalDropFile(textFile('notes.md', cert))).kind).toBe('markdown')
  })

  it('rejects unknown files', async () => {
    await expect(routeGlobalDropFile(textFile('archive.bin'))).rejects.toThrow('Unsupported file')
  })
})
