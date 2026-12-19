import { expect, it, vi } from 'vitest'
import { stepGoIDEDebug } from '@/lib/code-studio-debug-api'
import { useCodeStudioDebugStore } from './codeStudioDebug'

vi.mock('@/lib/code-studio-debug-api', () => ({
  listGoIDEDebugThreads: () => new Promise(() => {}),
  stepGoIDEDebug: vi.fn(),
}))

it('steps on the new breakpoint thread before the thread list arrives and ignores stale resume', async () => {
  const { handleEvent, step } = useCodeStudioDebugStore.getState()
  const send = (state: string, threadId: number) => handleEvent({
    sessionId: 's', type: 'debug.state', payload: { id: 'd', sessionId: 's', state, threadId },
  } as Parameters<typeof handleEvent>[0])
  send('stopped', 3)
  send('running', 3)
  await step('d', 'continue')
  send('stopped', 7)
  await step('d', 'stepIn')
  expect(stepGoIDEDebug).toHaveBeenCalledTimes(1)
  expect(stepGoIDEDebug).toHaveBeenCalledWith('d', 'stepIn', 7)
})
