import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import type { Plugin } from 'vite'
import path from 'path'
import { execSync } from 'child_process'
import { readFileSync } from 'fs'
import { parse as parseYaml } from 'yaml'
import { visualEditorAliases } from './src/features/visual-editor/aliases.ts'

function getCommitHash(): string {
  try {
    return execSync('git rev-parse --short HEAD', { encoding: 'utf8' }).trim() // NOSONAR -- build script runs git by name through PATH
  } catch {
    return 'unknown'
  }
}

function getAppVersion(): string {
  // Wails 3 replaced wails.json with build/config.yml. Failing loudly here
  // matters: a silent fallback would ship a build labelled with the wrong
  // version, which looks fine until a user reports the wrong number.
  const configPath = path.resolve(import.meta.dirname, '../build/config.yml')
  const config = parseYaml(readFileSync(configPath, 'utf8')) as
    | { info?: { version?: string | number } }
    | undefined
  const version = config?.info?.version

  if (version === undefined || version === null || String(version).trim() === '') {
    throw new Error(`Missing info.version in ${configPath}`)
  }

  return String(version).trim()
}

function manualChunks(id: string): string | undefined {
  if (!id.includes('node_modules')) return undefined
  // The generated Wails bindings import Call/CancellablePromise from this
  // package. Keeping all of its modules together prevents Rolldown from
  // producing a circular runtime chunk where Call is read before it exists.
  if (/[\\/]node_modules[\\/]@wailsio[\\/]runtime[\\/]/.test(id)) return 'wails-runtime'
  if (/[\\/]node_modules[\\/](react|react-dom)[\\/]/.test(id)) return 'vendor-react'
  // lucide-react stays out of manualChunks: each icon module lands with the code that uses it,
  // so icons of lazy panels no longer weigh on startup (a shared vendor-icons chunk was ~99 kB).
  if (/[\\/]node_modules[\\/](ajv|ajv-formats)[\\/]/.test(id)) return 'vendor-schema'
  // YAML is only needed for user-initiated imports/editors. Grouping it with
  // Zustand used to pull the complete parser onto every startup path.
  if (/[\\/]node_modules[\\/]yaml[\\/]/.test(id)) return 'vendor-yaml'
  if (/[\\/]node_modules[\\/](zustand|clsx|tailwind-merge|class-variance-authority)[\\/]/.test(id)) return 'vendor-misc'
  return undefined
}

// Run `VITE_ANALYZE=1 npm run build` to generate a bundle size report.
// Requires: npm install --save-dev rollup-plugin-visualizer
export default defineConfig(async () => {
  const plugins = [react()]

  // Remote SSH (mds/REMOTE-SSH.md P1.7): every import of the generated GoIDE and GitSync bindings resolves to
  // the generated proxy, which sends ssh~ sessions to RemoteSSH.Invoke. Only the proxy itself sees
  // the real module. Off under Vitest so existing vi.mock() of the bindings keep their meaning.
  if (!process.env.VITEST) {
    const proxies = new Map(['goide', 'gitsync'].map((name) => [
      path.resolve(import.meta.dirname, `bindings/github.com/Andrea-Cavallo/adOmnia/${name}.ts`),
      path.resolve(import.meta.dirname, `src/lib/code-studio/${name}RemoteProxy.generated.ts`),
    ]))
    const goideRemoteProxy: Plugin = {
      name: 'goide-remote-proxy',
      enforce: 'pre',
      async resolveId(source, importer, options) {
        if (!importer || !/goide|gitsync/.test(source)) return null
        const resolved = await this.resolve(source, importer, { ...options, skipSelf: true })
        const proxy = resolved && proxies.get(path.resolve(resolved.id.split('?')[0]))
        return proxy && path.resolve(importer.split('?')[0]) !== proxy ? proxy : null
      },
    }
    plugins.push(goideRemoteProxy as unknown as (typeof plugins)[number])
  }

  // The transplanted parser tests of the Visual Editor read their fixtures through a
  // runner-specific import.meta field and file API; map both to Node instead of editing them.
  if (process.env.VITEST) {
    plugins.push({
      name: 'visual-editor-vendored-tests',
      transform(code: string, id: string) {
        if (!id.includes('/visual-editor/vendor/') || !id.endsWith('.test.ts')) return null
        const shim = "import { readFileSync as __veRead } from 'fs'; const __veFile = (file) => ({ text: async () => __veRead(file, 'utf8') });\n"
        return shim + code.replace(/import\.meta\.dir\b/g, 'import.meta.dirname').replace(/\bBun\.file\(/g, '__veFile(')
      },
    })
  }

  if (process.env.VITE_ANALYZE === '1') {
    const { visualizer } = await import('rollup-plugin-visualizer')
    plugins.push(visualizer({ open: true, filename: 'dist/bundle-report.html' }))
  }

  return {
    plugins,
    define: {
      __BUILD_DATE__: JSON.stringify(new Date().toISOString()),
      __COMMIT_HASH__: JSON.stringify(getCommitHash()),
      __APP_VERSION__: JSON.stringify(getAppVersion()),
    },
    resolve: {
      alias: [
        ...visualEditorAliases,
        // The transplanted parser tests are written for another runner and import the package as 'src'.
        ...(process.env.VITEST
          ? [
              { find: /^bun:test$/, replacement: 'vitest' },
              { find: /^src(\/.*)?$/, replacement: `${path.resolve(import.meta.dirname, './src/features/visual-editor/vendor/packages/parser/src')}$1` },
            ]
          : []),
        ...Object.entries({
        '@': path.resolve(import.meta.dirname, './src'),
        // Monaco 0.56's export map no longer exposes its legacy worker
        // subpaths to Vite. The aliases retain our bundled worker setup and
        // also cover monaco-yaml's internal import.
        'monaco-editor/esm/vs/editor/editor.worker': path.resolve(
          import.meta.dirname,
          './node_modules/monaco-editor/esm/vs/editor/editor.worker.js'
        ),
        'monaco-editor/esm/vs/editor/editor.worker.js': path.resolve(
          import.meta.dirname,
          './node_modules/monaco-editor/esm/vs/editor/editor.worker.js'
        ),
        'monaco-editor/esm/vs/language/json/json.worker': path.resolve(
          import.meta.dirname,
          './node_modules/monaco-editor/esm/vs/language/json/json.worker.js'
        ),
        'monaco-editor/esm/vs/language/json/json.worker.js': path.resolve(
          import.meta.dirname,
          './node_modules/monaco-editor/esm/vs/language/json/json.worker.js'
        ),
        // monaco-vim (modalità Vim opzionale di Code Studio) importa due moduli interni senza estensione.
        'monaco-editor/esm/vs/editor/editor.api': path.resolve(
          import.meta.dirname,
          './node_modules/monaco-editor/esm/vs/editor/editor.api.js'
        ),
        // y-monaco uses the same legacy entry with an explicit .js extension.
        'monaco-editor/esm/vs/editor/editor.api.js': path.resolve(
          import.meta.dirname,
          './node_modules/monaco-editor/esm/vs/editor/editor.api.js'
        ),
        'monaco-editor/esm/vs/editor/common/commands/shiftCommand': path.resolve(
          import.meta.dirname,
          './node_modules/monaco-editor/esm/vs/editor/common/commands/shiftCommand.js'
        ),
        }).map(([find, replacement]) => ({ find, replacement })),
      ],
    },
    build: {
      chunkSizeWarningLimit: 1000,
      rollupOptions: {
        output: {
          manualChunks,
        },
      },
    },
    test: {
      setupFiles: ['./vitest.setup.ts'],
    },
  }
})
