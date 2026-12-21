// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot } from 'react-dom/client'
import { expect, it, vi } from 'vitest'
import { KafkaPanel } from './KafkaPanel'
import { loadLastBrokerConnection } from '@/lib/brokerConnections'
import { sidecarFetch } from '@/lib/useServerPort'

const storage = vi.hoisted(() => new Map<string, string>())
vi.mock('@/wailsjs/go/main/App', async importOriginal => ({
  ...await importOriginal<object>(),
  StorageGet: async (_bucket: string, key: string) => storage.get(key) ?? '',
  StoragePut: async (_bucket: string, key: string, value: string) => storage.set(key, value),
}))
vi.mock('@/lib/useServerPort', async importOriginal => ({
  ...await importOriginal<object>(),
  useServerPort: () => 48000,
  sidecarFetch: vi.fn(),
}))

it('restores a checked cluster without opening settings or consuming records on mount', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const el = document.createElement('div')
  const root = createRoot(el)
  const payload = JSON.stringify({ id: 'a'.repeat(230) })
  const copy = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue(undefined)
  const post = vi.mocked(sidecarFetch)
  post.mockImplementation(async () => new Response(JSON.stringify({ ok: true, topics: ['orders'], messages: [{ value: payload, partition: 0, offset: 1 }] })))
  try {
    await act(async () => root.render(<KafkaPanel embedded initial={{ brokers: 'localhost:29092', topic: 'orders' }} />))
    expect(post).not.toHaveBeenCalled()
    const read = Array.from(el.querySelectorAll('button')).find(b => b.textContent?.includes('Read messages'))
    await act(async () => { read!.click() })
    await act(async () => { el.querySelector<HTMLButtonElement>('.broker-copy')!.click() })
    expect(copy).toHaveBeenCalledWith(payload)
    const click = (text: string) => {
      const button = Array.from(el.querySelectorAll('button')).find(b => b.textContent === text)
      expect(button).toBeDefined()
      act(() => button!.click())
    }
    act(() => el.querySelector<HTMLButtonElement>('button.broker-record')!.click())
    expect(el.querySelector('[data-token="key"]')?.textContent).toBe('"id"')
    click('Raw')
    expect(el.querySelector('.kafka-payload')?.textContent).toBe(payload)
    click('Metadata')
    expect(el.querySelector('.broker-inspector')?.textContent).toContain('Headers')
    click('Payload')
    expect(el.querySelectorAll('.kafka-code-line').length).toBeGreaterThan(1)
    act(() => root.render(null))
    const initial = await loadLastBrokerConnection('kafka')
    expect(initial).toMatchObject({ brokers: 'localhost:29092', topic: 'orders', reconnect: true })
    post.mockClear()
    await act(async () => root.render(<KafkaPanel embedded initial={initial ?? {}} />))
    expect(post).toHaveBeenCalledTimes(1)
    expect(post.mock.calls[0][0]).toContain('/kafka/cluster-overview')
    expect(JSON.parse(String(post.mock.calls[0][1]?.body)).config.brokers).toEqual(['localhost:29092'])
  } finally {
    act(() => root.unmount())
    copy.mockRestore()
    vi.unstubAllGlobals()
  }
})

it('filters internal topics and loads the newly selected partition list without reading messages', async () => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
  const el = document.createElement('div')
  const root = createRoot(el)
  const post = vi.mocked(sidecarFetch)
  post.mockClear()
  post.mockImplementation(async url => new Response(JSON.stringify(String(url).includes('topic-detail')
    ? { ok: true, topic: 'payments', partitions: [{ id: 2, leader: 1, replicas: [1, 2], isr: [1], messages: 7 }] }
    : { ok: true, topics: ['orders', 'payments', '__consumer_offsets'] })))
  try {
    await act(async () => root.render(<KafkaPanel embedded requestedTab="topics" initial={{ brokers: 'localhost:9092', topic: 'orders' }} />))
    await act(async () => el.querySelector<HTMLButtonElement>('[aria-label="List topics"]')!.click())
    await act(async () => el.querySelector<HTMLButtonElement>('.ks-scope button:nth-child(2)')!.click())
    expect(el.querySelector('.ks-list')?.textContent).not.toContain('__consumer_offsets')
    await act(async () => el.querySelector<HTMLButtonElement>('[title="payments"]')!.click())
    expect(el.querySelector('.ks-partitions[data-state="lag"]')?.textContent).toContain('p2')
    expect(post).toHaveBeenCalledTimes(2)
  } finally {
    act(() => root.unmount())
    vi.unstubAllGlobals()
  }
})
