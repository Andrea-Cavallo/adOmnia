// @vitest-environment happy-dom
import { act, type ComponentProps } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it } from 'vitest'
import { ResponsePanel } from './ResponsePanel'

it('opens the response graph in a dialog, like the request', async () => {
  const host = document.body.appendChild(document.createElement('div'))
  const root = createRoot(host)
  const response = {
    status: 200, statusText: 'OK', headers: {}, body: '{"order":{"id":42}}', contentType: 'application/json', time: 1, size: 19,
  } as unknown as ComponentProps<typeof ResponsePanel>['response']
  await act(async () => root.render(<ResponsePanel tabId="t1" response={response} loading={false} assertions={[]} />))
  expect(document.body.textContent).not.toContain('Response Body JSON Graph')
  await act(async () => host.querySelector<HTMLButtonElement>('button[title="Open JSON graph"]')!.click())
  expect(document.body.textContent).toContain('Response Body JSON Graph')
  await act(async () => root.unmount())
  host.remove()
})
