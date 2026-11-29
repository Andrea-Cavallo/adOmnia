import { describe, expect, it } from 'vitest'
import type { TreeNode } from '@/lib/types'
import { httpRequestsOf, preparedScenarioFiles } from './loadTestPrepare'

const req = (id: string, name: string, method = 'GET') => ({ id, name, method, url: `{{baseUrl}}/${id}`, headers: [], params: [], body: '' }) as unknown as TreeNode

describe('prepare load tests', () => {
  it('collects HTTP requests from nested folders and skips other protocols', () => {
    const tree = [req('a', 'List'), { id: 'f', name: 'F', type: 'folder', children: [req('b', 'Create', 'POST'), req('w', 'Socket', 'WS')] }] as TreeNode[]
    expect(httpRequestsOf(tree).map((r) => r.id)).toEqual(['a', 'b'])
  })

  it('names files after the requests, keeps {{variables}} and disambiguates duplicates', () => {
    const files = preparedScenarioFiles(httpRequestsOf([req('a', 'Get user'), req('b', 'Get user')]))
    expect(files.map((f) => f.name)).toEqual(['Get user', 'Get user (2)'])
    expect(files[0].target.request).toMatchObject({ url: '{{baseUrl}}/a' })
    expect(files[0].workload).toMatchObject({ executor: 'vus', vus: 10, durationS: 30 })
  })
})
