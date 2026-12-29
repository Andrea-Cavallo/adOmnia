import { accentTokens } from './accentPalette'
import { ANTHRACITE_EDITOR_COLORS, ANTHRACITE_SYNTAX_RULES, anthraciteActive } from './anthracitePalette'
import { codeStudioSyntaxRules, codeStudioGutterColors } from './codeStudioEditorAppearance'
import { cssColorToken } from './cssColorToken'
import { useSettingsStore } from '@/stores/settings'
import { loader } from '@monaco-editor/react'
import * as monaco from 'monaco-editor'
import { setLoadedMonaco } from './monacoRef'
/* oxlint-disable import/default -- Vite `?worker` modules default-export the worker constructor */
import editorWorker from 'monaco-editor/editor/editor.worker?worker'
import cssWorker from 'monaco-editor/language/css/css.worker?worker'
import htmlWorker from 'monaco-editor/language/html/html.worker?worker'
import jsonWorker from 'monaco-editor/language/json/json.worker?worker'
import tsWorker from 'monaco-editor/language/typescript/ts.worker?worker'
import yamlWorker from 'monaco-yaml/yaml.worker?worker'
/* oxlint-enable import/default */

let loaderConfigured = false

export function configureMonacoLoader(): void {
  if (loaderConfigured) return
  loaderConfigured = true

  // adOmnia is local-first: all Monaco workers come from the local bundle.
  ;(self as unknown as { MonacoEnvironment: unknown }).MonacoEnvironment = {
    getWorker(_workerId: string, label: string) {
      if (label === 'json') return new jsonWorker()
      if (label === 'css' || label === 'scss' || label === 'less') return new cssWorker()
      if (label === 'html' || label === 'handlebars' || label === 'razor') return new htmlWorker()
      if (label === 'yaml') return new yamlWorker()
      if (label === 'javascript' || label === 'typescript') return new tsWorker()
      return new editorWorker()
    },
  }
  // Fixed context menus mount in a shadow root beside .monaco-editor.
  // Expose Monaco's theme variables on their common parent, including diff editors.
  monaco.editor.onDidCreateEditor(editor => {
    editor.getContainerDomNode().classList.add('monaco-component')
  })
  loader.config({ monaco })

  // CSS chunks can arrive before their local font files. Monaco caches glyph
  // widths, so discard fallback-font measurements once the real fonts load.
  // Keep this in the lazy Monaco module, not the application's startup path.
  if (document.fonts) {
    const remeasure = () => monaco.editor.remeasureFonts()
    document.fonts.addEventListener('loadingdone', remeasure)
    void document.fonts.ready.then(remeasure)
  }
}

const DARK_COLORS: monaco.editor.IColors = {
  'editor.background': '#0B0F13',
  'editor.foreground': '#F8FAFC',
  'editorLineNumber.foreground': '#4B5563',
  'editorLineNumber.activeForeground': '#94A3B8',
  'editor.selectionBackground': '#7DD3FC33',
  'editor.lineHighlightBackground': '#18212B',
  'editorIndentGuide.background1': '#28313C',
  'editorGutter.background': '#0B0F13',
  'editorWidget.background': '#11171D',
  'editorWidget.border': '#28313C',
  'input.background': '#18212B',
  'dropdown.background': '#18212B',
}

const LIGHT_COLORS: monaco.editor.IColors = {
  'editor.background': '#FAFBFC',
  'editor.foreground': '#172331',
  'editorLineNumber.foreground': '#9AA1AF',
  'editorLineNumber.activeForeground': '#4B5563',
  'editor.selectionBackground': '#087D9B22',
  'editor.lineHighlightBackground': '#F1F5F8',
  'editorIndentGuide.background1': '#DBE1E8',
  'editorGutter.background': '#FAFBFC',
  'editorWidget.background': '#FFFFFF',
  'editorWidget.border': '#DBE1E8',
  'input.background': '#FFFFFF',
  'dropdown.background': '#FFFFFF',
}

/**
 * Editor surfaces follow the live theme tokens (theme + personal base color),
 * so Monaco never stays white/black while the chrome around it is tinted.
 * Only the active mode is sampled; the other mode keeps its static palette.
 */
function liveSurface(mode: 'dark' | 'light', island: boolean): monaco.editor.IColors {
  const active = document.documentElement.classList.contains('light') ? 'light' : 'dark'
  if (mode !== active) return {}
  // In scuro l'isola usa il nero scelto nell'hub (surface-0), come il chrome di Code Studio.
  const bg = cssColorToken(island && mode === 'light' ? '--color-surface-1' : '--color-surface-0')
  const raised = cssColorToken('--color-surface-2')
  const colors: monaco.editor.IColors = {}
  const set = (key: string, value: string | undefined) => { if (value) colors[key] = value }
  set('editor.background', bg)
  set('editorGutter.background', bg)
  set('minimap.background', bg)
  set('editor.lineHighlightBackground', raised)
  set('editorWidget.background', raised)
  set('editorHoverWidget.background', raised)
  set('editorSuggestWidget.background', raised)
  set('input.background', raised)
  set('dropdown.background', raised)
  set('editor.foreground', cssColorToken('--color-text-1'))
  set('editorLineNumber.foreground', cssColorToken('--color-text-3'))
  set('editorLineNumber.activeForeground', cssColorToken('--color-text-2'))
  set('editorWidget.border', cssColorToken('--color-border-1'))
  set('editorIndentGuide.background1', cssColorToken('--color-border-1'))
  return colors
}

function editorAccent(mode: 'dark' | 'light'): monaco.editor.IColors {
  const tokens = accentTokens(useSettingsStore.getState().settings.appearance.accentColor ?? '', mode)
  return tokens.accent ? { 'editor.selectionBackground': tokens.accent + '33', 'editorCursor.foreground': tokens.accent, 'focusBorder': tokens.accent } : {}
}

export function applyAdomniaMonacoTheme(m: typeof monaco): void {
  // Monaco ha un solo tema per pagina: se un editor dell'API Studio lo imposta mentre Code Studio è aperto,
  // i semantic tokens di gopls devono restare colorati. Gli altri linguaggi non hanno semantic tokens.
  m.editor.defineTheme('adomnia-dark', {
    base: 'vs-dark',
    inherit: true,
    rules: withoutSyntaxTokens(GO_SEMANTIC_RULES_DARK).concat(anthraciteActive() ? ANTHRACITE_SYNTAX_RULES : []),
    colors: { ...DARK_COLORS, ...liveSurface('dark', false), ...editorAccent('dark'), ...(anthraciteActive() ? ANTHRACITE_EDITOR_COLORS : {}) },
  })
  m.editor.defineTheme('adomnia-light', {
    base: 'vs',
    inherit: true,
    rules: withoutSyntaxTokens(GO_SEMANTIC_RULES_LIGHT),
    colors: { ...LIGHT_COLORS, ...liveSurface('light', false), ...editorAccent('light') },
  })
}

/**
 * Monaco has one theme for the whole page: every editor must follow the app
 * mode, or a single hardcoded dark editor turns Code Studio dark in White.
 */
export function useAdomniaEditorTheme(): 'adomnia-light' | 'adomnia-dark' {
  return useSettingsStore((state) => state.settings.appearance.theme === 'light' ? 'adomnia-light' : 'adomnia-dark')
}

/** Semantic tokens dei language server (gopls): nomi che nessun tokenizer sintattico usa, quindi gli altri editor restano invariati. */
const GO_SEMANTIC_RULES_DARK: monaco.editor.ITokenThemeRule[] = [
  { token: 'parameter', foreground: 'E6B673' },
  { token: 'variable.readonly', foreground: 'C4A7FF' },
  { token: 'function', foreground: '7DD3FC' },
  { token: 'method', foreground: '7DD3FC' },
  { token: 'type', foreground: '5EEAD4' },
  { token: 'typeParameter', foreground: '5EEAD4', fontStyle: 'italic' },
  { token: 'namespace', foreground: 'A5B4FC' },
  { token: 'property', foreground: 'D8B4FE' },
  { token: 'annotation', foreground: 'FCD34D' },
  // Java: JDT LS usa class/interface/enum/record al posto di type; le variabili sono viola.
  { token: 'class', foreground: '5EEAD4' },
  { token: 'interface', foreground: '5EEAD4' },
  { token: 'enum', foreground: '5EEAD4' },
  { token: 'javaVariable', foreground: 'B794F4' },
  { token: 'javaVariable.readonly', foreground: 'C4A7FF' },
  // static final (Java): `readonly` da solo sono i campi final d'istanza, che restano del colore delle proprietà.
  { token: 'property.readonly.static', foreground: 'F9A8D4' },
  { token: 'enumMember', foreground: 'F9A8D4' },
]

const GO_SEMANTIC_RULES_LIGHT: monaco.editor.ITokenThemeRule[] = [
  { token: 'parameter', foreground: '9A5B00' },
  { token: 'variable.readonly', foreground: '6D28D9' },
  { token: 'function', foreground: '0369A1' },
  { token: 'method', foreground: '0369A1' },
  { token: 'type', foreground: '0F766E' },
  { token: 'typeParameter', foreground: '0F766E', fontStyle: 'italic' },
  { token: 'namespace', foreground: '4338CA' },
  { token: 'property', foreground: '7E22CE' },
  { token: 'annotation', foreground: 'A16207' },
  { token: 'class', foreground: '0F766E' },
  { token: 'interface', foreground: '0F766E' },
  { token: 'enum', foreground: '0F766E' },
  { token: 'javaVariable', foreground: '7C3AED' },
  { token: 'javaVariable.readonly', foreground: '6D28D9' },
  { token: 'property.readonly.static', foreground: 'BE185D' },
  { token: 'enumMember', foreground: 'BE185D' },
]

/** `type` è anche un token sintattico (chiavi YAML, tipi JS) già colorato dal tema base: fuori da Code Studio resta quello. */
function withoutSyntaxTokens(rules: monaco.editor.ITokenThemeRule[]): monaco.editor.ITokenThemeRule[] {
  return rules.filter((rule) => rule.token !== 'type')
}

export const CODE_STUDIO_THEMES = { dark: 'adomnia-go-dark', light: 'adomnia-go-light' } as const

/** Sfondo dell'editor uguale alle isole di Code Studio (--gs-island in codeStudioChrome.css). */
const CODE_STUDIO_DARK_COLORS: monaco.editor.IColors = {
  ...DARK_COLORS,
  'editor.background': '#11171D',
  'editorGutter.background': '#11171D',
  'editor.lineHighlightBackground': '#222D39',
  'editor.lineHighlightBorder': '#00000000',
  'editorWidget.background': '#222D39',
}

const CODE_STUDIO_LIGHT_COLORS: monaco.editor.IColors = {
  ...LIGHT_COLORS,
  'editor.background': '#FFFFFF',
  'editorGutter.background': '#FFFFFF',
  'editor.lineHighlightBackground': '#F1F5F9',
  'editor.lineHighlightBorder': '#00000000',
}

function rainbowBracketColors(light: boolean): monaco.editor.IColors {
  const palette = light
    ? ['#795e00', '#9b268f', '#006ab1', '#39752a', '#a34800', '#007b75']
    : ['#ffd700', '#da70d6', '#4fc1ff', '#8ed16a', '#ff9d63', '#79ddd5']
  return Object.fromEntries(palette.flatMap((color, index) => [
    [`editorBracketHighlight.foreground${index + 1}`, color],
    [`editorBracketPairGuide.background${index + 1}`, `${color}40`],
    [`editorBracketPairGuide.activeBackground${index + 1}`, color],
  ]))
}

/** Temi di Code Studio: colori di adOmnia sullo sfondo delle isole, più le regole per i semantic tokens. */
export function applyCodeStudioMonacoThemes(m: typeof monaco): void {
  applyAdomniaMonacoTheme(m)
  const theme = typeof document === 'undefined' ? undefined : document.documentElement.dataset.theme
  const glass = typeof document !== 'undefined' && document.documentElement.dataset.skin === 'glass'
  const glassColors: Record<string, string> = glass ? {
    'editor.background': '#171B3B', 'editor.foreground': '#EFF4FF',
    'editorLineNumber.foreground': '#ACBBDF', 'editorLineNumber.activeForeground': '#FFFFFF',
    'editor.lineHighlightBackground': '#C3DFFF18', 'editor.selectionBackground': '#729FFF66',
    'editorIndentGuide.background1': '#C1D8FF23', 'scrollbarSlider.background': '#CFDEFF59',
  } : {}
  const matte: Record<string, string> = !theme || theme === 'builtin-dark' ? {
    'editor.background': '#18181B', 'editor.foreground': '#D4D4D2', 'editor.lineHighlightBackground': '#1E1E21',
    'editorGutter.background': '#18181B', 'editorIndentGuide.background1': '#28282D'
  } : {}
  const anthracite = anthraciteActive()
  m.editor.defineTheme(CODE_STUDIO_THEMES.dark, { base: 'vs-dark', inherit: true, rules: [...GO_SEMANTIC_RULES_DARK, ...codeStudioSyntaxRules(false), ...(glass ? [
    { token: 'keyword', foreground: 'CFC3FF' }, { token: 'string', foreground: 'FFD0AF' },
    { token: 'number', foreground: '9FF5DA' }, { token: 'comment', foreground: 'AFBFDC' },
    { token: 'attribute.name', foreground: '8FE7FF' },
  ] : []), ...(anthracite ? ANTHRACITE_SYNTAX_RULES : [])], colors: { ...CODE_STUDIO_DARK_COLORS, ...liveSurface('dark', true), ...editorAccent('dark'), ...codeStudioGutterColors(false), ...rainbowBracketColors(false),
    ...matte, ...glassColors, ...(anthracite ? ANTHRACITE_EDITOR_COLORS : {}) } })
  m.editor.defineTheme(CODE_STUDIO_THEMES.light, { base: 'vs', inherit: true, rules: [...GO_SEMANTIC_RULES_LIGHT, ...codeStudioSyntaxRules(true)], colors: { ...CODE_STUDIO_LIGHT_COLORS, ...liveSurface('light', true), ...editorAccent('light'), ...codeStudioGutterColors(true), ...rainbowBracketColors(true) } })
}

useSettingsStore.subscribe((state, previous) => {
  if (state.settings.appearance.accentColor !== previous.settings.appearance.accentColor) applyCodeStudioMonacoThemes(monaco)
})
// Redefining an active theme repaints every open editor immediately.
window.addEventListener('adomnia:theme-tokens', () => applyCodeStudioMonacoThemes(monaco))

setLoadedMonaco(monaco)
export { monaco }
