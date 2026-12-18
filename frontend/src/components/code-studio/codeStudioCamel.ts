import { monaco, type Monaco } from '@/lib/monacoRef'
import { getCamelComponent, getCamelIndex } from '@/lib/code-studio-api'
import { useCodeStudioStore, type GoIDEEditorDocument } from '@/stores/codeStudio'
import { springStateOf, useSpringStore } from '@/stores/codeStudioSpring'
import { locationOfBean } from '@/lib/code-studio/springInsights'
import { camelConsumerOf, camelRoutesOfFile, camelUriAt } from '@/lib/code-studio/camelRoutes'
import type { CamelComponent, CamelIndex } from '../../../bindings/github.com/Andrea-Cavallo/adOmnia/internal/languages/java/models'
import { documentForModel } from './codeStudioLanguageFeatures'
import { toMonacoLocation } from './codeStudioSpring'
import { editorModelUri } from './codeStudioModelUri'
import { openCamelRoutes } from './CodeStudioCamelRoutes'

/** L'indice cambia solo quando cambiano i sorgenti: lo si rilegge al massimo ogni 30 secondi. */
const INDEX_TTL_MILLIS = 30_000
const MARKER_OWNER = 'adomnia-camel'
const OPEN_ROUTE_COMMAND = 'codeStudio.camelOpenRoute'
const LANGUAGES = ['java', 'yaml', 'xml']

let registered = false
const cache = new Map<string, { index: CamelIndex; at: number }>()
const pending = new Map<string, Promise<CamelIndex | null>>()
const components = new Map<string, Promise<CamelComponent | null>>()
const glyphsByModel = new WeakMap<Monaco.editor.ITextModel, { sessionId: string; ids: string[]; keys: string[] }>()
let lensEmitter: Monaco.Emitter<Monaco.languages.CodeLensProvider> | undefined
const lensChanged = () => (lensEmitter ??= new monaco.Emitter<Monaco.languages.CodeLensProvider>())

const CAMEL_HINT = /org\.apache\.camel|camel\.apache\.org|^\s*-\s*(?:route|from|rest):/m

/** Solo i file che parlano di Camel chiedono l'indice: un progetto senza Camel non paga nulla. */
function mentionsCamel(model: Monaco.editor.ITextModel): boolean {
  const text = model.getValue()
  // A content hint (Java package, XML namespace, YAML DSL keys), not a URL check.
  return CAMEL_HINT.test(text)
}

async function indexFor(sessionId: string): Promise<CamelIndex | null> {
  const cached = cache.get(sessionId)
  if (cached && Date.now() - cached.at < INDEX_TTL_MILLIS) return cached.index
  let request = pending.get(sessionId)
  if (!request) {
    request = getCamelIndex(sessionId)
      .then((index) => {
        cache.set(sessionId, { index, at: Date.now() })
        refreshMarkers(sessionId, index)
        lensChanged().fire(lensProvider)
        return index
      })
      .catch(() => null)
      .finally(() => pending.delete(sessionId))
    pending.set(sessionId, request)
  }
  return request
}

/** Il documento Camel del modello e l'indice della sua sessione, o null se il file non c'entra con Camel. */
async function camelContext(model: Monaco.editor.ITextModel): Promise<{ document: GoIDEEditorDocument; index: CamelIndex } | null> {
  const document = documentForModel(model)
  if (!document || !mentionsCamel(model)) return null
  const index = await indexFor(document.document.sessionId)
  return index?.detected ? { document, index } : null
}

function componentFor(sessionId: string, index: CamelIndex, scheme: string): Promise<CamelComponent | null> {
  const version = index.catalog?.installed ? index.catalog.version : ''
  if (!version) return Promise.resolve(null)
  const key = `${sessionId}\u0000${version}\u0000${scheme}`
  let request = components.get(key)
  if (!request) {
    request = getCamelComponent(sessionId, version, scheme).catch(() => null)
    components.set(key, request)
  }
  return request
}

function componentMarkdown(component: CamelComponent, uri: string, version: string): string {
  const written = new Set((uri.split('?')[1] ?? '').split('&').map((pair) => pair.split('=')[0]).filter(Boolean))
  const lines = [`**${component.title}**${component.deprecated ? ' _(deprecated)_' : ''} · Camel ${version}`, '', component.description, '', `\`${component.syntax}\``]
  const relevant = component.options.filter((option) => option.kind === 'path' || written.has(option.name))
  if (relevant.length) {
    lines.push('')
    for (const option of relevant) {
      const facts = [option.type, option.required ? 'required' : '', option.default ? `default \`${option.default}\`` : ''].filter(Boolean).join(', ')
      lines.push(`- \`${option.name}\` (${facts}): ${option.description ?? ''}`)
    }
  }
  return lines.join('\n')
}

function refreshMarkers(sessionId: string, index: CamelIndex): void {
  for (const document of useCodeStudioStore.getState().documents) {
    if (document.document.sessionId !== sessionId) continue
    const model = monaco.editor.getModel(monaco.Uri.parse(editorModelUri(document.document)))
    if (!model) continue
    const markers = (index.diagnostics ?? [])
      .filter((diagnostic) => diagnostic.file === document.document.relativePath && diagnostic.line)
      .map((diagnostic) => {
        const line = Math.min(diagnostic.line ?? 1, model.getLineCount())
        return {
          startLineNumber: line, startColumn: diagnostic.column || 1, endLineNumber: line, endColumn: model.getLineMaxColumn(line),
          severity: diagnostic.severity === 'error' ? monaco.MarkerSeverity.Error : monaco.MarkerSeverity.Warning,
          source: 'Camel', message: diagnostic.message,
        }
      })
    monaco.editor.setModelMarkers(model, MARKER_OWNER, markers)
  }
}

const lensProvider: Monaco.languages.CodeLensProvider = {
  get onDidChange() { return lensChanged().event },
  async provideCodeLenses(model) {
    const context = await camelContext(model)
    if (!context) return { lenses: [], dispose: () => undefined }
    const sessionId = context.document.document.sessionId
    const routes = camelRoutesOfFile(context.index, context.document.document.relativePath)
    const lenses = routes.map(({ route, callers }) => ({
      range: { startLineNumber: route.line, startColumn: 1, endLineNumber: route.line, endColumn: 1 },
      command: {
        id: OPEN_ROUTE_COMMAND,
        title: `Camel route ${route.id}${route.generatedId ? ' (generated id)' : ''} · ${callers === 0 ? 'no callers' : `${callers} caller${callers === 1 ? '' : 's'}`}`,
        tooltip: 'Open the route flow, its callers and callees',
        arguments: [sessionId, route.key],
      },
    }))
    // Il logo Camel nella gutter accanto a ogni route: decorazione del modello, la vedono tutti gli editor del file.
    const ids = model.deltaDecorations(glyphsByModel.get(model)?.ids ?? [], routes.map(({ route }) => ({
      range: { startLineNumber: route.line, startColumn: 1, endLineNumber: route.line, endColumn: 1 },
      options: { glyphMarginClassName: 'code-studio-camel-glyph', glyphMarginHoverMessage: { value: `Camel route **${route.id}** · click to open the route flow` } },
    })))
    glyphsByModel.set(model, { sessionId, ids, keys: routes.map(({ route }) => route.key) })
    return { lenses, dispose: () => undefined }
  },
}

/** Clic sul logo Camel nella gutter: apre la route come il code lens. Restituisce true se la riga ha una route. */
export function openCamelGlyph(model: Monaco.editor.ITextModel, line: number): boolean {
  const glyphs = glyphsByModel.get(model)
  // Le decorazioni seguono il testo: la riga attuale è quella della decorazione, non quella dell'indice.
  const index = glyphs?.ids.findIndex((id) => model.getDecorationRange(id)?.startLineNumber === line) ?? -1
  if (!glyphs || index < 0) return false
  openCamelRoutes(glyphs.sessionId, glyphs.keys[index])
  return true
}

/** Ctrl+clic su `direct:x` porta alla route che lo consuma; su `bean("x")` al bean Spring con quel nome. */
const definitionProvider: Monaco.languages.DefinitionProvider = {
  async provideDefinition(model, position) {
    const line = model.getLineContent(position.lineNumber)
    const bean = /\bbean\(\s*"([\w$.-]+)"/.exec(line)
    const uri = camelUriAt(line, position.column)
    if (!uri && !bean) return null
    const context = await camelContext(model)
    if (!context) return null
    const { document, index } = context
    if (uri) {
      const consumer = camelConsumerOf(index, document.document.relativePath, position.lineNumber, uri.uri)
      if (!consumer) return null
      const location = await toMonacoLocation({ file: consumer.file, line: consumer.line, startColumn: consumer.column, endColumn: consumer.column }, document)
      return location ? [location] : null
    }
    const sessionId = document.document.sessionId
    if (!springStateOf(sessionId).index) await useSpringStore.getState().refresh(sessionId)
    const target = springStateOf(sessionId).index?.beans?.find((candidate) => candidate.name === bean?.[1]) ?? null
    const location = await toMonacoLocation(locationOfBean(target), document)
    return location ? [location] : null
  },
}

const hoverProvider: Monaco.languages.HoverProvider = {
  async provideHover(model, position) {
    const uri = camelUriAt(model.getLineContent(position.lineNumber), position.column)
    if (!uri) return null
    const context = await camelContext(model)
    if (!context) return null
    const { document, index } = context
    const range = new monaco.Range(position.lineNumber, uri.startColumn, position.lineNumber, uri.endColumn)
    const contents: Monaco.IMarkdownString[] = []
    const consumer = camelConsumerOf(index, document.document.relativePath, position.lineNumber, uri.uri)
    if (consumer) contents.push({ value: `Consumed by route **${consumer.id}** · ${consumer.file}:${consumer.line} (Ctrl+click to open)` })
    const component = await componentFor(document.document.sessionId, index, uri.uri.slice(0, uri.uri.indexOf(':')))
    if (component) contents.push({ value: componentMarkdown(component, uri.uri, index.catalog?.version ?? '') })
    else if (index.catalog && !index.catalog.installed) contents.push({ value: `_Download the Camel ${index.catalog.version} catalog (Java → Camel Routes…) for component documentation and URI validation._` })
    return contents.length ? { contents, range } : null
  },
}

/** Dopo `?` o `&` dentro un URI: le opzioni del componente nel catalogo della versione del progetto. */
const completionProvider: Monaco.languages.CompletionItemProvider = {
  triggerCharacters: ['?', '&'],
  async provideCompletionItems(model, position) {
    const uri = camelUriAt(model.getLineContent(position.lineNumber), position.column)
    if (!uri) return { suggestions: [] }
    const typed = uri.uri.slice(0, position.column - uri.startColumn)
    const query = typed.indexOf('?')
    if (query < 0) return { suggestions: [] }
    const prefix = typed.slice(Math.max(typed.lastIndexOf('&'), query) + 1)
    if (prefix.includes('=')) return { suggestions: [] }
    const context = await camelContext(model)
    const component = context ? await componentFor(context.document.document.sessionId, context.index, uri.uri.slice(0, uri.uri.indexOf(':'))) : null
    if (!component) return { suggestions: [] }
    const range = new monaco.Range(position.lineNumber, position.column - prefix.length, position.lineNumber, position.column)
    return {
      suggestions: component.options
        .filter((option) => option.kind === 'parameter')
        .map((option) => ({
          label: option.name,
          kind: monaco.languages.CompletionItemKind.Property,
          detail: [option.type, option.default ? `= ${option.default}` : ''].filter(Boolean).join(' '),
          documentation: option.description,
          insertText: `${option.name}=`,
          range,
          sortText: `${option.group === 'common' ? '0' : '1'}${option.name}`,
          tags: option.deprecated ? [monaco.languages.CompletionItemTag.Deprecated] : undefined,
        })),
    }
  },
}

/**
 * Camel nell'editor (Java, YAML e XML DSL): Go to Definition da un endpoint interno alla route che lo consuma e da
 * `bean("x")` al bean, hover con la route consumer e la scheda del componente, completamento delle opzioni URI e
 * diagnostiche dal Camel Catalog, code lens sopra ogni route. Tutto dall'indice statico: nessun processo.
 */
export function registerCodeStudioCamel(): void {
  if (registered) return
  registered = true
  monaco.editor.registerCommand(OPEN_ROUTE_COMMAND, (_accessor, sessionId: string, routeKey: string) => openCamelRoutes(sessionId, routeKey))
  for (const language of LANGUAGES) {
    monaco.languages.registerDefinitionProvider(language, definitionProvider)
    monaco.languages.registerHoverProvider(language, hoverProvider)
    monaco.languages.registerCompletionItemProvider(language, completionProvider)
    monaco.languages.registerCodeLensProvider(language, lensProvider)
  }
}

/** Dimentica l'indice di una sessione (dopo il download del catalogo): la prossima richiesta lo ricostruisce. */
export function invalidateCamelIndex(sessionId: string): void {
  cache.delete(sessionId)
  lensChanged().fire(lensProvider)
}
