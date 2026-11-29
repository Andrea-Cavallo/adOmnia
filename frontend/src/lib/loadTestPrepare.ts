/** "Prepare load tests" on a collection or folder: one scenario file per HTTP request. */
import type { RequestItem, TreeNode } from '@/lib/types'
import { saveScenarioFile, type LoadTestScenarioFile } from '@/lib/loadtest-api'

const NOT_HTTP = new Set(['WS', 'GRPC', 'SSE', 'SOCKETIO', 'MQTT', 'KAFKA'])

/** A starting point the user tunes in the drawer: 10 users for 30 s, p95 under 1 s, under 1% errors. */
export const DEFAULT_PREPARED_WORKLOAD = { executor: 'vus', vus: 10, durationS: 30 } as const
export const DEFAULT_PREPARED_GATES = { maxP95Ms: 1000, maxErrorPct: 1 } as const

/** The HTTP requests under these nodes, in tree order. */
export function httpRequestsOf(nodes: TreeNode[]): RequestItem[] {
  return nodes.flatMap((node) => {
    if ('type' in node && node.type === 'folder') return httpRequestsOf(node.children)
    const request = node as RequestItem
    return NOT_HTTP.has(String(request.method).toUpperCase()) ? [] : [request]
  })
}

/** Scenario files for the requests, named after them; two requests with the same name get "(2)", "(3)". */
export function preparedScenarioFiles(requests: RequestItem[]): LoadTestScenarioFile[] {
  const seen = new Map<string, number>()
  return requests.map((request) => {
    const base = (request.name?.trim() || `${request.method} ${request.url}`).slice(0, 70)
    const count = (seen.get(base.toLowerCase()) ?? 0) + 1
    seen.set(base.toLowerCase(), count)
    return {
      format: 'adomnia-loadtest', version: 1,
      name: count > 1 ? `${base} (${count})` : base,
      target: { kind: 'request', request: request as unknown as LoadTestScenarioFile['target']['request'] },
      workload: { ...DEFAULT_PREPARED_WORKLOAD },
      gates: { ...DEFAULT_PREPARED_GATES },
    } as LoadTestScenarioFile
  })
}

/** Writes them to <folder>/.adomnia/loadtests; returns the saved paths and the requests that failed. */
export async function prepareLoadTests(folder: string, requests: RequestItem[]): Promise<{ saved: string[]; failed: string[] }> {
  const saved: string[] = []
  const failed: string[] = []
  for (const file of preparedScenarioFiles(requests)) {
    try { saved.push(await saveScenarioFile(folder, file)) } catch (e) { failed.push(`${file.name}: ${e instanceof Error ? e.message : String(e)}`) }
  }
  return { saved, failed }
}
