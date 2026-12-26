import { ExecuteHTTP } from '@/wailsjs/go/main/App'
import type { GoHTTPResponse } from './sendRequest'

/** Reads a text document with the app's HTTP client: same network path as a request (proxy, CA, SSH route), no CORS. */
export async function httpText(url: string, init: { method?: string; headers?: Record<string, string>; body?: string } = {}): Promise<string> {
  const response = JSON.parse(await ExecuteHTTP(JSON.stringify({
    method: init.method ?? 'GET', url, headers: init.headers ?? {}, body: init.body ?? '', timeoutMs: 30000, followRedirects: true,
  }))) as GoHTTPResponse
  if (response.error) throw new Error(response.error.message)
  if (response.status < 200 || response.status >= 300) throw new Error(`HTTP ${response.status}: ${(response.body || response.statusText || '').slice(0, 200)}`)
  return response.body
}
