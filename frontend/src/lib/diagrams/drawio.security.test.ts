// @vitest-environment happy-dom
import { describe, expect, it } from 'vitest'
import { fromDrawio } from './drawio'

function base64(bytes: Uint8Array): string {
  let binary = ''
  for (let offset = 0; offset < bytes.length; offset += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(offset, offset + 0x8000))
  }
  return btoa(binary)
}

describe('draw.io security regressions', () => {
  it('cancels decompression when the inflated page exceeds sixteen MiB', async () => {
    const inflated = 'a'.repeat(16 * 1024 * 1024 + 1)
    const deflated = await new Response(
      new Blob([inflated]).stream().pipeThrough(new CompressionStream('deflate-raw')),
    ).arrayBuffer()
    const compressed = base64(new Uint8Array(deflated))
    await expect(fromDrawio(`<mxfile><diagram name="Huge">${compressed}</diagram></mxfile>`))
      .rejects.toThrow('decompressed page exceeds the size limit')
  })
})
