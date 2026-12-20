import { describe, expect, it } from 'vitest'
import { consoleHeaderWidth, consoleLogLevel, consoleSegments } from './codeStudioLogLevels'

describe('consoleLogLevel', () => {
  it.each([
    ['2026/10/02 08:41:35 [ERROR] db down', 'error'],
    ['time=2026-10-02T08:41:35Z level=WARN msg="slow query"', 'warn'],
    ['{"time":"2026-10-02T08:41:35Z","level":"INFO","msg":"started"}', 'info'],
    ['2026-10-02T08:41:35.123Z\tDEBUG\tcache\thit', 'debug'],
    ['INFO[0000] listening on :8080', 'info'],
    ['panic: runtime error: index out of range', 'error'],
    ['--- FAIL: TestLogin (0.01s)', 'error'],
    ['ok  \texample.com/app\t0.012s', 'success'],
    ['--- PASS: TestLogin (0.00s)', 'success'],
    ['mongo-1  | {"t":{"$date":"2026-12-20T09:07:11Z"},"s":"W","c":"NETWORK"}', 'warn'],
  ])('%s → %s', (line, level) => {
    expect(consoleLogLevel(line)).toBe(level)
  })

  it('ignores plain lines and level words deep inside the message', () => {
    expect(consoleLogLevel('2026/10/02 08:41:35 listening on :8080')).toBeNull()
    expect(consoleLogLevel('2026/10/02 08:41:35 user clicked the button that shows the error page')).toBeNull()
  })
})

describe('consoleSegments', () => {
  it('splits timestamp, level token and message', () => {
    expect(consoleSegments('2026/10/02 08:41:35 [WARN] disk 91%')).toEqual([
      { text: '2026/10/02 08:41:35', kind: 'timestamp' },
      { text: ' [', kind: 'text' },
      { text: 'WARN', kind: 'level' },
      { text: '] disk 91%', kind: 'text' },
    ])
  })

  it('leaves lines without a header untouched', () => {
    expect(consoleSegments('hello')).toEqual([{ text: 'hello', kind: 'text' }])
  })
})

describe('console header', () => {
  it('splits a Spring Boot line into timestamp, level, thread and logger', () => {
    const segments = consoleSegments('09:46:34.945  INFO [blic.shipments]] KafkaFetchRecords        : Connecting')
    expect(segments.map((segment) => segment.kind)).toEqual(['timestamp', 'text', 'level', 'thread', 'logger', 'text'])
    expect(segments[segments.length - 1].text).toBe('Connecting')
    expect(consoleHeaderWidth(segments)).toBe('09:46:34.945  INFO [blic.shipments]] KafkaFetchRecords        : '.length)
  })

  it('colours a docker compose JSON line by key and value', () => {
    const segments = consoleSegments('mongo-1   | {"s":"I","id":22944,"ok":true}')
    expect(segments[0]).toEqual({ text: 'mongo-1   | ', kind: 'source' })
    expect(segments.filter((segment) => segment.kind === 'json-key').map((segment) => segment.text)).toEqual(['"s"', '"id"', '"ok"'])
    expect(segments.find((segment) => segment.kind === 'json-number')?.text).toBe('22944')
    expect(segments.find((segment) => segment.kind === 'json-literal')?.text).toBe('true')
    expect(consoleHeaderWidth(segments)).toBe(12)
  })
})
