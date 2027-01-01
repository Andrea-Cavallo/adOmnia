import { normalizePath, unitForPath, type ProjectRef } from '@/lib/code-studio/projectUnits'

/** ▶ nel gutter dei sorgenti Blood: `pub fn main()`. Solo lettura del testo. */
export interface CodeStudioBloodRunTarget {
  line: number
  kind: 'blood-main'
  name: string
  relativePath: string
  /** Entry per `blood run`: `<namespace>.main`. Assente se il file non dichiara un namespace. */
  entry?: string
}

const FN_MAIN = /^(?:pub\s+|priv\s+)?fn\s+main\s*\(/
const NAMESPACE = /^namespace\s+([\w.]+)/m

export function isBloodTarget(target: { kind: string }): target is CodeStudioBloodRunTarget {
  return target.kind === 'blood-main'
}

export function findBloodTargets(relativePath: string, text: string): CodeStudioBloodRunTarget[] {
  const index = text.split(/\r?\n/).findIndex((line) => FN_MAIN.test(line))
  if (index < 0) return []
  const namespace = NAMESPACE.exec(text)?.[1]
  return [{ line: index + 1, kind: 'blood-main', name: 'main', relativePath, ...(namespace ? { entry: `${namespace}.main` } : {}) }]
}

/** Dentro un package si avvia l'entry dalla cartella di `package.blood`; un file sciolto si avvia da solo. */
export function bloodRunRequest(project: ProjectRef, target: CodeStudioBloodRunTarget): { language: string; target: string; workingDirectory: string; programArguments: string[] } {
  const units = (project.units ?? []).filter((unit) => unit.language === 'blood')
  const unit = target.entry ? unitForPath({ ...project, units }, target.relativePath) : null
  if (unit && target.entry) {
    const workingDirectory = normalizePath(unit.root).slice(normalizePath(project.rootPath).length + 1)
    return { language: 'blood', target: 'blood', workingDirectory, programArguments: ['run', target.entry] }
  }
  const slash = target.relativePath.lastIndexOf('/')
  return { language: 'blood', target: 'blood', workingDirectory: slash < 0 ? '' : target.relativePath.slice(0, slash), programArguments: ['run', target.relativePath.slice(slash + 1)] }
}

/** `blood run …`, also with a path, `.exe` or global flags before the subcommand: not `blood test` or `blood build`. */
const BLOOD_RUN = /^(?:"?[^"]*[\\/])?blood(?:\.exe)?"?(?:\s+-\S+)*\s+run(?:\s|$)/i

/** Is this execution a Blood program: `blood run`, or the built program of a Blood unit (*Executable*). */
export function isBloodRun(execution: { kind: string; command: string; workingDirectory: string }, project: ProjectRef | null | undefined): boolean {
  if (BLOOD_RUN.test(execution.command)) return true
  return execution.kind === 'binary' && unitForPath(project, execution.workingDirectory)?.language === 'blood'
}
