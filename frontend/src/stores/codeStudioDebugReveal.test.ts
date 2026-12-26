import { expect, it, vi } from 'vitest'
import { useCodeStudioDebugStore } from './codeStudioDebug'
import { useCodeStudioStore } from './codeStudio'
import { useStudioToastStore } from './codeStudioToast'

vi.mock('@/lib/code-studio-debug-api', () => ({
  listGoIDEDebugThreads: async () => [{ id: 1, name: 'main' }],
  getGoIDEDebugStack: async () => [{ id: 10, name: 'main.main', path: '/home/dev/project/main.go', relativePath: 'main.go', line: 7, column: 0 }],
  getGoIDEDebugScopes: async () => [],
  getGoIDEDebugVariables: async () => [],
  getGoIDEDebugGoroutines: async () => ({ goroutines: [] }),
}))

// Two servers with the same path: a pause on one must never open the file of the other.
it('opens the paused line only in the debugged project', async () => {
  const openLocation = vi.fn(async () => {})
  const session = (id: string) => ({ id, project: { name: `project ${id}` } })
  useCodeStudioStore.setState({ openLocation, activeSessionId: 'ssh~b~1', sessions: [session('ssh~a~1'), session('ssh~b~1')] as never })
  const { handleEvent, selectFrame } = useCodeStudioDebugStore.getState()
  handleEvent({ sessionId: 'ssh~a~1', type: 'debug.state', payload: { id: 'ssh~a~1~d', sessionId: 'ssh~a~1', state: 'stopped', threadId: 1 } } as Parameters<typeof handleEvent>[0])
  await vi.waitFor(() => expect(useStudioToastStore.getState().toasts[0]?.message).toMatch(/project ssh~a~1 at main\.go:7/))
  expect(openLocation).not.toHaveBeenCalled()

  useCodeStudioStore.setState({ activeSessionId: 'ssh~a~1' })
  await selectFrame('ssh~a~1~d', 10)
  expect(openLocation).toHaveBeenCalledWith('main.go', 7, 1)
})
