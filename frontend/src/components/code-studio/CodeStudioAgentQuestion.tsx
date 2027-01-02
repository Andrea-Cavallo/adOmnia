import { useId, useState, type FormEvent } from 'react'
import { agentFormContent, agentFormFields, type AgentFormContent, type AgentFormField, type AgentFormValue } from '@/lib/agentForm'
import type { MilkElicitationEvent } from '@/lib/milk-api'
import './codeStudioModal.css'

interface AgentQuestionProps {
  question: MilkElicitationEvent
  onAnswer: (action: 'accept' | 'decline', content?: AgentFormContent) => void
}

interface FieldProps {
  field: AgentFormField
  value: AgentFormValue
  error?: string
  onChange: (value: AgentFormValue) => void
}

function QuestionField({ field, value, error, onChange }: FieldProps) {
  const id = useId()
  const errorId = error ? `${id}-error` : undefined
  const hint = field.description && <span className="gs-hint">{field.description}</span>
  const problem = error && <span id={errorId} role="alert" className="text-[11.5px] text-danger">{error}</span>
  if (field.kind === 'boolean') {
    return <div className="gs-field"><label className="milk-question-option"><input type="checkbox" checked={value === true} onChange={(event) => onChange(event.target.checked)} /><span>{field.label}</span></label>{hint}</div>
  }
  if (field.kind === 'select' || field.kind === 'multi') {
    const multi = field.kind === 'multi'
    const chosen = Array.isArray(value) ? value : [value]
    return (
      <fieldset className="gs-field" aria-describedby={errorId}>
        <legend className="gs-label">{field.label}{field.required && ' *'}</legend>
        {hint}
        {field.options.map((option) => (
          <label key={option.value} className="milk-question-option">
            <input
              type={multi ? 'checkbox' : 'radio'}
              name={id}
              checked={chosen.includes(option.value)}
              onChange={(event) => onChange(multi ? (event.target.checked ? [...chosen.filter((entry): entry is string => typeof entry === 'string'), option.value] : chosen.filter((entry): entry is string => typeof entry === 'string' && entry !== option.value)) : option.value)}
            />
            <span>{option.label}{option.description && <span className="gs-hint block">{option.description}</span>}</span>
          </label>
        ))}
        {problem}
      </fieldset>
    )
  }
  return (
    <div className="gs-field">
      <label htmlFor={id} className="gs-label">{field.label}{field.required && ' *'}</label>
      {hint}
      <input id={id} className="gs-input" inputMode={field.kind === 'text' ? undefined : 'decimal'} value={String(value)} aria-invalid={!!error} aria-describedby={errorId} onChange={(event) => onChange(event.target.value)} />
      {problem}
    </div>
  )
}

/** A question of the agent, answered in the chat while its turn waits. */
export function CodeStudioAgentQuestion({ question, onAnswer }: AgentQuestionProps) {
  const fields = agentFormFields(question.schema)
  const [values, setValues] = useState<Record<string, AgentFormValue>>({})
  const [problem, setProblem] = useState<{ field: string; error: string } | null>(null)

  const submit = (event: FormEvent) => {
    event.preventDefault()
    const result = agentFormContent(fields, values)
    if ('error' in result) setProblem(result)
    else onAnswer('accept', result.content)
  }

  return (
    <form className="milk-permission milk-question" aria-label="Question from the agent" onSubmit={submit}>
      <p className="milk-permission-title whitespace-pre-wrap">{question.message}</p>
      {fields.map((field) => (
        <QuestionField
          key={field.key}
          field={field}
          value={values[field.key] ?? field.initial}
          error={problem?.field === field.key ? problem.error : undefined}
          onChange={(value) => { setProblem(null); setValues((current) => ({ ...current, [field.key]: value })) }}
        />
      ))}
      <div className="milk-permission-actions">
        <button type="submit" className="gs-btn gs-btn-sm gs-btn-primary">Send answer</button>
        <button type="button" className="gs-btn gs-btn-sm gs-btn-secondary" onClick={() => onAnswer('decline')}>Skip</button>
      </div>
    </form>
  )
}
