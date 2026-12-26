// @vitest-environment happy-dom
import { act } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mocks = vi.hoisted(() => ({ AnswerPrompt: vi.fn(async () => undefined) }))
vi.mock('../../../bindings/github.com/Andrea-Cavallo/adOmnia/remotessh', () => mocks)

import { describeRemoteError, useRemoteSSHStore } from '@/stores/codeStudioRemoteSSH'
import { CodeStudioRemotePrompt } from './CodeStudioRemotePrompt'

const ask = { id: 'p1', host: 'dev@h', kind: 'secret', text: "Enter passphrase for key 'k':", retry: false }
let host: HTMLDivElement
let root: Root
const onAnswer = vi.fn()

const show = (extra: Partial<typeof ask> = {}) => act(async () => { root.render(<CodeStudioRemotePrompt ask={{ ...ask, ...extra }} onAnswer={onAnswer} />) })
const button = (label: string) => [...document.querySelectorAll('button')].find((item) => item.textContent === label)

describe('Remote SSH sign-in question', () => {
  beforeEach(() => {
    vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true)
    onAnswer.mockClear()
    host = document.body.appendChild(document.createElement('div'))
    root = createRoot(host)
  })
  afterEach(() => { act(() => root.unmount()); host.remove(); vi.unstubAllGlobals() })

  it('hides the typed passphrase and sends it as typed', async () => {
    await show()
    const input = document.querySelector('input')!
    expect(input.type).toBe('password')
    input.value = ' s3cret '
    act(() => { document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true })) })
    expect(onAnswer).toHaveBeenCalledExactlyOnceWith(' s3cret ')
  })

  it('says that the last answer was refused, and Cancel refuses the question', async () => {
    await show({ retry: true })
    expect(document.querySelector('[role=alert]')?.textContent).toContain('not accepted')
    act(() => button('Cancel')!.click())
    expect(onAnswer).toHaveBeenCalledExactlyOnceWith(null)
  })

  it('trusts the key of a bastion only on an explicit yes', async () => {
    await show({ kind: 'confirm', text: 'ED25519 key fingerprint is SHA256:x (yes/no)?' })
    expect(button('Continue')).toBeUndefined()
    act(() => button('Trust and continue')!.click())
    expect(onAnswer).toHaveBeenCalledExactlyOnceWith('yes')
  })
})

it('an answer goes to the backend and never stays in the store', async () => {
  useRemoteSSHStore.setState({ asks: [ask] } as never)
  await useRemoteSSHStore.getState().answerAsk('p1', 's3cret')
  expect(mocks.AnswerPrompt).toHaveBeenCalledExactlyOnceWith('p1', 's3cret', true)
  expect(JSON.stringify(useRemoteSSHStore.getState())).not.toContain('s3cret')
})

it('shows phase and recovery action of an error', () => {
  const error = Object.assign(new Error('Cannot resolve h.'), { cause: { phase: 'Network', action: 'Check the VPN.' } })
  expect(describeRemoteError(error)).toBe('Network: Cannot resolve h.\nCheck the VPN.')
  expect(describeRemoteError('plain')).toBe('plain')
})
