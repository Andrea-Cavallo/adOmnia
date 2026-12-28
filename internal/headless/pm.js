// The pm.* API of scripts run without the app. Keep it in step with frontend/src/lib/scriptRuntime.ts:
// the same script must pass or fail in both.
(function (native) {
  const show = (value) => JSON.stringify(value)
  const fail = (message) => { throw new Error('expectation failed: ' + message) }
  const deepEqual = (a, b) => {
    if (Object.is(a, b)) return true
    if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null || Array.isArray(a) !== Array.isArray(b)) return false
    const keys = Object.keys(a)
    return keys.length === Object.keys(b).length && keys.every((key) => Object.prototype.hasOwnProperty.call(b, key) && deepEqual(a[key], b[key]))
  }
  const includes = (actual, expected) => (typeof actual === 'string' ? actual.includes(String(expected)) : Array.isArray(actual) && actual.includes(expected))
  const expect = (actual) => {
    const check = (ok, message) => { if (!ok) fail(message) }
    const equal = (expected) => check(actual === expected, `${show(actual)} does not equal ${show(expected)}`)
    const eql = (expected) => check(deepEqual(actual, expected), `${show(actual)} does not deeply equal ${show(expected)}`)
    const include = (expected) => check(includes(actual, expected), `${show(actual)} does not contain ${show(expected)}`)
    const exists = () => check(actual !== undefined && actual !== null, 'value does not exist')
    const to = {
      equal, eql, deep: { equal: eql }, include, contain: include,
      match: (pattern) => check((pattern instanceof RegExp ? pattern : new RegExp(String(pattern))).test(String(actual)), `${show(actual)} does not match ${pattern}`),
      be: {
        above: (expected) => check(Number(actual) > Number(expected), `${actual} is not above ${expected}`),
        below: (expected) => check(Number(actual) < Number(expected), `${actual} is not below ${expected}`),
        true: () => check(actual === true, 'value is not true'),
        false: () => check(actual === false, 'value is not false'),
        ok: () => check(actual, 'value is not truthy'),
      },
    }
    // Both `to.exist` and `to.exist()` check.
    Object.defineProperty(to, 'exist', { get: () => { exists(); return exists } })
    return { to, not: { to: {
      equal: (expected) => check(actual !== expected, `${show(actual)} equals ${show(expected)}`),
      include: (expected) => check(!includes(actual, expected), `${show(actual)} contains ${show(expected)}`),
    } } }
  }
  const store = {
    get: (key) => native.get(String(key)), set: (key, value) => native.set(String(key), String(value)),
    unset: (key) => native.unset(String(key)), toObject: () => native.all(),
  }
  const { status, body, headers } = native.response
  const values = Object.assign({}, headers)
  Object.defineProperties(values, {
    all: { value: () => Object.entries(headers).map(([key, value]) => ({ key, value })) },
    get: { value: (name) => headers[Object.keys(headers).find((key) => key.toLowerCase() === String(name).toLowerCase())] },
  })
  return {
    environment: store, variables: store, expect,
    test: (name, run) => {
      try { run(); native.test(String(name), '') } catch (error) { native.test(String(name), error instanceof Error ? error.message : String(error)) }
    },
    response: {
      code: status, status, body, headers: values, text: () => body, json: () => JSON.parse(body || 'null'),
      to: { have: { status: (expected) => expect(status).to.equal(expected) } },
    },
  }
})
