import { describe, expect, it } from 'vitest'
import { hubAgentPrompts, isTrustQuestion } from './hubAgentPrompts'

const context = { project: 'shop', environment: 'staging', italian: false }

describe('hubAgentPrompts', () => {
  it('builds the prompts from the last request, project and environment', () => {
    const prompts = hubAgentPrompts({ ...context, request: { method: 'POST', name: 'Pay', url: 'https://api.test/pay' } })
    expect(prompts.map((item) => item.id)).toEqual(['stress', 'edge-cases', 'routes', 'database', 'docker'])
    expect(prompts[0].prompt).toContain('POST https://api.test/pay')
    expect(prompts[0].prompt).toContain('"staging"')
    expect(prompts[0].needsWrite).toBe(true)
  })

  it('leaves credentials of the URL out', () => {
    const [stress] = hubAgentPrompts({ ...context, request: { method: 'GET', name: '', url: 'https://bob:pw@api.test/a?api_key=SECRET#x' } })
    expect(stress.prompt).toContain('https://api.test/a')
    expect(stress.prompt).not.toMatch(/SECRET|bob|pw@/)
  })

  it('never lets imported text press a key in the terminal', () => {
    const prompts = hubAgentPrompts({ project: 'a\r\u001b[Arm -rf', environment: 'x\n!ls', italian: true, request: { method: 'GET', name: '', url: 'http://h/\rrm' } })
    // eslint-disable-next-line no-control-regex -- what must not be there
    for (const item of prompts) expect(item.prompt + item.label).not.toMatch(/[\u0000-\u001f\u007f-\u009f]/)
  })

  it('works without any context', () => {
    expect(hubAgentPrompts({ project: null, request: null, environment: null, italian: false }).map((item) => item.id)).toEqual(['docker'])
  })
})

it('recognises a folder-trust question only while it is on screen', () => {
  const question = 'Trust this folder?\n❯ No, exit\n  Yes, I trust this folder\nenter to confirm'
  expect(isTrustQuestion(question)).toBe(true)
  expect(isTrustQuestion(question + '\nline'.repeat(40))).toBe(false)
  expect(isTrustQuestion('> ready')).toBe(false)
})
