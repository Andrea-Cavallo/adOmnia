// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { confirm } from '@/lib/confirmDialog'
import { Administration } from './Administration'
import { accessCommand } from './access'
import { sessionCommand } from './catalog'
import type { DbConnection } from '../dbShared'

vi.mock('@/lib/confirmDialog', () => ({ confirm: vi.fn() }))

it('targets the session shown and refreshes only after confirmation', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const el = document.createElement('div')
  document.body.append(el)
  const root = createRoot(el)
  const execute = vi.fn().mockResolvedValue({ columns: ['pid'], rows: [{ pid: 321 }] })
  const click = async (label: string) => {
    const button = Array.from(el.querySelectorAll('button')).find(b => b.textContent === label)
    await act(async () => button!.click())
  }
  try {
    await act(async () => root.render(<Administration connection={{ name: 'Test', driver: 'postgres' } as DbConnection}
      environment="Testing" execute={execute} close={() => {}} />))
    await click('Load report')
    vi.mocked(confirm).mockResolvedValueOnce(false)
    await click('Terminate')
    expect(execute).toHaveBeenCalledTimes(1)
    vi.mocked(confirm).mockResolvedValueOnce(true)
    await click('Cancel query')
    expect(execute).toHaveBeenNthCalledWith(2, 'SELECT pg_cancel_backend(321)', true)
    expect(execute).toHaveBeenCalledTimes(3)
  } finally { act(() => root.unmount()); el.remove(); vi.unstubAllGlobals() }
})

it('rejects invalid identifiers and distinguishes engine commands', () => {
  expect(accessCommand('postgres','Grant','joe','public.t; DROP','SELECT','')).toBe('')
  expect(accessCommand('postgres','Revoke','joe','public.t','UPDATE','')).toBe('REVOKE UPDATE ON "public"."t" FROM "joe"')
  expect(accessCommand('mysql','Grant','joe','db.t','SELECT',"a'b")).toBe('')
  expect(accessCommand('sqlserver','Assign role','joe','writers','','')).toBe('ALTER ROLE "writers" ADD MEMBER "joe"')
  expect(sessionCommand('oracle',{ SID: 42, 'SERIAL#': 5 },false)).toContain("'42,5'")
  expect(sessionCommand('mysql',{id:'1; DROP'},false)).toBe('')
  expect(sessionCommand('redis',{id:'98'},false)).toContain('"KILL","ID","98"')
})
