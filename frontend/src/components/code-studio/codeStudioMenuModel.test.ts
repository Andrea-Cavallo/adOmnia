import { describe, expect, it } from 'vitest'
import { IDE_LANGUAGES } from '@/components/ide/languages'
import { CODE_STUDIO_COMMANDS } from './codeStudioCommands'
import {
  CORE_CATEGORIES, categorySections, detectedLanguages, highlightRanges, knownCommands, languageCategory, menuCategories,
  registeredLanguages, searchCommands, searchLanguages, splitColumns, type MenuCategory, type MenuLanguageContext, type MenuSection,
} from './codeStudioMenuModel'

const everything: MenuLanguageContext = { units: [] }
const ids = (sections: MenuSection[]) => sections.flatMap((section) => section.entries.flatMap((entry) => entry.kind === 'command' ? [entry.command.id] : entry.commands.map((command) => command.id)))
const pageOf = (languageId: string, context: MenuLanguageContext = everything) => {
  const language = IDE_LANGUAGES.find((item) => item.id === languageId)
  if (!language) throw new Error(`no language ${languageId}`)
  return categorySections(languageCategory(language), context)
}
const coreCategory = (id: string): MenuCategory => CORE_CATEGORIES.find((category) => category.id === id)!

describe('main menu grouping', () => {
  it('reaches every registered command from a category or a language page', () => {
    const reachable = new Set([
      ...CORE_CATEGORIES.flatMap((category) => ids(categorySections(category, everything))),
      ...IDE_LANGUAGES.flatMap((language) => [...ids(pageOf(language.id)), ...(language.menuHeaderCommand ? [language.menuHeaderCommand] : [])]),
    ])
    expect(CODE_STUDIO_COMMANDS.filter((command) => !reachable.has(command.id)).map((command) => command.id)).toEqual([])
  })

  it('gives every command a section and never renders an empty one', () => {
    expect(CODE_STUDIO_COMMANDS.filter((command) => !command.group).map((command) => command.id)).toEqual([])
    const pages = [...CORE_CATEGORIES.map((category) => categorySections(category, everything)), ...IDE_LANGUAGES.map((language) => pageOf(language.id))]
    for (const sections of pages) for (const section of sections) expect(section.entries.length).toBeGreaterThan(0)
  })

  it('makes every registered language discoverable with a non-empty page', () => {
    expect(registeredLanguages(undefined)).toHaveLength(IDE_LANGUAGES.length)
    for (const language of IDE_LANGUAGES) expect(pageOf(language.id).length, language.id).toBeGreaterThan(0)
  })

  it('lists the Go toolchain commands of Run, View and Code on the Go page as well', () => {
    const go = ids(pageOf('go'))
    expect(go).toEqual(expect.arrayContaining(['run.buildAll', 'run.testPackage', 'view.goroutines', 'code.gofumpt', 'go.tidy']))
    expect(ids(categorySections(coreCategory('run'), everything))).toContain('run.buildAll')
    expect(pageOf('go')[0].title).toBe('Run & Debug')
  })

  it('splits Debug out of Run and collects the settings toggles in Settings', () => {
    const run = ids(categorySections(coreCategory('run'), everything))
    const debug = ids(categorySections(coreCategory('debug'), everything))
    expect(run.some((id) => id.startsWith('debug.'))).toBe(false)
    expect(debug).toEqual(expect.arrayContaining(['debug.debug', 'debug.stepOver', 'debug.toggleBreakpoint']))
    expect(ids(categorySections(coreCategory('settings'), everything))).toEqual(expect.arrayContaining(['file.settings', 'code.formatOnSave', 'tools.aiPolicyOff']))
    expect(ids(categorySections(coreCategory('file'), everything))).not.toContain('file.settings')
  })

  it('collapses subgroups into one row and long sections into a More row', () => {
    const osgi = pageOf('java').flatMap((section) => section.entries).find((entry) => entry.kind === 'subgroup' && entry.label === 'OSGi Bundles')
    expect(osgi?.kind === 'subgroup' && osgi.commands.map((command) => command.id)).toContain('java.osgiExport')
    for (const section of [...CORE_CATEGORIES.map((category) => categorySections(category, everything)).flat()]) expect(section.entries.length).toBeLessThanOrEqual(6)
  })

  it('shows the language page header command once, not also in a section', () => {
    expect(ids(pageOf('java'))).not.toContain('java.selectJdk')
  })

  it('exposes only editor and language server capabilities for an editor-only language', () => {
    const json = pageOf('json')
    expect(json.map((section) => section.title)).toEqual(['Editor', 'Language Server'])
    expect(ids(json)).not.toContain('run.run')
  })

  it('hides the commands of a language the backend does not register', () => {
    const goOnly: MenuLanguageContext = { units: [], registered: [{ id: 'go', name: 'Go' }] }
    const reachable = CORE_CATEGORIES.flatMap((category) => ids(categorySections(category, goOnly)))
    expect(reachable.some((id) => id.startsWith('java.') || id.startsWith('preview.') || id === 'php.installDebugger')).toBe(false)
    expect(searchCommands('osgi export', goOnly).some((result) => result.command.id.startsWith('java.'))).toBe(false)
    expect(registeredLanguages(goOnly.registered).map((language) => language.id)).toEqual(['go'])
  })
})

describe('language detection', () => {
  const units = [
    { language: 'typescript', manifest: '/ws/web/package.json' },
    { language: 'java', manifest: '/ws/api/pom.xml' },
    { language: 'java', manifest: '/ws/batch/pom.xml' },
    { language: 'go', manifest: '/ws/cli/go.mod' },
  ]

  it('puts the active editor language first, then the workspace languages by number of units', () => {
    expect(detectedLanguages({ units, activeLanguageId: 'blood' }).map((language) => language.id)).toEqual(['blood', 'java', 'typescript', 'go'])
  })

  it('merges the units of several open projects and keeps the sidebar short', () => {
    const monorepo = [...units, { language: 'rust' }, { language: 'python' }, { language: 'cpp' }]
    const sidebar = menuCategories({ units: monorepo }).filter((category) => category.zone === 'languages')
    expect(sidebar.map((category) => category.id)).toEqual(['lang:java', 'lang:typescript', 'lang:go', 'lang:rust', 'languages'])
  })

  it('shows only All Languages without a project', () => {
    expect(menuCategories({ units: [] }).filter((category) => category.zone === 'languages').map((category) => category.label)).toEqual(['All Languages'])
  })

  it('skips languages the backend does not register', () => {
    expect(detectedLanguages({ units, registered: [{ id: 'go', name: 'Go' }] }).map((language) => language.id)).toEqual(['go'])
  })
})

describe('project-aware Java page', () => {
  const build = (manifest: string) => pageOf('java', { units: [{ language: 'java', manifest }] })

  it('names and expands Maven actions in a Maven project', () => {
    const sections = build('C:\\ws\\api\\pom.xml')
    expect(sections[0].title).toBe('Maven')
    expect(sections[0].entries.filter((entry) => entry.kind === 'command').map((entry) => entry.kind === 'command' && entry.command.id)).toEqual(expect.arrayContaining(['java.mvnTest', 'java.mvnPackage']))
  })

  it('says Gradle in a Gradle project', () => {
    const sections = build('/ws/app/build.gradle.kts')
    expect(sections[0].title).toBe('Gradle')
    expect(sections.some((section) => section.entries.some((entry) => entry.kind === 'subgroup' && entry.label === 'Maven'))).toBe(false)
  })

  it('keeps the build tools one click away without a build file', () => {
    const entry = pageOf('java').flatMap((section) => section.entries).find((item) => item.kind === 'subgroup' && item.label === 'Maven / Gradle')
    expect(entry).toBeDefined()
    expect(pageOf('java')[0].title).toBe('Run & Debug')
  })
})

describe('main menu search', () => {
  const top = (query: string, context: MenuLanguageContext = everything) => searchCommands(query, context)[0]?.command.id

  it.each([
    ['java build', 'java.mvnCompile'],
    ['osgi export', 'java.osgiExport'],
    ['spring endpoints', 'java.springEndpoints'],
    ['python interpreter', 'python.selectInterpreter'],
    ['rust cargo', 'rust.dependencyTree'],
    ['rust add dependency', 'rust.addDependency'],
    ['rust build documentation', 'rust.doc'],
    ['blood version', 'blood.selectToolchain'],
    ['ctrl shift f', 'nav.findInFiles'],
  ])('finds %s', (query, expected) => {
    expect(top(query)).toBe(expected)
  })

  it('drops fuzzy-only noise far below the best match', () => {
    const results = searchCommands('rust cargo', everything).map((result) => result.command.id)
    expect(results).toContain('rust.dependencyTree')
    expect(results).not.toContain('go.trust')
    expect(searchCommands('zzgraph', everything)).toEqual([])
    expect(searchCommands('rl', everything).length).toBeGreaterThan(0)
  })

  it('finds Go module commands for "go mod"', () => {
    expect(top('go mod')).toMatch(/^go\./)
  })

  it('ranks the commands of the active language first', () => {
    expect(top('attach', { units: [], activeLanguageId: 'rust' })).toBe('rust.attach')
    expect(top('attach', { units: [], activeLanguageId: 'python' })).toBe('python.attach')
  })

  it('labels a language command with its language', () => {
    expect(searchCommands('osgi export', everything)[0]).toMatchObject({ where: 'Java' })
  })

  it('matches languages by name', () => {
    expect(searchLanguages('kotl', everything).map((language) => language.id)).toEqual(['kotlin'])
  })

  it('highlights every query word in the label', () => {
    expect(highlightRanges('osgi exp', 'Export OSGi Bundles…')).toEqual([[0, 3], [7, 11]])
  })
})

describe('layout and recent commands', () => {
  it('uses one column for a small category and two for a large one', () => {
    expect(splitColumns(categorySections(coreCategory('help'), everything))).toHaveLength(1)
    expect(splitColumns(categorySections(coreCategory('view'), everything))).toHaveLength(2)
  })

  it('drops unknown and duplicate recent commands', () => {
    expect(knownCommands(['file.save', 'gone.command', 'file.save', 'edit.find'], undefined, 5).map((command) => command.id)).toEqual(['file.save', 'edit.find'])
  })
})
