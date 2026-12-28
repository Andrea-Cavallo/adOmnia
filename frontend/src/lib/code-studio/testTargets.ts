interface UnitLike { language: string; kind?: string; root: string }
interface ProjectLike { rootPath: string; units?: ReadonlyArray<UnitLike> | null }

/** Una unità di build su cui "Run all tests" ha senso, con la richiesta da mandare al runner del suo linguaggio. */
export interface TestTarget {
  key: string
  label: string
  language: string
  workingDirectory: string
  packages: string[]
}

/** Toglie le barre finali dalla coda: la regex `\/+$` ha backtracking non lineare sui percorsi lunghi. */
const withoutTrailingSlashes = (value: string): string => {
  let end = value.length
  while (end > 0 && value[end - 1] === '/') end -= 1
  return value.slice(0, end)
}
const slash = (path: string) => withoutTrailingSlashes(path.replace(/\\/g, '/'))
const basename = (path: string) => slash(path).split('/').pop() || path

function relativeDirectory(project: ProjectLike, root: string): string {
  const base = slash(project.rootPath)
  const unit = slash(root)
  if (unit === base) return ''
  return unit.startsWith(`${base}/`) ? unit.slice(base.length + 1) : unit
}

// Ogni runner strutturato dichiarato dai linguaggi: Go (un modulo), JS/TS (un package.json), Java (pom.xml / build.gradle), Python (pytest) e Rust (cargo test): filtri nei LanguageOptions.
const RUNNERS: ReadonlyArray<{ language: string; kind: string; packages: string[]; name: string }> = [
  { language: 'go', kind: 'module', packages: ['./...'], name: 'Go' },
  { language: 'typescript', kind: 'node', packages: [], name: 'JavaScript / TypeScript' },
  { language: 'java', kind: 'maven', packages: [], name: 'Maven' },
  { language: 'java', kind: 'gradle', packages: [], name: 'Gradle' },
  { language: 'python', kind: 'python-project', packages: [], name: 'pytest' },
  { language: 'rust', kind: 'cargo-package', packages: [], name: 'cargo test' },
  { language: 'rust', kind: 'cargo-workspace', packages: [], name: 'cargo test' },
  // Declared languages (`internal/languages/declared`): units of kind `project`, the runner writes a JUnit or TRX report.
  { language: 'cpp', kind: 'project', packages: [], name: 'ctest' },
  { language: 'csharp', kind: 'project', packages: [], name: 'dotnet test' },
  { language: 'fsharp', kind: 'project', packages: [], name: 'dotnet test' },
  { language: 'php', kind: 'project', packages: [], name: 'PHPUnit' },
  { language: 'swift', kind: 'project', packages: [], name: 'swift test' },
  { language: 'blood', kind: 'project', packages: [], name: 'blood test' },
]

/** Unità del progetto che hanno un test runner strutturato, nell'ordine in cui il backend le ha rilevate. */
export function testTargets(project: ProjectLike): TestTarget[] {
  const units = project.units ?? []
  // `cargo test` alla radice di un workspace virtuale esegue già i test di tutti i membri: radice
  // + membri vorrebbe dire N+1 esecuzioni uguali. Restano i membri (toolchain per unità, RS-2.4).
  const rustPackages = units.filter((unit) => unit.language === 'rust' && unit.kind === 'cargo-package').map((unit) => slash(unit.root))
  const targets: TestTarget[] = []
  for (const unit of units) {
    const runner = RUNNERS.find((item) => item.language === unit.language && item.kind === unit.kind)
    if (!runner) continue
    // A solution or a parent project already runs the tests of the projects below it.
    if (unit.kind === 'project' && units.some((other) => other !== unit && other.language === unit.language && other.kind === 'project' && slash(unit.root).startsWith(`${slash(other.root)}/`))) continue
    if (unit.language === 'rust' && unit.kind === 'cargo-workspace') {
      const directory = slash(unit.root)
      if (rustPackages.some((root) => root.startsWith(`${directory}/`))) continue
    }
    const workingDirectory = relativeDirectory(project, unit.root)
    targets.push({
      key: `${unit.language}|${workingDirectory}`,
      label: `${workingDirectory ? basename(unit.root) : basename(project.rootPath)} · ${runner.name}`,
      language: unit.language,
      workingDirectory,
      packages: [...runner.packages],
    })
  }
  return targets
}

/** Nei progetti senza moduli Go ma con un'unità JS/TS testabile, "Test All" deve usare quella; altrimenti null. */
export function nonGoTestTarget(project: ProjectLike): TestTarget | null {
  const targets = testTargets(project)
  if (targets.some((target) => target.language === 'go')) return null
  return targets[0] ?? null
}
