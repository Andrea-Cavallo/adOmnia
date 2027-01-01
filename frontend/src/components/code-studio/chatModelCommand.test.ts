import { describe, expect, it } from 'vitest'
import type { AgentSessionControls } from '@/lib/milk-api'
import { isModelCommand, localModelControl, modelChoices, modelFilter } from './chatModelCommand'

const controls = {
  root: '/p',
  images: false,
  controls: [
    { id: 'model', name: 'Model', category: 'model', type: 'select', currentValue: 'deepseek/deepseek-v4-pro', options: [
      { value: 'deepseek/deepseek-v4-pro', name: 'deepseek · DeepSeek V4 Pro' },
      { value: 'mistral/devstral-medium', name: 'mistral · Devstral Medium' },
      { value: 'group', name: 'Xiaomi', options: [{ value: 'xiaomi/mimo-v2', name: 'xiaomi · MiMo V2' }] },
    ] },
    { id: 'thinking', name: 'Thinking', category: 'thought_level', type: 'select', currentValue: 'low', options: [{ value: 'low', name: 'low' }] },
  ],
} as unknown as AgentSessionControls

describe('/model in the agent chat', () => {
  it('is handled by the chat when the agent has a model control but no /model command (Pi over RPC)', () => {
    expect(localModelControl(controls, [])?.id).toBe('model')
  })

  it('leaves /model to an agent that advertises its own command', () => {
    expect(localModelControl(controls, [{ name: 'model', description: 'Agent model picker' }])).toBeNull()
  })

  it('does nothing without a model control', () => {
    expect(localModelControl(null, [])).toBeNull()
    expect(localModelControl({ ...controls, controls: [controls.controls[1]] }, [])).toBeNull()
  })

  it('lists every model, option groups included, and marks the current one', () => {
    const choices = modelChoices(controls.controls[0], '')
    expect(choices.map((choice) => choice.value)).toEqual(['deepseek/deepseek-v4-pro', 'mistral/devstral-medium', 'xiaomi/mimo-v2'])
    expect(choices.find((choice) => choice.current)?.value).toBe('deepseek/deepseek-v4-pro')
  })

  it('filters by every word of the name or id', () => {
    expect(modelChoices(controls.controls[0], 'mistral dev').map((choice) => choice.value)).toEqual(['mistral/devstral-medium'])
    expect(modelChoices(controls.controls[0], 'mimo').map((choice) => choice.value)).toEqual(['xiaomi/mimo-v2'])
  })

  it('recognizes the command and its filter, never a normal prompt', () => {
    expect(isModelCommand('/model')).toBe(true)
    expect(isModelCommand('  /models mistral ')).toBe(true)
    expect(isModelCommand('/modelling is hard')).toBe(false)
    expect(isModelCommand('explain /model')).toBe(false)
    expect(modelFilter('/model')).toBeNull()
    expect(modelFilter('/model ')).toBe('')
    expect(modelFilter('/model  mistral')).toBe('mistral')
  })
})
