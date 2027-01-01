import { IDE_LANGUAGES, languageRequirement, type IdeLanguageContribution, type IdeMenuUnit, type IdeRegisteredLanguage } from '@/components/ide/languages'
import { CODE_STUDIO_COMMANDS, commandShortcut, type CodeStudioCommand, type CodeStudioCommandId, type CodeStudioMenuId } from './codeStudioCommands'
import { matchScore, recencyBoost } from './codeStudioSearchRanking'
import { bindingSearchText } from './codeStudioSearchExtras'

/**
 * Data model of the Code Studio main menu: categories, language pages, sections and search. Pure:
 * the registry in codeStudioCommands.ts stays the single source of truth, a language contributes
 * its commands through `requires`/its menu and its page adapts through `IdeLanguageContribution`.
 */

export type MenuZone = 'general' | 'languages' | 'development' | 'system'

export interface MenuCategory {
  id: string
  label: string
  zone: MenuZone
  /** Set on a language page. */
  language?: IdeLanguageContribution
}

export type MenuEntry =
  | { kind: 'command'; command: CodeStudioCommand }
  | { kind: 'subgroup'; id: string; label: string; commands: CodeStudioCommand[] }

export interface MenuSection {
  id: string
  title: string
  entries: MenuEntry[]
}

export interface MenuLanguageContext {
  /** Backend language id of the file in the active editor. */
  activeLanguageId?: string
  /** Units of every open project (local or Remote SSH), from the metadata already loaded. */
  units: readonly IdeMenuUnit[]
  /** `GetCapabilities().languages`; undefined while loading = every contribution. */
  registered?: readonly IdeRegisteredLanguage[]
}

export const ALL_LANGUAGES_ID = 'languages'
export const LANGUAGE_PREFIX = 'lang:'
/** Sidebar languages besides "All Languages": the rest stays one search away. */
const MAX_SIDEBAR_LANGUAGES = 4
/** A section longer than this shows its first rows and a "More" row that opens the rest in place. */
const MAX_SECTION_ROWS = 6
const SINGLE_COLUMN_ROWS = 9
/** Search results scoring under this share of the best one are dropped. */
const RELEVANCE_FLOOR = 0.45
/** matchScore gives 30+ to a substring and at most 25 to a scattered subsequence. */
const SUBSTRING_SCORE = 30
const MIN_WORD_FOR_SUBSTRING = 4

/** Groups that live in System → Settings instead of their menu of origin. */
const SETTINGS_GROUPS = new Set(['Settings', 'Save Options', 'AI Policy', 'Editor Mode'])
const inMenu = (menu: CodeStudioMenuId) => (command: CodeStudioCommand) => command.menu === menu && !SETTINGS_GROUPS.has(command.group ?? '')
const isDebug = (command: CodeStudioCommand) => command.menu === 'run' && command.id.startsWith('debug.')

interface CoreCategory extends MenuCategory {
  match: (command: CodeStudioCommand) => boolean
}

export const CORE_CATEGORIES: readonly CoreCategory[] = [
  { id: 'file', label: 'File', zone: 'general', match: inMenu('file') },
  { id: 'edit', label: 'Edit', zone: 'general', match: inMenu('edit') },
  { id: 'view', label: 'View', zone: 'general', match: inMenu('view') },
  { id: 'navigate', label: 'Navigate', zone: 'general', match: inMenu('navigate') },
  { id: 'code', label: 'Code', zone: 'general', match: inMenu('code') },
  { id: 'run', label: 'Run', zone: 'development', match: (command) => inMenu('run')(command) && !isDebug(command) },
  { id: 'debug', label: 'Debug', zone: 'development', match: isDebug },
  { id: 'tools', label: 'Tools', zone: 'development', match: inMenu('tools') },
  { id: 'git', label: 'Git', zone: 'development', match: inMenu('git') },
  { id: 'help', label: 'Help', zone: 'system', match: inMenu('help') },
  { id: 'settings', label: 'Settings', zone: 'system', match: (command) => SETTINGS_GROUPS.has(command.group ?? '') },
]

/** A command whose language is not registered by the backend is not offered at all. */
export function isCommandSupported(command: CodeStudioCommand, registered: readonly IdeRegisteredLanguage[] | undefined): boolean {
  return !command.requires || languageRequirement(command.requires.language, registered) === true
}

export function registeredLanguages(registered: readonly IdeRegisteredLanguage[] | undefined): IdeLanguageContribution[] {
  return IDE_LANGUAGES.filter((language) => !registered || registered.some((item) => item.id === language.id))
}

/** Active editor language first, then the languages of the open projects by number of units. */
export function detectedLanguages(context: MenuLanguageContext, limit = MAX_SIDEBAR_LANGUAGES): IdeLanguageContribution[] {
  const available = registeredLanguages(context.registered)
  const counts = new Map<string, number>()
  for (const unit of context.units) counts.set(unit.language, (counts.get(unit.language) ?? 0) + 1)
  // Equal counts keep the order the projects reported their units in.
  const order = [...counts.keys()]
  const ranked = available
    .filter((language) => counts.has(language.id) && language.id !== context.activeLanguageId)
    .sort((left, right) => (counts.get(right.id) ?? 0) - (counts.get(left.id) ?? 0) || order.indexOf(left.id) - order.indexOf(right.id))
  const active = available.find((language) => language.id === context.activeLanguageId)
  return [...(active ? [active] : []), ...ranked].slice(0, limit)
}

export function menuCategories(context: MenuLanguageContext): MenuCategory[] {
  const core = (zone: MenuZone) => CORE_CATEGORIES.filter((category) => category.zone === zone).map(({ id, label }) => ({ id, label, zone }))
  return [
    ...core('general'),
    ...detectedLanguages(context).map((language) => languageCategory(language)),
    { id: ALL_LANGUAGES_ID, label: 'All Languages', zone: 'languages' },
    ...core('development'),
    ...core('system'),
  ]
}

export function languageCategory(language: IdeLanguageContribution): MenuCategory {
  return { id: `${LANGUAGE_PREFIX}${language.id}`, label: language.name, zone: 'languages', language }
}

const commandById = new Map(CODE_STUDIO_COMMANDS.map((command) => [command.id as string, command]))

/** Commands of a language page: its menu, its `requires`, the shared commands it lists, then generic capabilities. */
function languageCommands(language: IdeLanguageContribution): CodeStudioCommand[] {
  const own = CODE_STUDIO_COMMANDS.filter((command) => (language.menu && command.menu === language.menu.id) || command.requires?.language === language.id)
  const listed = Object.entries(language.menuCommands ?? {}).flatMap(([id, group]) => {
    const command = commandById.get(id)
    return command ? [{ ...command, group, subgroup: undefined }] : []
  })
  const groups = new Set([...own, ...listed].map((command) => command.group))
  const shared = (group: string, ids: readonly string[]) => groups.has(group) ? [] : ids.flatMap((id) => {
    const command = commandById.get(id)
    return command ? [{ ...command, group, subgroup: undefined }] : []
  })
  return [
    ...own,
    ...listed,
    ...(language.runTemplates?.length ? shared('Run & Debug', ['run.run', 'run.context', ...(language.canDebugRun ? ['debug.debug'] : []), 'run.configure']) : []),
    // Editor-only languages: the generic language server features are what they support.
    ...(language.languageServer && !language.menu ? shared('Editor', ['code.completion', 'code.quickDocumentation', 'nav.declaration', 'nav.usages', 'code.rename', 'code.reformat', 'code.quickFix']) : []),
    ...(language.providedServer ? shared('Language Server', ['tools.installLanguageServers', 'tools.installer']) : []),
  ]
}

const sectionWeight = (title: string) => /^(run|build)/i.test(title) ? 0 : /test/i.test(title) ? 1 : /language server|^install/i.test(title) ? 3 : 2

/** Groups commands into sections in registry order; subgroups become one row unless promoted. */
export function buildSections(commands: readonly CodeStudioCommand[], options: { labels?: Readonly<Record<string, string>>; promote?: readonly string[]; sortByPurpose?: boolean } = {}): MenuSection[] {
  const label = (name: string) => options.labels?.[name] ?? name
  const promoted = new Set(options.promote ?? [])
  const byGroup = new Map<string, CodeStudioCommand[]>()
  for (const command of commands) {
    const group = command.group ?? 'More'
    byGroup.set(group, [...(byGroup.get(group) ?? []), command])
  }
  const sections = [...byGroup.entries()].map(([group, members]) => ({ id: group, title: label(group), entries: collapse(group, members, promoted, label) }))
  const rank = (section: MenuSection) => (promoted.has(section.id) || section.entries.some((entry) => entry.kind === 'command' && promoted.has(entry.command.subgroup ?? '')) ? -1 : 0)
    + (options.sortByPurpose ? sectionWeight(section.id) : 0)
  return sections.map((section, index) => ({ section, index })).sort((left, right) => rank(left.section) - rank(right.section) || left.index - right.index).map(({ section }) => section)
}

function collapse(group: string, members: readonly CodeStudioCommand[], promoted: ReadonlySet<string>, label: (name: string) => string): MenuEntry[] {
  const entries: MenuEntry[] = []
  for (const command of members) {
    const subgroup = command.subgroup
    if (!subgroup || promoted.has(subgroup)) { entries.push({ kind: 'command', command }); continue }
    const id = `${group}/${subgroup}`
    const existing = entries.find((entry) => entry.kind === 'subgroup' && entry.id === id)
    if (existing?.kind === 'subgroup') existing.commands.push(command)
    else entries.push({ kind: 'subgroup', id, label: label(subgroup), commands: [command] })
  }
  // Direct commands first, then the rows that open a second level.
  const ordered = [...entries.filter((entry) => entry.kind === 'command'), ...entries.filter((entry) => entry.kind === 'subgroup')]
  if (ordered.length <= MAX_SECTION_ROWS) return ordered
  const kept = ordered.slice(0, MAX_SECTION_ROWS - 1)
  const rest = ordered.slice(MAX_SECTION_ROWS - 1).flatMap((entry) => entry.kind === 'command' ? [entry.command] : entry.commands)
  return [...kept, { kind: 'subgroup', id: `${group}/more`, label: `More ${label(group)}`, commands: rest }]
}

/** Sections of a category, with only the commands this build supports. */
export function categorySections(category: MenuCategory, context: MenuLanguageContext): MenuSection[] {
  const supported = (command: CodeStudioCommand) => isCommandSupported(command, context.registered)
  if (category.language) {
    const language = category.language
    const header = language.menuHeaderCommand
    const commands = languageCommands(language).filter((command) => supported(command) && command.id !== header)
    const adapted = language.menuContext?.(context.units) ?? {}
    return buildSections(commands, { ...adapted, sortByPurpose: true })
  }
  const core = CORE_CATEGORIES.find((item) => item.id === category.id)
  return core ? buildSections(CODE_STUDIO_COMMANDS.filter((command) => core.match(command) && supported(command))) : []
}

const rowCount = (section: MenuSection) => section.entries.length + 1.6

/** Two balanced columns for a large category, one column for a small one. */
export function splitColumns(sections: readonly MenuSection[]): MenuSection[][] {
  const total = sections.reduce((sum, section) => sum + rowCount(section), 0)
  if (sections.length < 2 || total <= SINGLE_COLUMN_ROWS) return [sections.slice()]
  const left: MenuSection[] = []
  let used = 0
  for (const section of sections) {
    if (left.length > 0 && used + rowCount(section) / 2 > total / 2) break
    left.push(section)
    used += rowCount(section)
  }
  return [left, sections.slice(left.length)]
}

/** The rows of a page in keyboard order (left column, then right). */
export function flattenEntries(columns: readonly MenuSection[][]): MenuEntry[] {
  return columns.flatMap((column) => column.flatMap((section) => section.entries))
}

export function entryKey(entry: MenuEntry): string {
  return entry.kind === 'command' ? entry.command.id : `sub:${entry.id}`
}

/** Language that owns a command (its menu, `requires` or page listing), for search labels and ranking. */
export function commandLanguages(command: CodeStudioCommand): IdeLanguageContribution[] {
  return IDE_LANGUAGES.filter((language) => (language.menu && command.menu === language.menu.id) || command.requires?.language === language.id || (language.menuCommands && command.id in language.menuCommands))
}

export function commandCategoryLabel(command: CodeStudioCommand): string {
  return CORE_CATEGORIES.find((category) => category.match(command))?.label ?? commandLanguages(command)[0]?.name ?? command.menu
}

export interface MenuSearchResult {
  command: CodeStudioCommand
  /** Where the command lives: its language or its category. */
  where: string
  language?: IdeLanguageContribution
}

export interface MenuSearchOptions {
  recent?: readonly string[]
  pinned?: readonly string[]
  limit?: number
}

/** Every query word must match: "java build", "build java" and "osgi export" all work. */
export function wordsScore(query: string, text: string): number | null {
  const words = query.trim().split(/\s+/).filter(Boolean)
  let total = 0
  for (const word of words) {
    const score = matchScore(word, text)
    // Scattered letters are fine for short abbreviations ("rl"), not for a whole word ("blood").
    if (score === null || (word.length >= MIN_WORD_FOR_SUBSTRING && score < SUBSTRING_SCORE)) return null
    total += score
  }
  return total
}

export function searchCommands(query: string, context: MenuLanguageContext, options: MenuSearchOptions = {}): MenuSearchResult[] {
  if (!query.trim()) return []
  const detected = new Set(detectedLanguages(context, Number.POSITIVE_INFINITY).map((language) => language.id))
  const scored = CODE_STUDIO_COMMANDS.filter((command) => isCommandSupported(command, context.registered)).flatMap((command, index) => {
    const languages = commandLanguages(command)
    const text = [...languages.map((language) => language.name), command.group, command.subgroup, command.label, commandCategoryLabel(command), bindingSearchText(commandShortcut(command)), command.id].filter(Boolean).join(' ')
    const matched = wordsScore(query, text)
    if (matched === null) return []
    // Words found in the label itself outrank words found only in the language or section name.
    const score = matched + query.trim().split(/\s+/).reduce((sum, word) => sum + Math.max(0, matchScore(word, command.label) ?? 0) / 2, 0)
    const boost = (languages.some((language) => language.id === context.activeLanguageId) ? 25 : 0)
      + (languages.some((language) => detected.has(language.id)) ? 12 : 0)
      + recencyBoost(options.recent ?? [], command.id)
      + ((options.pinned ?? []).includes(command.id) ? 15 : 0)
      // A language command of a language absent from the workspace sinks below the rest.
      - (languages.length > 0 && !languages.some((language) => detected.has(language.id)) ? 8 : 0)
    const language = languages.find((item) => item.id === context.activeLanguageId) ?? languages.find((item) => detected.has(item.id)) ?? languages[0]
    return [{ result: { command, where: language?.name ?? commandCategoryLabel(command), language }, score: score + boost, index }]
  })
  const best = Math.max(0, ...scored.map((item) => item.score))
  // Fuzzy-only hits far below the best match are noise ("rust cargo" → "Trust Project Tools").
  return scored
    .filter((item) => item.score >= best * RELEVANCE_FLOOR)
    .sort((left, right) => right.score - left.score || left.index - right.index)
    .slice(0, options.limit ?? 40)
    .map((item) => item.result)
}

/** Registered languages matching the query by name or id, for the "Languages" search results. */
export function searchLanguages(query: string, context: MenuLanguageContext, limit = 4): IdeLanguageContribution[] {
  const needle = query.trim()
  if (!needle) return []
  return registeredLanguages(context.registered)
    .map((language, index) => ({ language, index, score: Math.max(matchScore(needle, language.name) ?? -1, matchScore(needle, language.id) ?? -1) }))
    .filter((item) => item.score >= 50)
    .sort((left, right) => right.score - left.score || left.index - right.index)
    .slice(0, limit)
    .map((item) => item.language)
}

/** Label ranges matching the query words, merged, for highlighting. */
export function highlightRanges(query: string, label: string): Array<[number, number]> {
  const lower = label.toLowerCase()
  const ranges: Array<[number, number]> = []
  for (const word of query.toLowerCase().split(/\s+/).filter(Boolean)) {
    const at = lower.indexOf(word)
    if (at >= 0) ranges.push([at, at + word.length])
  }
  ranges.sort((left, right) => left[0] - right[0])
  return ranges.reduce<Array<[number, number]>>((merged, range) => {
    const last = merged[merged.length - 1]
    if (last && range[0] <= last[1]) last[1] = Math.max(last[1], range[1])
    else merged.push([range[0], range[1]])
    return merged
  }, [])
}

/** Recent and pinned ids that still exist and are supported, without duplicates. */
export function knownCommands(ids: readonly string[], registered: readonly IdeRegisteredLanguage[] | undefined, limit: number): CodeStudioCommand[] {
  const seen = new Set<string>()
  return ids.flatMap((id) => {
    const command = commandById.get(id)
    if (!command || seen.has(id) || !isCommandSupported(command, registered)) return []
    seen.add(id)
    return [command]
  }).slice(0, limit)
}

export type { CodeStudioCommandId }
