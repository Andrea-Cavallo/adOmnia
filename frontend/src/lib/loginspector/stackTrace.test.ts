import { describe, expect, it } from 'vitest'
import { frameCandidates, parseStackTrace } from './stackTrace'

const JAVA = `java.lang.NullPointerException: order is null
	at com.acme.orders.OrderService.create(OrderService.java:42)
	at org.springframework.web.servlet.DispatcherServlet.doDispatch(DispatcherServlet.java:1071)
	at java.base/java.lang.Thread.run(Thread.java:840)
Caused by: java.sql.SQLException: connection closed
	at com.acme.orders.OrderRepository.save(OrderRepository.java:88)
	... 12 more`

const GO = `panic: runtime error: invalid memory address
goroutine 17 [running]:
adomnia/internal/orders.(*Service).Create(0xc000102000)
	/home/ci/app/internal/orders/service.go:57 +0x1f
net/http.(*conn).serve(0xc0000b8000)
	/usr/local/go/src/net/http/server.go:1802 +0x1a3`

describe('parseStackTrace', () => {
  it('separates the Caused by chain and counts elided frames', () => {
    const parsed = parseStackTrace(JAVA)
    expect(parsed.language).toBe('java')
    expect(parsed.sections).toHaveLength(2)
    expect(parsed.sections[1].title).toContain('Caused by')
    expect(parsed.sections[1].elided).toBe(12)
    expect(parsed.frameCount).toBe(4)
  })

  it('marks framework frames without hiding them', () => {
    const frames = parseStackTrace(JAVA).sections.flatMap((section) => section.frames)
    expect(frames.map((frame) => frame.origin)).toEqual(['application', 'framework', 'framework', 'application'])
    expect(frames[1].originReason).toContain('org.springframework.')
  })

  it('pairs a Go function line with the location line below it', () => {
    const parsed = parseStackTrace(GO)
    expect(parsed.language).toBe('go')
    const frames = parsed.sections.flatMap((section) => section.frames)
    expect(frames[0]).toMatchObject({ file: '/home/ci/app/internal/orders/service.go', line: 57, origin: 'application' })
    expect(frames[1]).toMatchObject({ origin: 'framework', originReason: 'Go standard library' })
  })

  it('treats a custom GOPATH module cache and a Windows GOROOT as framework', () => {
    const stack = [
      'go.opentelemetry.io/otel/sdk/trace.recordStackTrace()',
      '\tC:/Users/dev/GO-WORKSPACE/pkg/mod/go.opentelemetry.io/otel/sdk@v1.38.0/trace/span.go:570 +0x45',
      'runtime.goexit()',
      '\tC:/Program Files/Go/src/runtime/asm_amd64.s.go:1700 +0x1',
      'main.main()',
      '\tC:/src/app/main.go:45 +0x2c',
    ].join('\n')
    expect(parseStackTrace(stack).sections.flatMap((section) => section.frames).map((frame) => frame.origin)).toEqual(['framework', 'framework', 'application'])
  })

  it('reads javascript and python frames', () => {
    const js = parseStackTrace('Error: boom\n    at handler (/srv/app/src/index.js:10:5)')
    expect(js.sections[0].frames[0]).toMatchObject({ function: 'handler', file: '/srv/app/src/index.js', line: 10 })
    const py = parseStackTrace('Traceback (most recent call last):\n  File "/srv/app/main.py", line 12, in handler')
    expect(py.sections[0].frames[0]).toMatchObject({ file: '/srv/app/main.py', line: 12, function: 'handler' })
  })
})

describe('parseStackTrace performance (F-4a33d73127, F-9457a40160)', () => {
  it('handles a crafted over-long JS line without quadratic backtracking', () => {
    // 64KB single line: the language-detection and frame regexes backtrack
    // quadratically on it when no line-length cap is applied.
    const stack = `Error: boom\n${' at '.repeat(16000)}x`
    const start = performance.now()
    parseStackTrace(stack)
    expect(performance.now() - start).toBeLessThan(100)
  })

  it('handles a crafted over-long Go function line without polynomial backtracking', () => {
    // 40KB function line: GO_FUNCTION backtracks polynomially when the line
    // is not skipped before the exec.
    const stack = `panic: x\ngoroutine 1 [running]:\n${'a.'.repeat(20000)}x\n\t/srv/app/main.go:10 +0x1`
    const start = performance.now()
    parseStackTrace(stack)
    expect(performance.now() - start).toBeLessThan(100)
  })
})

describe('frameCandidates', () => {
  it('offers path suffixes, longest first, for a build-machine path', () => {
    const frame = parseStackTrace(GO).sections[0].frames[0]
    expect(frameCandidates(frame).slice(0, 2)).toEqual([
      'home/ci/app/internal/orders/service.go',
      'ci/app/internal/orders/service.go',
    ])
  })

  it('rebuilds the package directory for a bare java file name', () => {
    const frame = parseStackTrace(JAVA).sections[0].frames[0]
    expect(frameCandidates(frame)).toEqual(['com/acme/orders/OrderService.java', 'OrderService.java'])
  })
})
