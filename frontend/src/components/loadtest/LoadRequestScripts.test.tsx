import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { LoadRequestScripts, type LoadScriptEditing } from './LoadRequestScripts'

const base = { enabled: true, disabled: false, onToggle: () => {}, setup: null }
const editing = (patch: Partial<LoadScriptEditing> = {}): LoadScriptEditing => ({ onChange: () => {}, onSave: () => {}, saved: false, onRunOnce: () => {}, running: false, runs: null, ...patch })

describe('Performance Lab request scripts', () => {
  it('stays read only outside the lab tab', () => {
    const html = renderToStaticMarkup(<LoadRequestScripts {...base} scripts={{ pre: '', post: '', tests: '' }} />)
    expect(html).toContain('Read only')
    expect(html).toContain('Add one in API Core')
    expect(html).not.toContain('Run once')
  })

  it('offers editing, Run once and Save in the lab, even with no script yet', () => {
    const html = renderToStaticMarkup(<LoadRequestScripts {...base} scripts={{ pre: '', post: '', tests: '' }} editing={editing()} />)
    expect(html).toContain('Editable in this lab')
    expect(html).toContain('Run once')
    expect(html).toContain('Save to request')
    expect(html).not.toContain('Add one in API Core')
  })

  it('shows Saved and the inline run results', () => {
    const runs = [{ phase: 'tests' as const, passed: false, durationMs: 2, tests: [{ name: 'ok', passed: false }], logs: ['hello'], error: 'boom' }]
    const html = renderToStaticMarkup(<LoadRequestScripts {...base} scripts={{ pre: '', post: '', tests: 'pm.test()' }} editing={editing({ saved: true, runs })} />)
    expect(html).toContain('Saved')
    expect(html).toContain('Tests failed')
    expect(html).toContain('0/1 tests')
    expect(html).toContain('boom')
  })
})
