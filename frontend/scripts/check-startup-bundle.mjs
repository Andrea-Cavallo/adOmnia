import { build } from 'vite'

// Inspect the real production graph without overwriting frontend/dist.
// Dynamic imports are deliberately excluded from the boot-time budget.
const result = await build({ logLevel: 'silent', build: { write: false } })
const outputs = (Array.isArray(result) ? result : [result]).flatMap((item) => item.output)
const chunks = new Map(outputs.filter((item) => item.type === 'chunk').map((item) => [item.fileName, item]))
const initial = new Set()
function visit(name) {
  if (initial.has(name)) return
  const chunk = chunks.get(name)
  if (!chunk) return
  initial.add(name)
  chunk.imports.forEach(visit)
}
for (const chunk of chunks.values()) if (chunk.isEntry) visit(chunk.fileName)
const initialChunks = [...initial].map((name) => chunks.get(name))
const initialModules = initialChunks.flatMap((chunk) => Object.entries(chunk.modules).map(([id, value]) => ({
  id: id.replaceAll('\\', '/'),
  bytes: value.renderedLength,
})))
const deferredAppModule = /\/(?:components\/(?:goide\/[^/]+|ide\/[\w/]+|collections\/CollectionTree|layout\/(?:Sidebar|CommandPalette)|assistant\/AICompanion|environment\/EnvModal|hosts\/HostModal)|stores\/goide\w*|lib\/(?:goide-[\w-]+|goide\/\w+|aiEngine|collectionTransfer|interopHub|openapiImport))\.[jt]sx?$/
const deferredVendor = /\/node_modules\/(?:yaml|monaco-editor|monaco-yaml|mermaid|pdf-lib|pdfjs-dist|yjs|y-monaco|d3-force|@xterm\/[\w-]+)\//
const initialCssFiles = new Set(initialChunks.flatMap(chunk => [...(chunk.viteMetadata?.importedCss ?? [])]))
const initialCssAssets = outputs.filter(item => item.type === 'asset' && initialCssFiles.has(item.fileName))
const eagerOptionalStyles = initialCssAssets.filter(item => {
  const css = typeof item.source === 'string' ? item.source : new TextDecoder().decode(item.source)
  return /data-skin[=\s]*["']?(?:sketch|terminal-green|static-citrine)/.test(css) || /font-family:\s*["']?(?:Architects Daughter|Monaspace Radon)/.test(css)
}).map(item => item.fileName)
const report = {
  initialCssBytes: initialCssAssets.reduce((sum, item) => sum + Buffer.byteLength(item.source), 0),
  eagerOptionalStyles,
  initialJavaScriptBytes: initialChunks.reduce((sum, chunk) => sum + Buffer.byteLength(chunk.code), 0),
  initialChunks: initialChunks.map((chunk) => ({ file: chunk.fileName, bytes: Buffer.byteLength(chunk.code) })).sort((a, b) => b.bytes - a.bytes),
  largestAppModules: initialModules.filter((item) => item.id.includes('/src/')).sort((a, b) => b.bytes - a.bytes).slice(0, 25),
  deferredModulesStillOnStartup: initialModules.filter((item) => deferredAppModule.test(item.id) || deferredVendor.test(item.id)).map((item) => item.id),
}
console.log(JSON.stringify(report, null, 2))
if (!process.argv.includes('--report-only')) {
  // 665 kB (was 660): the plugin host (2027-01-01) keeps its bindings, status items and skins lazy, but the
  // shared themes-api chunk it splits off and the ThemeProvider skin hook still cost ~1 kB at boot.
  // 660 kB (was 655): the environment matrix entry points (2026-12-17) add eager UI strings and the
  // standard-stage seed (~1 kB). Before that, 655 kB (was 650) for the lazy Code Studio tool windows' preload map.
  if (report.initialJavaScriptBytes > 665_000 || report.deferredModulesStillOnStartup.length || report.eagerOptionalStyles.length) {
    console.error('Startup budget failed: keep initial JavaScript below 665 kB and optional tools/skin styles outside the static entry graph.')
    process.exitCode = 1
  }
}
