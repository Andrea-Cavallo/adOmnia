import { expect, it, vi } from 'vitest'
import { requestRemoteDisconnect } from './requestRemoteDisconnect'

const { confirm, disconnect } = vi.hoisted(() => ({ confirm: vi.fn(), disconnect: vi.fn() }))
vi.mock('@/lib/confirmDialog', () => ({ confirm }))
vi.mock('@/stores/codeStudioRemoteSSH', () => ({
  useRemoteSSHStore: { getState: () => ({ statuses: { dev: { label: 'dev', roots: ['/app'] } }, disconnect }) },
}))

it('only disconnects the selected connection after confirmation', async () => {
  await requestRemoteDisconnect(null)
  expect(confirm).not.toHaveBeenCalled()
  confirm.mockResolvedValueOnce(false).mockResolvedValueOnce(true)
  await requestRemoteDisconnect('dev')
  expect(disconnect).not.toHaveBeenCalled()
  await requestRemoteDisconnect('dev')
  expect(disconnect).toHaveBeenCalledExactlyOnceWith('dev')
})
