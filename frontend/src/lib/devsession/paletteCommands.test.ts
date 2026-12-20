import { describe, expect, it } from 'vitest'
import { debugRequestSubtitle } from './paletteCommands'

type StudioState = Parameters<typeof debugRequestSubtitle>[0]

function studio(patch: Partial<Record<string, unknown>> = {}): StudioState {
  return {
    sessions: [{ id: 's1' }],
    activeSessionId: 's1',
    activeDocumentBySession: { s1: null },
    documents: [],
    activeRunBySession: { s1: null },
    executions: [],
    configByRun: {},
    runConfigsBySession: {},
    ...patch,
  } as unknown as StudioState
}

function document(language: string, relativePath: string) {
  return { document: { id: 'd1', language, relativePath, path: relativePath } }
}

describe('Debug this request palette copy', () => {
  it('keeps the Delve subtitle when the active file is Go', () => {
    const state = studio({
      documents: [document('go', 'cmd/server/main.go')],
      activeDocumentBySession: { s1: 'd1' },
    })
    expect(debugRequestSubtitle(state)).toBe('Run the Go service under Delve and send the active request')
  })

  it('recognises a Docker Compose file', () => {
    const state = studio({
      documents: [document('yaml', 'docker-compose.yml')],
      activeDocumentBySession: { s1: 'd1' },
    })
    expect(debugRequestSubtitle(state)).toBe('Start the Docker Compose services and send the active request')
  })

  it('adapts the debugger name for Python', () => {
    const state = studio({
      documents: [document('python', 'consumers.py')],
      activeDocumentBySession: { s1: 'd1' },
    })
    expect(debugRequestSubtitle(state)).toBe('Run the Python service under debugpy and send the active request')
  })

  it('uses the active Run console configuration when no non-Go file is open', () => {
    const state = studio({
      executions: [{ id: 'run1', sessionId: 's1', kind: 'run' }],
      activeRunBySession: { s1: 'run1' },
      configByRun: { run1: 'cfg1' },
      runConfigsBySession: { s1: [{ id: 'cfg1', name: 'ops-analytics', language: 'python', kind: 'run' }] },
    })
    expect(debugRequestSubtitle(state)).toBe('Run the Python service under debugpy and send the active request')
  })

  it('recognises a Docker Compose console run', () => {
    const state = studio({
      executions: [{ id: 'run1', sessionId: 's1', kind: 'docker-compose' }],
      activeRunBySession: { s1: 'run1' },
    })
    expect(debugRequestSubtitle(state)).toBe('Start the Docker Compose services and send the active request')
  })
})
