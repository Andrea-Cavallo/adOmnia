import { Bug, Container, FlaskConical, FlaskRound, Hammer, Play, Save, Square } from 'lucide-react'
import { ContextMenu, type ContextMenuItem } from '@/components/ui/ContextMenu'
import type { CodeStudioRunTarget } from './codeStudioRunTargets'
import { isJavaTarget } from './codeStudioJavaTargets'
import { isPythonTarget } from './codeStudioPythonTargets'
import { isRustTarget, isRustTestTarget } from './codeStudioRustTargets'
import { isNativeTarget } from './codeStudioNativeTargets'
import { REMOTE_UNAVAILABLE } from './codeStudioCommands'

export type CodeStudioRunTargetAction = 'run' | 'debug' | 'coverage' | 'fuzz' | 'build' | 'buildRun' | 'down' | 'save'

interface CodeStudioRunTargetMenuProps {
  /** Remote SSH project: on the server only Go programs and tests can be debugged. */
  remote: boolean
  target: CodeStudioRunTarget
  x: number
  y: number
  onAction: (target: CodeStudioRunTarget, action: CodeStudioRunTargetAction) => void
  onClose: () => void
}

function itemsFor(target: CodeStudioRunTarget): ContextMenuItem[] {
  if (isNativeTarget(target)) {
    return [{ id: 'run', label: `Build & Run '${target.name}'`, icon: Play, iconClassName: 'text-success' }]
  }
  if (isJavaTarget(target)) {
    const label = target.kind === 'java-main' ? target.className.slice(target.className.lastIndexOf('.') + 1) : target.name
    const items: ContextMenuItem[] = [{ id: 'run', label: `Run '${label}'`, icon: Play, iconClassName: 'text-success' }]
    items.push({ id: 'debug', label: `Debug '${label}'`, icon: Bug, iconClassName: 'text-info', shortcut: 'Shift+F9' })
    return items
  }
  if (isRustTestTarget(target)) {
    return [
      { id: 'run', label: `Run '${target.name}'`, icon: Play, iconClassName: 'text-success' },
      { id: 'debug', label: `Debug '${target.name}'`, icon: Bug, iconClassName: 'text-info', shortcut: 'Shift+F9' },
    ]
  }
  if (isPythonTarget(target) || isRustTarget(target)) {
    return [
      { id: 'run', label: `Run '${target.name}'`, icon: Play, iconClassName: 'text-success' },
      { id: 'debug', label: `Debug '${target.name}'`, icon: Bug, iconClassName: 'text-info', shortcut: 'Shift+F9' },
    ]
  }
  if (target.kind === 'make') {
    return [
      { id: 'run', label: `Run 'make ${target.name}'`, icon: Play, iconClassName: 'text-success' },
      { id: 'save', label: 'Save as Run Configuration…', icon: Save, separatorBefore: true },
    ]
  }
  if (target.kind === 'compose') {
    return target.name
      ? [{ id: 'run', label: `Compose Up '${target.name}'`, icon: Play, iconClassName: 'text-success' }, { id: 'save', label: 'Save as Run Configuration…', icon: Save, separatorBefore: true }]
      : [
          { id: 'run', label: 'Compose Up (all services)', icon: Play, iconClassName: 'text-success' },
          { id: 'down', label: 'Compose Down', icon: Square, iconClassName: 'text-danger' },
          { id: 'save', label: 'Save as Run Configuration…', icon: Save, separatorBefore: true },
        ]
  }
  if (target.kind === 'docker') {
    const stage = target.name ? ` '${target.name}'` : ''
    return [
      { id: 'build', label: `Build image${stage}`, icon: Hammer },
      { id: 'buildRun', label: `Build & Run container${stage}`, icon: Container, iconClassName: 'text-success' },
      { id: 'save', label: 'Save as Run Configuration…', icon: Save, separatorBefore: true },
    ]
  }
  if (target.kind === 'fuzz') {
    return [
      { id: 'run', label: `Run seed corpus '${target.name}'`, icon: Play, iconClassName: 'text-success' },
      { id: 'fuzz', label: `Fuzz '${target.name}' for 30 seconds`, icon: FlaskConical, iconClassName: 'text-accent' },
      { id: 'debug', label: `Debug seed corpus '${target.name}'`, icon: Bug, iconClassName: 'text-info', separatorBefore: true },
    ]
  }
  const name = target.kind === 'main' ? 'main' : target.name
  const items: ContextMenuItem[] = [
    { id: 'run', label: `Run '${name}'`, icon: Play, iconClassName: 'text-success' },
    { id: 'debug', label: `Debug '${name}'`, icon: Bug, iconClassName: 'text-info', shortcut: target.kind === 'main' ? 'Shift+F9' : undefined },
  ]
  if (target.kind === 'test' || target.kind === 'example') items.push({ id: 'coverage', label: `Run '${name}' with Coverage`, icon: FlaskRound, iconClassName: 'text-accent' })
  return items
}

/** Menu del ▶ nel gutter: Run, Debug e Coverage per Go; Run/Build/Build & Run per make e Docker. */
export function CodeStudioRunTargetMenu({ remote, target, x, y, onAction, onClose }: CodeStudioRunTargetMenuProps) {
  const debugUnavailable = remote && (isJavaTarget(target) || isRustTestTarget(target) || isPythonTarget(target) || isRustTarget(target))
  return (
    <ContextMenu
      appearance="studio"
      x={x}
      y={y}
      items={itemsFor(target).map((item) => debugUnavailable && item.id === 'debug' ? { ...item, disabled: true, disabledReason: REMOTE_UNAVAILABLE } : item)}
      onSelect={(id) => { onClose(); onAction(target, id as CodeStudioRunTargetAction) }}
      onClose={onClose}
    />
  )
}
