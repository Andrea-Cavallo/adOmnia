import { describe, expect, it } from 'vitest'
import { buildJsonDiff, diffCounts } from './jsonDiff'
import { classInspect } from './classInspect'
import { yamlValidateResult } from './yamlValidate'

describe('extracted Power Tools helpers', () => {
  it('reports added, removed and changed JSON paths', () => {
    const diff = buildJsonDiff('{"id":1,"keep":true}', '{"id":2,"extra":"x"}')
    expect(diff.error).toBe('')
    expect(diff.equal).toBe(false)
    expect(diffCounts(diff.rows)).toEqual({ added: 1, removed: 1, changed: 1 })
  })

  it('rejects class files that do not start with CAFEBABE', () => {
    expect(classInspect('00000000', 'skeleton')).toContain('expected CAFEBABE')
  })

  it('marks invalid YAML as not ok', () => {
    expect(yamlValidateResult('service: [unterminated').ok).toBe(false)
    expect(yamlValidateResult('service: payments').ok).toBe(true)
  })
})
