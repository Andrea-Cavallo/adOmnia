// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'

const openFakeRunAtCaret = vi.hoisted(() => vi.fn())
// Il runtime Wails interroga il suo server già all'import: qui non c'è.
vi.hoisted(() => { vi.stubGlobal('fetch', () => new Promise(() => {})) })
vi.mock('./fakeRunEditor', () => ({ openFakeRunAtCaret }))
vi.mock('./CodeStudioFakeRunPanel', () => ({ CodeStudioFakeRunPanel: ({ sessionId, visible }: { sessionId: string; visible: boolean }) => <p data-panel={`${sessionId} ${visible}`} /> }))

import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { CodeStudioRunPanel } from './CodeStudioRunPanel'
import { runLanguageCommand } from './codeStudioLanguageCommands'

it('the command looks for the function at the caret of its project', () => {
  expect(runLanguageCommand('code.fakeRun', null)).toBe(false)
  expect(openFakeRunAtCaret).not.toHaveBeenCalled()
  expect(runLanguageCommand('code.fakeRun', 's')).toBe(true)
  expect(openFakeRunAtCaret).toHaveBeenCalledExactlyOnceWith('s')
})

it('the tool window draws the panel of its project, and tells it when it is hidden', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  useCodeStudioLspStore.setState({ toolWindow: 'fakerun' })
  const host = window.document.body.appendChild(window.document.createElement('div'))
  const root = createRoot(host)
  const session = { id: 's', project: { realPath: '/shop', name: 'shop', authorization: 'tooling-permitted' } } as never
  const render = (visible: boolean) => act(async () => root.render(<CodeStudioRunPanel session={session} visible={visible} />))
  const panel = () => host.querySelector('[data-panel]')?.getAttribute('data-panel')
  await render(true)
  await vi.waitFor(() => expect(panel()).toBe('s true'))
  expect(host.textContent).toContain('Fake Run')
  await render(false)
  expect(panel()).toBe('s false')
  act(() => root.unmount())
  host.remove()
})
