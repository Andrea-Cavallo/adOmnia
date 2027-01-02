/**
 * The form of an agent question (ACP elicitation/create): a flat JSON Schema with
 * primitive fields. The schema comes from the agent, so every part of it is checked.
 */
export interface AgentFormOption { value: string; label: string; description?: string }

export interface AgentFormField {
  key: string
  kind: 'text' | 'number' | 'integer' | 'boolean' | 'select' | 'multi'
  label: string
  description?: string
  required: boolean
  options: AgentFormOption[]
  initial: AgentFormValue
  min?: number
  max?: number
}

export type AgentFormValue = string | boolean | string[]
export type AgentFormContent = Record<string, string | number | boolean | string[]>

const record = (value: unknown): Record<string, unknown> => (value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : {})
const text = (value: unknown): string | undefined => (typeof value === 'string' && value ? value : undefined)
const count = (value: unknown): number | undefined => (typeof value === 'number' ? value : undefined)

/** `enum` holds plain values, `oneOf`/`anyOf` titled ones. */
function options(schema: Record<string, unknown>): AgentFormOption[] {
  const titled = [schema.oneOf, schema.anyOf].find((entry) => Array.isArray(entry)) as unknown[] | undefined
  if (titled) {
    return titled.map((entry) => record(entry)).filter((entry) => typeof entry.const === 'string')
      .map((entry) => ({ value: entry.const as string, label: text(entry.title) ?? entry.const as string, description: text(entry.description) }))
  }
  return (Array.isArray(schema.enum) ? schema.enum : []).filter((value): value is string => typeof value === 'string').map((value) => ({ value, label: value }))
}

export function agentFormFields(schema: unknown): AgentFormField[] {
  const form = record(schema)
  const required = Array.isArray(form.required) ? form.required : []
  return Object.entries(record(form.properties)).map(([key, raw]) => {
    const property = record(raw)
    const multi = property.type === 'array'
    const choices = options(multi ? record(property.items) : property)
    const kind = multi ? 'multi' : choices.length ? 'select' : property.type === 'boolean' || property.type === 'number' || property.type === 'integer' ? property.type : 'text'
    const preset = property.default
    return {
      key, kind, options: choices, required: required.includes(key),
      label: text(property.title) ?? key,
      description: text(property.description),
      initial: kind === 'multi' ? (Array.isArray(preset) ? preset.filter((value): value is string => typeof value === 'string') : [])
        : kind === 'boolean' ? preset === true
          : typeof preset === 'string' || typeof preset === 'number' ? String(preset) : '',
      min: count(multi ? property.minItems : property.minimum),
      max: count(multi ? property.maxItems : property.maximum),
    }
  })
}

/** The values to send, or the first problem to show. Empty optional fields are left out. */
export function agentFormContent(fields: AgentFormField[], values: Record<string, AgentFormValue>): { content: AgentFormContent } | { field: string; error: string } {
  const content: AgentFormContent = {}
  for (const field of fields) {
    const value = values[field.key] ?? field.initial
    if (typeof value === 'boolean') { content[field.key] = value; continue }
    if (!(Array.isArray(value) ? value.length : value.trim())) {
      if (field.required) return { field: field.key, error: 'An answer is needed here.' }
      continue
    }
    if (field.kind === 'number' || field.kind === 'integer') {
      const number = Number(value)
      if (!Number.isFinite(number) || (field.kind === 'integer' && !Number.isInteger(number))) return { field: field.key, error: field.kind === 'integer' ? 'Enter a whole number.' : 'Enter a number.' }
      if (field.min !== undefined && number < field.min) return { field: field.key, error: `The lowest value is ${field.min}.` }
      if (field.max !== undefined && number > field.max) return { field: field.key, error: `The highest value is ${field.max}.` }
      content[field.key] = number
      continue
    }
    if (Array.isArray(value)) {
      if (field.min !== undefined && value.length < field.min) return { field: field.key, error: `Choose at least ${field.min}.` }
      if (field.max !== undefined && value.length > field.max) return { field: field.key, error: `Choose at most ${field.max}.` }
    }
    content[field.key] = value
  }
  return { content }
}
