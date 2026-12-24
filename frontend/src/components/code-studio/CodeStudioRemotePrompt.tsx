import { useRef } from 'react'
import type { Prompt } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client/models'
import { CodeStudioAlert, CodeStudioButton, CodeStudioField, CodeStudioModal } from './CodeStudioModal'

const TITLE: Record<string, string> = { secret: 'Sign in to the server', confirm: 'Verify the host key', notice: 'Confirm on your security key' }

interface CodeStudioRemotePromptProps {
  ask: Prompt
  /** null refuses the question and stops the sign-in. */
  onAnswer: (answer: string | null) => void
}

/** One question of ssh during a Remote SSH sign-in. The typed text lives only in the input, never in state. */
export function CodeStudioRemotePrompt({ ask, onAnswer }: CodeStudioRemotePromptProps) {
  const input = useRef<HTMLInputElement>(null)
  const secret = ask.kind === 'secret'
  const confirm = ask.kind === 'confirm'
  return (
    <CodeStudioModal open persistent elevated onClose={() => onAnswer(null)} size="sm" className="gs-nothing-soft"
      title={TITLE[ask.kind] ?? TITLE.secret} subtitle={<span className="gs-mono">SSH · {ask.host}</span>}
      footer={<>
        <CodeStudioButton variant="ghost" onClick={() => onAnswer(null)}>Cancel</CodeStudioButton>
        {secret && <CodeStudioButton variant="primary" type="submit" form="remote-ssh-prompt">Continue</CodeStudioButton>}
        {confirm && <CodeStudioButton variant="primary" onClick={() => onAnswer('yes')}>Trust and continue</CodeStudioButton>}
      </>}>
      <form id="remote-ssh-prompt" className="flex flex-col gap-4" onSubmit={(event) => { event.preventDefault(); if (secret) onAnswer(input.current?.value ?? '') }}>
        {ask.retry && secret && <CodeStudioAlert>The last answer was not accepted. Try again.</CodeStudioAlert>}
        {secret
          ? <CodeStudioField label={<span className="whitespace-pre-wrap break-words normal-case">{ask.text}</span>} hint="Used only for this sign-in: it is not saved or logged.">
              <input ref={input} data-autofocus type="password" autoComplete="off" spellCheck={false} className="gs-input gs-mono" />
            </CodeStudioField>
          : <p className="gs-mono whitespace-pre-wrap break-words text-[12px]">{ask.text}</p>}
      </form>
    </CodeStudioModal>
  )
}
