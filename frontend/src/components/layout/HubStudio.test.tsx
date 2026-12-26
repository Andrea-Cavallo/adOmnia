import { renderToStaticMarkup } from 'react-dom/server'
import { expect, it, vi } from 'vitest'
import type { GoIDESession } from '@/lib/code-studio-api'
import { HubProjectCard } from './HubStudio'

const studio = vi.hoisted(() => ({ activeSessionId: '', sessions: [] as unknown[] }))
vi.mock('@/stores/codeStudio', () => ({ useCodeStudioStore: (select: (state: unknown) => unknown) => select(studio) }))
vi.mock('@/stores/codeStudioVcs', () => ({ useCodeStudioVCSStore: (select: (state: unknown) => unknown) => select({ status: {} }) }))

function card(id: string, rootPath: string): string {
  const session = { id, project: { name: 'project', rootPath, realPath: rootPath, units: [] } } as unknown as GoIDESession
  Object.assign(studio, { activeSessionId: id, sessions: [session] })
  return renderToStaticMarkup(<HubProjectCard fallback={null} italian={false}>{null}</HubProjectCard>)
}

// Init takes its folder inside JSON, so it is not routed to the server: it would create the path on this computer.
it('does not offer Init for a folder on a server', () => {
  const html = card('ssh~a~s1', '/home/dev/project')
  expect(html).toContain('/home/dev/project')
  expect(html).not.toContain('Init')
})

it('still offers Init for a local folder without a repository', () => {
  expect(card('local', 'C:/work/project')).toContain('Init')
})
