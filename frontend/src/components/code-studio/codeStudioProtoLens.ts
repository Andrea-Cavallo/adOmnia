import { monaco, type Monaco } from '@/lib/monacoRef'
import { useCodeStudioStore } from '@/stores/codeStudio'
import { handoffToPanel } from '@/lib/entities/dispatch'
import { architectureFor, cachedArchitecture } from '@/lib/code-studio/architectureCache'
import { ancestorDirs, entityHandlerFor, findProtoType, goHandlerFor, importCandidates, protocArguments, protoDeclarations, protoImports, protoRpcs, type ProtoRpc } from '@/lib/code-studio/protoLinks'
import { detectGoIDEGoTool, installGoIDEGoModule, listGoIDEDirectory, runGoIDEGoTool } from '@/lib/code-studio-api'
import { confirm } from '@/lib/confirmDialog'
import { useCodeStudioLspStore } from '@/stores/codeStudioLsp'
import { readDevContextFile } from '@/lib/devcontext-api'
import { documentForModel, rememberLocations } from './codeStudioLanguageFeatures'
import { openArchSite } from './CodeStudioInterfaceExplorer'
import { useDevContextStore } from '@/stores/devcontext'

// .proto → Go: on every rpc, the Go method that serves it, Debug and a call in the gRPC client.
const LANGUAGE = 'proto'
// Code Studio shows action errors in its error toast.
const notify = (message: string) => useCodeStudioStore.setState({ error: message })
const HANDLER_COMMAND = 'codeStudio.protoHandler'
const CALL_COMMAND = 'codeStudio.protoCall'
const DEBUG_COMMAND = 'codeStudio.protoDebug'
const LINK_COMMAND = 'codeStudio.protoLink'
const GENERATE_COMMAND = 'codeStudio.protoGenerate'
const PLUGINS = {
  go: { binary: 'protoc-gen-go', module: 'google.golang.org/protobuf/cmd/protoc-gen-go@latest' },
  grpc: { binary: 'protoc-gen-go-grpc', module: 'google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest' },
}

let registered = false
// Created on first use: Monaco is not loaded when this module is.
let changedEmitter: Monaco.Emitter<Monaco.languages.CodeLensProvider> | undefined
const changed = () => (changedEmitter ??= new monaco.Emitter<Monaco.languages.CodeLensProvider>())

function lens(line: number, id: string, title: string, tooltip: string, args: unknown[]): Monaco.languages.CodeLens {
  return { range: { startLineNumber: line, startColumn: 1, endLineNumber: line, endColumn: 1 }, command: { id, title, tooltip, arguments: args } }
}

function lensesFor(sessionId: string, documentId: string, text: string): Monaco.languages.CodeLens[] {
  const syntaxLine = text.split('\n').findIndex((line) => /^\s*(syntax|edition)\s*=/.test(line)) + 1
  const generate = lens(syntaxLine || 1, GENERATE_COMMAND, 'Generate Go code', 'buf generate when the module has buf.gen.yaml, otherwise protoc with protoc-gen-go (and protoc-gen-go-grpc for services)', [documentId])
  const rpcs = protoRpcs(text)
  if (!rpcs.length) return [generate]
  const report = cachedArchitecture(sessionId)?.report
  // Detected entities (Rust tonic) need no analysis: they come with the Developer Context of the project.
  void useDevContextStore.getState().ensure(sessionId).catch(() => undefined)
  const entities = useDevContextStore.getState().snapshots[sessionId]?.entities ?? []
  const out: Monaco.languages.CodeLens[] = [generate]
  const fromEntities = rpcs.some((rpc) => entityHandlerFor(entities, rpc.service, rpc.method))
  if (!report && !fromEntities) out.push(lens(rpcs[0].line, LINK_COMMAND, 'Link rpcs to Go handlers', 'Analyze the project (nothing runs) to find the Go method serving each rpc', [sessionId]))
  for (const rpc of rpcs) {
    const goHandler = report ? goHandlerFor(report, rpc.service, rpc.method) : null
    const otherHandler = goHandler ? null : entityHandlerFor(entities, rpc.service, rpc.method)
    if (goHandler) {
      out.push(lens(rpc.line, HANDLER_COMMAND, `→ ${goHandler.name}`, `${goHandler.site.relativePath}:${goHandler.site.line}`, [sessionId, rpc.service, rpc.method]))
      out.push(lens(rpc.line, DEBUG_COMMAND, 'Debug', 'Breakpoint in the Go handler, run under Delve, then call the rpc from the gRPC client', [sessionId, documentId, rpc.service, rpc.method]))
    } else if (otherHandler) {
      out.push(lens(rpc.line, HANDLER_COMMAND, `→ ${otherHandler.name}`, `${otherHandler.language ? `${otherHandler.language} · ` : ''}${otherHandler.site.relativePath}:${otherHandler.site.line}`, [sessionId, rpc.service, rpc.method]))
    } else if (report) {
      out.push(lens(rpc.line, HANDLER_COMMAND, 'No handler', 'No Go RegisterXServer type or Rust tonic impl serves this rpc in this project', [sessionId, rpc.service, rpc.method]))
    }
    out.push(lens(rpc.line, CALL_COMMAND, 'Call in gRPC client', 'Load this .proto in the gRPC client with the rpc selected', [documentId, rpc.service, rpc.method]))
  }
  return out
}

function handlerOf(sessionId: string, service: string, method: string) {
  const report = cachedArchitecture(sessionId)?.report
  const goHandler = report ? goHandlerFor(report, service, method) : null
  return goHandler ?? entityHandlerFor(useDevContextStore.getState().snapshots[sessionId]?.entities ?? [], service, method)
}

/** The fully qualified service name the gRPC client calls: the .proto package plus the service. */
function qualifiedService(text: string, service: string): string {
  const pkg = /^\s*package\s+([\w.]+)\s*;/m.exec(text)?.[1]
  return pkg && !service.includes('.') ? `${pkg}.${service}` : service
}

function callInClient(documentId: string, rpc: Pick<ProtoRpc, 'service' | 'method'>, address?: string): void {
  const document = useCodeStudioStore.getState().documents.find((item) => item.document.id === documentId)
  if (!document) return
  const name = document.document.relativePath.split('/').pop() ?? 'contract.proto'
  handoffToPanel('grpc', { kind: 'contract', id: `proto:${document.document.relativePath}`, label: name, attrs: { type: 'proto', path: document.document.relativePath } }, 'open',
    { text: document.buffer, name, path: document.document.path, service: qualifiedService(document.buffer, rpc.service), method: rpc.method, ...(address ? { address } : {}) })
}

/** The port the debugged service listens on, once the live session has detected it (up to 10 s). */
async function livePort(liveId: string): Promise<number | undefined> {
  const { useDevSessionStore } = await import('@/stores/devSession')
  for (let i = 0; i < 40; i++) {
    const port = useDevSessionStore.getState().sessions[liveId]?.port
    if (port) return port
    // oxlint-disable-next-line eslint/no-await-in-loop -- polling delay between attempts
    await new Promise((resolve) => setTimeout(resolve, 250))
  }
  return undefined
}

const symbolKind = () => ({ message: monaco.languages.SymbolKind.Struct, enum: monaco.languages.SymbolKind.Enum, service: monaco.languages.SymbolKind.Interface, rpc: monaco.languages.SymbolKind.Method })

/** Outline: message, enum, service and rpc, nested under their parent. */
function protoSymbols(model: Monaco.editor.ITextModel): Monaco.languages.DocumentSymbol[] {
  const byName = new Map<string, Monaco.languages.DocumentSymbol>()
  const roots: Monaco.languages.DocumentSymbol[] = []
  for (const item of protoDeclarations(model.getValue())) {
    const range = { startLineNumber: item.line, startColumn: item.column, endLineNumber: item.line, endColumn: item.column + item.name.length }
    const symbol: Monaco.languages.DocumentSymbol = { name: item.name, detail: item.kind, kind: symbolKind()[item.kind], tags: [], range, selectionRange: range, children: [] }
    const parent = item.parent ? byName.get(item.parent) : undefined
    if (parent) parent.children = [...(parent.children ?? []), symbol]
    else roots.push(symbol)
    if (item.kind !== 'rpc') byName.set(item.name, symbol)
  }
  return roots
}

/** Go to definition of a message/enum/service: this file first, then the files it imports. */
async function protoDefinition(model: Monaco.editor.ITextModel, position: Monaco.Position): Promise<Monaco.languages.Location[]> {
  const word = model.getWordAtPosition(position)
  if (!word) return []
  // Qualified names (google.protobuf.Empty, shop.v1.Order): resolve the whole dotted token by its last part.
  const lineText = model.getLineContent(position.lineNumber)
  const dotted = /[\w.]+/g
  let token = word.word
  for (const match of lineText.matchAll(dotted)) {
    const start = (match.index ?? 0) + 1
    if (position.column >= start && position.column <= start + match[0].length) token = match[0]
  }
  const local = findProtoType(protoDeclarations(model.getValue()), token)
  if (local) return [{ uri: model.uri, range: { startLineNumber: local.line, startColumn: local.column, endLineNumber: local.line, endColumn: local.column + local.name.length } }]
  const document = documentForModel(model)
  const session = document && useCodeStudioStore.getState().sessions.find((item) => item.id === document.document.sessionId)
  if (!document || !session) return []
  for (const imported of protoImports(model.getValue())) {
    for (const candidate of importCandidates(document.document.relativePath, imported)) {
      // oxlint-disable-next-line eslint/no-await-in-loop -- candidates are tried in order and the first hit wins
      const text = await readDevContextFile(session.id, candidate).catch(() => null)
      if (text === null) continue
      const found = findProtoType(protoDeclarations(text), token)
      if (!found) break
      const path = `${session.project.rootPath.replace(/(?<![\\/])[\\/]+$/, '')}/${candidate}`
      const range = { startLine: found.line, startColumn: found.column, endLine: found.line, endColumn: found.column + found.name.length }
      return rememberLocations([{ uri: monaco.Uri.file(path).toString(), path, relativePath: candidate, external: false, range }])
    }
  }
  return []
}

async function hasFile(sessionId: string, dir: string, name: string): Promise<boolean> {
  const entries = await listGoIDEDirectory(sessionId, dir, true).catch(() => [])
  return entries.some((entry) => !entry.directory && entry.name === name)
}

function showRun(sessionId: string, executionId: string): void {
  useCodeStudioStore.setState((state) => ({ activeRunBySession: { ...state.activeRunBySession, [sessionId]: executionId } }))
  useCodeStudioLspStore.getState().showToolWindow('run')
}

/** Generate Go code for a .proto: buf generate if configured, else protoc in the nearest Go module. */
async function generateGo(documentId: string): Promise<void> {
  const document = useCodeStudioStore.getState().documents.find((item) => item.document.id === documentId)
  if (!document) return
  const { sessionId, relativePath } = document.document
  const dirs = ancestorDirs(relativePath)
  try {
    for (const dir of dirs) {
      // oxlint-disable-next-line eslint/no-await-in-loop -- nearest ancestor directory wins, so lookups stop at the first match
      if (!(await hasFile(sessionId, dir, 'buf.gen.yaml'))) continue
      // oxlint-disable-next-line eslint/no-await-in-loop -- runs at most once: the loop returns or breaks right after
      const buf = await detectGoIDEGoTool(sessionId, 'buf')
      if (!buf.available) break // fall back to protoc
      // oxlint-disable-next-line eslint/no-await-in-loop -- runs at most once: the loop returns right after
      return showRun(sessionId, (await runGoIDEGoTool(sessionId, 'buf', ['generate'], dir)).id)
    }
    let moduleDir: string | null = null
    // oxlint-disable-next-line eslint/no-await-in-loop -- nearest go.mod wins, lookups stop at the first match
    for (const dir of dirs) if (moduleDir === null && await hasFile(sessionId, dir, 'go.mod')) moduleDir = dir
    if (moduleDir === null) return notify('No go.mod above this .proto: open the Go module that owns it.')
    const protoc = await detectGoIDEGoTool(sessionId, 'protoc')
    if (!protoc.available) return notify('protoc is not installed: get it from https://protobuf.dev/installation/ (or add buf.gen.yaml and install buf).')
    const needed = protoRpcs(document.buffer).length > 0 ? [PLUGINS.go, PLUGINS.grpc] : [PLUGINS.go]
    const found = await Promise.all(needed.map((plugin) => detectGoIDEGoTool(sessionId, plugin.binary)))
    const missing = needed.filter((_, index) => !found[index].available)
    if (missing.length) {
      const approved = await confirm({ title: `Install ${missing.map((plugin) => plugin.binary).join(' and ')}?`, message: `${missing.map((plugin) => `go install ${plugin.module}`).join('\n')}\n\nThey go into adOmnia's tools folder, built with the project's Go SDK. Run Generate Go code again when the install finishes.`, confirmLabel: 'Install' })
      if (!approved) return
      // oxlint-disable-next-line eslint/no-await-in-loop -- installs run one at a time so each shows in the Run console in order
      for (const plugin of missing) showRun(sessionId, (await installGoIDEGoModule(sessionId, plugin.module)).id)
      return
    }
    const protoPath = moduleDir ? relativePath.slice(moduleDir.length + 1) : relativePath
    const args = protocArguments(protoPath, { go: found[0].path ?? PLUGINS.go.binary, grpc: found[1]?.path })
    showRun(sessionId, (await runGoIDEGoTool(sessionId, 'protoc', args, moduleDir)).id)
  } catch (error) {
    notify(`Generate Go code failed: ${error instanceof Error ? error.message : String(error)}`)
  }
}

/** Registra i CodeLens dei file .proto, una sola volta per processo. */
export function registerCodeStudioProtoLens(): void {
  if (registered) return
  registered = true
  monaco.editor.registerCommand(GENERATE_COMMAND, (_accessor, documentId: string) => { void generateGo(documentId) })
  monaco.editor.registerCommand(LINK_COMMAND, (_accessor, sessionId: string) => {
    void architectureFor(sessionId).then(() => changed().fire(provider), () => undefined)
  })
  monaco.editor.registerCommand(HANDLER_COMMAND, (_accessor, sessionId: string, service: string, method: string) => {
    const handler = handlerOf(sessionId, service, method)
    if (handler) openArchSite(handler.site)
  })
  monaco.editor.registerCommand(CALL_COMMAND, (_accessor, documentId: string, service: string, method: string) => callInClient(documentId, { service, method }))
  monaco.editor.registerCommand(DEBUG_COMMAND, (_accessor, sessionId: string, documentId: string, service: string, method: string) => {
    const handler = handlerOf(sessionId, service, method)
    if (!handler) return
    void (async () => {
      const { debugGoAt } = await import('@/lib/devsession/debugMessage')
      const live = await debugGoAt({ goSessionId: sessionId, relativePath: handler.site.relativePath, line: handler.site.line })
      const port = await livePort(live.id)
      callInClient(documentId, { service, method }, port ? `127.0.0.1:${port}` : undefined)
    })()
  })
  const provider: Monaco.languages.CodeLensProvider = {
    onDidChange: changed().event,
    provideCodeLenses: (model) => {
      const document = documentForModel(model)
      if (!document || document.document.external) return { lenses: [], dispose: () => undefined }
      return { lenses: lensesFor(document.document.sessionId, document.document.id, model.getValue()), dispose: () => undefined }
    },
  }
  // The entities arrive after the first lens pass (and change on save): redraw the lenses then.
  useDevContextStore.subscribe((state, previous) => { if (state.snapshots !== previous.snapshots) changed().fire(provider) })

  monaco.languages.registerCodeLensProvider(LANGUAGE, provider)
  monaco.languages.registerDocumentSymbolProvider(LANGUAGE, { provideDocumentSymbols: (model) => protoSymbols(model) })
  monaco.languages.registerDefinitionProvider(LANGUAGE, { provideDefinition: (model, position) => protoDefinition(model, position) })
}
