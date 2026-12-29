import type { GoIDEQuickRunKind } from '@/stores/codeStudio'
import { findToolTargets, type CodeStudioToolTarget } from './codeStudioToolTargets'
import { functionAtLine } from './codeStudioGoToTest'
import { findJavaTargets, type CodeStudioJavaRunTarget } from './codeStudioJavaTargets'
import { findPythonTargets, type CodeStudioPythonRunTarget } from './codeStudioPythonTargets'
import { findRustTargets, type CodeStudioRustRunTarget, type CodeStudioRustTestTarget } from './codeStudioRustTargets'
import { findBloodTargets, type CodeStudioBloodRunTarget } from './codeStudioBloodTargets'
import { findNativeTargets, type CodeStudioNativeRunTarget } from './codeStudioNativeTargets'

export type CodeStudioRunTargetKind = 'main' | 'test' | 'benchmark' | 'fuzz' | 'example'

/** Un ▶ del gutter: funzione Go, target make o stage Docker. */
export type CodeStudioRunTarget = CodeStudioGoRunTarget | CodeStudioToolTarget | CodeStudioJavaRunTarget | CodeStudioPythonRunTarget | CodeStudioRustRunTarget | CodeStudioRustTestTarget | CodeStudioNativeRunTarget | CodeStudioBloodRunTarget

export interface CodeStudioGoRunTarget {
  line: number
  kind: CodeStudioRunTargetKind
  name: string
  /** Package relativo alla radice del progetto, es. "./cmd/api" o ".". */
  packagePath: string
}

/** Clic sul ▶ del gutter: il punto serve per aprire il menu Run/Debug accanto al glifo. */
export type CodeStudioRunTargetHandler = (target: CodeStudioRunTarget, anchor: { x: number; y: number }) => void

export interface CodeStudioRunCommand {
  kind: 'run' | 'test'
  target: string
  programArguments: string[]
  label: string
}

const PACKAGE_MAIN = /^[ \t]*package[ \t]+main\b/m
const FUNC_MAIN = /^func\s+main\s*\(\s*\)/
const TEST_FUNC = /^func\s+((Test|Benchmark|Fuzz|Example)[A-Za-z0-9_]*)\s*\(/

function packagePathFor(relativePath: string): string {
  const slash = relativePath.lastIndexOf('/')
  return slash < 0 ? '.' : `./${relativePath.slice(0, slash)}`
}

function kindFor(prefix: string): CodeStudioRunTargetKind {
  if (prefix === 'Benchmark') return 'benchmark'
  if (prefix === 'Fuzz') return 'fuzz'
  if (prefix === 'Example') return 'example'
  return 'test'
}

/** Trova le righe eseguibili dal gutter: func main nei package main e le funzioni di test nei file _test.go. */
export function findRunTargets(relativePath: string, text: string, jdtMains?: ReadonlySet<string> | null): CodeStudioRunTarget[] {
  if (relativePath.endsWith('.java')) return findJavaTargets(relativePath, text, jdtMains)
  if (relativePath.toLowerCase().endsWith('.py')) return findPythonTargets(relativePath, text)
  if (relativePath.toLowerCase().endsWith('.rs')) return findRustTargets(relativePath, text)
  if (relativePath.toLowerCase().endsWith('.blood')) return findBloodTargets(relativePath, text)
  if (!relativePath.endsWith('.go')) {
    const native = findNativeTargets(relativePath, text)
    return native.length > 0 ? native : findToolTargets(relativePath, text)
  }
  const packagePath = packagePathFor(relativePath)
  const isTestFile = relativePath.endsWith('_test.go')
  const isMainPackage = !isTestFile && PACKAGE_MAIN.test(text)
  if (!isTestFile && !isMainPackage) return []
  const targets: CodeStudioGoRunTarget[] = []
  text.split(/\r?\n/).forEach((line, index) => {
    if (isMainPackage && FUNC_MAIN.test(line)) {
      targets.push({ line: index + 1, kind: 'main', name: 'main', packagePath })
      return
    }
    const match = isTestFile ? TEST_FUNC.exec(line) : null
    if (match) targets.push({ line: index + 1, kind: kindFor(match[2]), name: match[1], packagePath })
  })
  return targets
}

/**
 * Run Current Context (Ctrl+Shift+F10): in un _test.go il test che contiene il cursore,
 * in un package main la sua func main. null = nessun contesto, si eseguono i test del package.
 */
export function contextRunTarget(relativePath: string, text: string, line: number): CodeStudioGoRunTarget | null {
  if (!relativePath.endsWith('.go')) return null
  const targets = findRunTargets(relativePath, text) as CodeStudioGoRunTarget[]
  const main = targets.find((target) => target.kind === 'main')
  if (main) return main
  const current = functionAtLine(text, line)
  return (current && !current.receiver && targets.find((target) => target.name === current.name)) || null
}

/** Traduce un target del gutter nel comando go strutturato da eseguire. */
export function runCommandFor(target: CodeStudioGoRunTarget): CodeStudioRunCommand {
  const exact = `^${target.name}$`
  switch (target.kind) {
    case 'main':
      return { kind: 'run', target: target.packagePath, programArguments: [], label: `go run ${target.packagePath}` }
    case 'benchmark':
      return { kind: 'test', target: target.packagePath, programArguments: ['-run', '^$', '-bench', exact, '-benchmem', '-v'], label: `Run ${target.name}` }
    case 'fuzz':
      return { kind: 'test', target: target.packagePath, programArguments: ['-run', exact, '-v', '-count=1'], label: `Run ${target.name} (seed corpus)` }
    default:
      return { kind: 'test', target: target.packagePath, programArguments: ['-run', exact, '-v', '-count=1'], label: `Run ${target.name}` }
  }
}

const PACKAGE_CLAUSE = /^package\s+\w+/
const GO_GENERATE = /^\/\/go:generate\s/m

export interface CodeStudioPackageLens {
  line: number
  title: string
  tooltip: string
  kind: GoIDEQuickRunKind
}

/** Pulsanti rapidi sulla riga package: build, test, vet e generate quando servono. */
export function packageLenses(relativePath: string, text: string): CodeStudioPackageLens[] {
  if (!relativePath.endsWith('.go')) return []
  const lines = text.split(/\r?\n/)
  const index = lines.findIndex((line) => PACKAGE_CLAUSE.test(line))
  if (index < 0) return []
  const line = index + 1
  const lenses: CodeStudioPackageLens[] = [
    { line, title: '⚒ Build', tooltip: 'go build on this package', kind: 'build' },
    { line, title: '▶ Test', tooltip: 'go test on this package', kind: 'test' },
    { line, title: 'Vet', tooltip: 'go vet on this package', kind: 'vet' },
  ]
  if (GO_GENERATE.test(text)) lenses.push({ line, title: 'Generate', tooltip: 'go generate on this package', kind: 'generate' })
  return lenses
}
