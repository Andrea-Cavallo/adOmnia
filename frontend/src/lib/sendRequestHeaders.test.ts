import { expect, it, vi } from 'vitest'

// The Wails runtime calls its server when it is imported: there is none here.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })

import { useCookieJarStore } from '@/lib/cookieJar'
import { prepareExecution } from '@/lib/sendRequest'
import { blankBody, blankRequest } from '@/lib/types'

it('headersAsWritten adds neither the cookies of the jar nor a Content-Type', async () => {
  useCookieJarStore.getState().capture('http://localhost:8080/x', ['sid=1; Path=/'])
  const request = {
    ...blankRequest('POST'), url: 'http://localhost:8080/x',
    headers: [{ id: 'h', key: 'Cookie', value: 'mine=2', enabled: true }],
    bodies: [{ ...blankBody(), type: 'raw' as const, lang: 'json' as const, raw: '{}' }],
  }
  const headers = async (headersAsWritten: boolean) => {
    const prepared = await prepareExecution(request, {}, { headersAsWritten })
    return prepared.kind === 'go' ? prepared.exec.headers : null
  }
  expect(await headers(false)).toMatchObject({ Cookie: 'sid=1', 'Content-Type': 'application/json' })
  expect(await headers(true)).toEqual({ Cookie: 'mine=2' })
})
