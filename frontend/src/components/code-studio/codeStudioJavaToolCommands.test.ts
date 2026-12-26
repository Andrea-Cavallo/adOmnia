import { beforeEach, describe, expect, it, vi } from 'vitest'

const { runVisibleInstall } = vi.hoisted(() => ({ runVisibleInstall: vi.fn(async () => undefined) }))
vi.mock('./codeStudioVisibleInstall', () => ({ runVisibleInstall }))

import { runJavaCommand } from './codeStudioJavaCommands'

describe('Java tool installs from the menu', () => {
  beforeEach(() => runVisibleInstall.mockClear())

  it.each(['java.installDecompiler', 'java.installTestLauncher'] as const)('%s starts the visible install', (id) => {
    expect(runJavaCommand(id, 's1', null, 1, () => undefined)).toBe(true)
    expect(runVisibleInstall).toHaveBeenCalledExactlyOnceWith('s1', expect.anything())
  })
})
