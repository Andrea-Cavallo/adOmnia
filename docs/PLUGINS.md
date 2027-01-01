# Plugin system

adOmnia plugins extend the toolbox and Code Studio without touching the core app. A plugin is a **folder with a `manifest.json`** and optional scripts or assets, installed from **Plugins → Install** (from folder, from package, or from manifest JSON). Everything runs **local-first**: no marketplace, no telemetry, no cloud.

A complete, installable example lives in [`examples/plugins/hello-adomnia`](../examples/plugins/hello-adomnia/README.md).

## Package format

```
my-plugin/
  manifest.json      # required
  main.js            # JS runtime entry point (runtime: "js")
  plugin.wasm        # Wasm runtime entry point (runtime: "wasm")
  skins/…            # skin theme + stylesheet
  web/…              # web view pages and their assets
```

```json
{
  "id": "acme.word-tools",
  "name": "Word Tools",
  "version": "1.2.0",
  "author": "You",
  "description": "Counts and transforms words.",
  "runtime": "js",
  "entryPoint": "main.js",
  "permissions": ["storage", "notifications", "project.read"],
  "actions": [{ "id": "count", "name": "Count words" }],
  "hooks": [{ "event": "onSave", "handler": "onSave" }],
  "settings": [{ "key": "mode", "label": "Mode", "type": "select", "default": "words", "options": ["words", "chars"] }],
  "contributes": { … }
}
```

- `id` — `[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}`, unique; no dots (path-traversal safe).
- `runtime` — `js` (goja sandbox), `wasm` (WASI preview 1 command module), or `none` (data-only: skins, templates, languages without code). A `none` plugin cannot declare actions or hooks.
- `permissions` — capabilities the plugin asks for; enforced by the backend on every host call (see [Capabilities](#capabilities)).
- `actions` — functions the plugin exports; every contribution that runs code points at a declared action, so it goes through the sandbox, permissions and limits like any other call.
- `hooks` — event handlers (`onRequest`, `onResponse`, `onSend`, `onSave`, `onImport`, `onExport`, `onStartup`, `onShutdown`, `onThemeChange`, `onEnvChange`, `onTabOpen`, `onTabClose`, plus events registered by modules such as Code Studio).
- `settings` — persisted per-plugin settings, editable in the plugin card.

All paths in the manifest must stay **inside the plugin folder**: absolute paths, `..` traversal and symlinks are refused at install time and again at every read.

## Contribution points (`contributes`)

| Point | What it adds | Code needed |
| --- | --- | --- |
| `commands` | Commands in the Code Studio palette, the app command palette and the Plugins menu | action |
| `codeActions` | Editor lightbulb / context menu entries that may rewrite the selection or file (through the review flow) | action |
| `analyzers` | Run on save; return `{diagnostics: [...]}` shown as editor markers and in Problems | action |
| `templates` | File trees offered by New Project | no (data) |
| `languages` | File extensions, Monaco grammar, optional LSP server over stdio | no (data) |
| `adapters` | Framework / broker / database detection by Go module path | no (data) |
| `skins` | A theme JSON + optional stylesheet, in the theme catalog | no (data) |
| `views` | Web views: sandboxed HTML pages mounted as `panel` or `dialog` | no (the page talks through the bridge) |
| `statusBar` | Status bar items; clicking runs an action | action |

Declarations are live as soon as the plugin is enabled — before any code runs. Invalid manifests are refused as a whole, with the reason shown on the plugin card.

### Skins

```json
"skins": [{ "id": "neon", "name": "Neon Nights", "theme": "skins/neon.json", "styles": "skins/neon.css" }]
```

- `theme` — same shape as the themes module (`colors`, `fonts`, `spacing`, `radii`, `shadows`, `meta`); validated on load, invalid skins are skipped with a console error.
- `styles` — CSS whose rules key off `[data-skin='<id>']` (the contribution id), like the built-in skin stylesheets. It is injected only while the skin is active.
- The catalog id is `plugin:<pluginId>:<skinId>`, so two plugins can ship the same skin id.
- `meta.personalOverride: "false"` in the theme JSON keeps the skin's own colors over the personal accent/base derivation (without it, a personal base color replaces the skin's surfaces, text and borders).
- `meta.mode: "dark" | "light"` declares the mode explicitly.

### Web views

```json
"views": [
  { "id": "hello", "title": "Hello Panel", "location": "panel", "web": "web/index.html" },
  { "id": "about", "title": "About", "location": "dialog", "web": "web/about.html" }
]
```

- `panel` — mounts in the plugin panel area (Plugins → Open Panel), with tabs when a plugin declares several.
- `dialog` — opens as a modal (Plugins → Open Dialog).
- The page runs in an iframe with `sandbox="allow-scripts"`: **opaque origin, no network, no cookies, no storage, no access to the host DOM**. A CSP (`default-src 'none'; connect-src 'none'; img-src data:; …`) is injected before any plugin script.
- Package files load through `adomnia.asset(path)` (base64) — relative URLs do not work in a sandboxed `srcdoc`, so build pages that fetch their own assets through the bridge (inline the CSS/JS or load them via `asset`).

#### The `window.adomnia` bridge

| Call | What it does | Gate |
| --- | --- | --- |
| `adomnia.asset(path)` | base64 of a package file | plugin enabled; path inside the plugin |
| `adomnia.call(action, args)` | runs a declared action (JS/Wasm runtime) | action declared |
| `adomnia.notify(title, message, kind)` | desktop notification | `notifications` capability |
| `adomnia.storage.get/set/delete(key)` | the plugin's own persistent storage (bbolt) | `storage` capability |
| `adomnia.ui.pick(title, items)` | host list dialog → chosen key or `null` | interactive (user-mediated) |
| `adomnia.ui.confirm(title, body)` | host confirm dialog → boolean | interactive |
| `adomnia.ui.input(prompt, value)` | host input dialog → string or `null` | interactive |
| `adomnia.project.list()` | open, trusted Code Studio projects | `project.read` capability + project trust |
| `adomnia.project.readFile(path, sessionId?)` | text of a file inside a trusted project (path-validated, ≤ 1 MiB) | `project.read` + trust |
| `adomnia.editor.document()` | the active editor document `{documentId, path, relativePath, language, text}` | `editor.read` capability |
| `adomnia.editor.replaceText(text)` | proposes a whole-document replacement — **always through the user-reviewed pending-change flow**, never a direct write | `editor.write` capability + review |

Every data-access call is executed by the Go backend, which re-checks the plugin's capabilities; the host answers only messages coming from its own iframe, and only about that iframe's plugin. Interactive calls (`ui.*`, `editor.*`) are mediated by the user: dialogs are host-rendered, and editor writes always land in the review flow.

## Runtimes

### JavaScript (goja)

`main.js` exports functions; each export becomes callable as an action or hook handler:

```js
export function count(args, adomnia) {
  const text = (args && args.text) || ''
  adomnia.log.info('counting ' + text.length + ' chars')
  return { words: text.split(/\s+/).filter(Boolean).length }
}
```

- Signature: `(args, adomnia)`; the return value must be JSON-serializable.
- `adomnia` exposes `http.fetch`, `storage.get/set/delete`, `log.info/error`, `ui.notify`, `env.get` and `call(name, arg)` — each gated by its permission.
- One VM per call, interrupted at the time limit; pending promises are rejected (no async I/O inside the sandbox).

### WebAssembly (WASI preview 1)

A command module with a plain JSON contract, so any language can implement it (Go `wasip1`, Rust `wasm32-wasip1`, TinyGo):

```
stdin  ← {"function": "<action or hook>", "args": {...}, "settings": {...}, "pluginId": "..."}
stdout → the JSON result (empty = no result)
stderr → plugin log lines
exit   → 0 on success; any other code is an error, with stderr as the message
```

No filesystem, network, environment or clock beyond WASI defaults; memory and time are capped.

## Capabilities

Permissions are capability strings, enforced by the backend on every host call. Flat legacy names keep working; granular capabilities add scoped grants:

| Capability | Risk | Unlocks |
| --- | --- | --- |
| `project.read` | low | `project.list`, `project.readFile` inside trusted projects |
| `project.write` | high | (reserved) writing project files |
| `editor.read` | low | `editor.document` |
| `editor.write` | medium | `editor.replaceText` (always user-reviewed) |
| `vcs.read` | low | (reserved) repository status and history |
| `storage` | low | the plugin's own key-value storage |
| `notifications` | low | desktop notifications |
| `env` | low | allowlisted environment variables |
| `http` | medium | `http.fetch` |
| `net:<host>` | medium | HTTPS fetch to that host; `net:*.example.com` covers subdomains |
| `clipboard` / `clipboard.read` | medium | clipboard write / read |
| `secrets` | medium | secret storage access |
| `fs.read:<path>` / `fs.write:<path>` | high | files under that path (subtree grant) |
| `process:<program>` | high | running that program |
| `ide.commands` | high | running any IDE action |
| `*` | high | everything (use sparingly) |

Grants cover the exact capability, `*` covers everything, an `fs.*` grant covers its subtree (`fs.read:/data` covers `fs.read:/data/sub/file` but not `fs.read:/database`), and `net:*.host` covers that host's subdomains. The plugin card shows each permission with its risk color (green / amber / red). A call without its capability fails with `permission denied` and the plugin keeps running.

## Security model

- **Sandbox** — JS runs in an isolated goja VM per call; Wasm runs as a WASI command module with no host access; web views run in a sandboxed iframe with an opaque origin and no network.
- **Capabilities** — every host call re-checks the plugin's grants in the backend; the frontend mirror only gates interactive flows.
- **Path safety** — manifest paths and asset reads must stay inside the plugin folder (or the project root for `project.readFile`); traversal, absolute paths and symlink escapes are refused.
- **Signatures** — plugins can be signed (`signature.json`); invalid signatures disable the plugin. Trust keys are managed in Plugins → Developer tools.
- **Trust** — project-reading APIs require the Code Studio project to be trusted, like every other IDE tool.
- **Review** — editor writes always go through the pending-change review; nothing writes files behind the user's back.
- **Limits** — time and memory caps per execution; asset reads capped at 16 MiB; project file reads at 1 MiB; storage values at 1 MiB.

## Developer mode

**Plugins → Developer tools** links a source folder: every change reinstalls the plugin (hot reload, 300 ms debounce), re-verifies the signature and records logs (`log.info/error`, Wasm stderr, execution errors) in the plugin log. The edit loop is: change files → watch the panel/status bar/skin update.

Regenerating Wails bindings after changing Go binding signatures: `./bin/wails3.exe generate bindings -ts` (the repo pins wails3 v3.2.0; the `-ts` flag is required for TypeScript bindings).
