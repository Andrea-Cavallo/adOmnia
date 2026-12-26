# CLAUDE.md — adOmnia IDE (Code Studio / IDE Platform)

Guidance for Claude Code when touching **any part of the IDE**. It adds to the root `CLAUDE.md` (product-first, local-first, reuse, small surgical edits) and does not replace it. This file is loaded when you work under `internal/ide`, `internal/codestudio`, `internal/languages`, `frontend/src/components/code-studio` and `frontend/src/components/ide` (the last four hold a one-line pointer to it).

The IDE is a flagship area: it must feel like a real IDE (fast, stable, never losing user work), not a demo.

---

## Remote SSH dialog design

Keep Remote SSH dialogs consistent with Connect to Host and Open Remote Folder. Reuse `CodeStudioModal` with `gs-nothing-soft` in `frontend/src/components/code-studio/codeStudioNothingDialogs.css`. Use Doto for headings, monospace for paths and hosts, theme tokens, restrained monochrome surfaces and rounded actions. Keep the circular close button visible at rest (40px target, 21px glyph). Icon-only buttons need zero padding and non-shrinking SVGs. Let short folder lists fit their content and scroll long lists. Check keyboard focus, light and dark skins, narrow windows and long paths when changing these dialogs.

## What it is

**adOmnia IDE Platform + language adapters.** Code Studio is the host and composition root on top of a language-agnostic core. Go lives in `internal/languages/golang`; Java in `internal/languages/java` (JDT LS, JDK, Maven/Gradle, debug and JaCoCo); the web frontend languages (TypeScript/JavaScript, HTML, CSS, JSON) live in `internal/languages/web`, with the Live Server in `internal/ide/preview` (see `docs/LIVE-PREVIEW.md`); Python in `internal/languages/python` (basedpyright, pytest, debugpy). Rust in `internal/languages/rust` (Cargo, rustup toolchains, rust-analyzer, `cargo test`, CodeLLDB; see `mds/MULTILANGUAGE-IDE.md` §9.6); the declared rows (C/C++, C#, F#, PHP, Swift, …) in `internal/languages/declared`. The original 12-phase migration is complete; feature code still leaving the host follows `docs/architecture/ide-package-rules.md`.

Read before non-trivial work:

| File | Use |
|------|-----|
| `docs/architecture/go-coding-rules.md` | **Go code rules**: KISS/YAGNI, DRY, fail fast, naming, errors, concurrency, comments, tests |
| `docs/architecture/ide-package-rules.md` | **Package layout and rules**: where code goes, how to move code out of codestudio, shared test setup, a new language |
| `docs/CODE-STUDIO.md` | Usage, trust model, optional tools, persistence schema, shortcuts, limits |
| `mds/MANUAL-CHECK.md` | In-app checks still to tick (local, may be absent) |
| `docs/SOUL.md` | Any UX / visual decision |

---

## Where code lives

```
internal/ide/*              CORE, language-agnostic: language (Language + capabilities, registry), project (Unit),
                            lsp (protocol), dap, run, testing, sdk, process, security, graph, apicontract, remote, startup
internal/ide/workspace/     shared vocabulary: Project, Session, Document, DocumentID, DiskChange, ReadTextFile
internal/ide/langserver/    language server manager (LSPManager): processes, documents, budget, editor features
internal/ide/terminal/      PTY terminals and shell profiles
internal/ide/idetest/       shared TestMain (fake gopls, isolated git) and fixtures — tests only
internal/ide/preview/       Live Server (static server, dev-server proxy, preview Manager), language-agnostic
internal/languages/web/     Web ADAPTER: typescript/html/css/json, project + package-manager detection, LSP specs
internal/languages/golang/  Go ADAPTER: detection, SDK, gopls ServerSpec, run options, test2json, race reports,
                            Delve/runtime extensions, architecture/error/context analyses…
internal/codestudio/        HOST: composition root + `Service` facade for Wails; languages registered in languages.go;
                            moved types are re-exported by *_aliases.go; code not yet migrated still lives here
internal/codestudiowindow/       native per-session windows
code_studio_bindings.go (root)    thin Wails service `GoIDE` — the STABLE facade
frontend/src/components/ide/languages/<id>/   language contributions (IdeLanguageContribution)
frontend/src/components/code-studio/                Code Studio UI (CodeStudioPanel.tsx etc.)
frontend/src/lib/code-studio/                       pure helpers used by stores
frontend/src/stores/codeStudio*.ts                 stores (one per concern)
```

### Hard rules (enforced by tests — they fail the build)

- Dependency direction: `internal/codestudio` (host) → `internal/ide/*` (core) ← `internal/languages/<lang>` (adapter).
- The core **never** imports an adapter or Go tooling libs (`golang.org/x/mod`, `x/tools`, `x/exp/trace`, pprof…). Adapters **never** import `internal/codestudio`. See `internal/ide/architecture_test.go`. This includes the core's tests (`go list -deps -test`): they use fake languages, and tests that need a real adapter live in the adapter.
- Any feature that starts a process must go through the process layer and check `session.Project.Authorization == AuthorizationPermitted` (`process_launch_guard_test.go` guards this).

### Placement decision

1. Language-agnostic (editor, terminal, processes, search, SDK plumbing, LSP/DAP lifecycle) → `internal/ide/*`.
2. Go-only (gopls, Delve, go.mod, pprof, race…) → `internal/languages/golang`.
3. The `internal/codestudio` `Service` method only wires; keep it thin. New logic goes into a core package or an adapter, never into a new `codestudio` file; moving existing code follows `docs/architecture/ide-package-rules.md` (keep type names, alias in codestudio, regenerate bindings).
4. Search for an existing helper first (tool locator, process spec, event router…). No sixth copy of "find this tool on PATH".

---

## Platform conventions

- **Capabilities are small interfaces** in `internal/ide/language` (`Language`, `ProjectDetector`, `DocumentSelector`, `Runner`, `TestRunner`, `DebugAdapterProvider`…), found by type assertion. Add one only together with its first real consumer in the core. No `switch language` in the core.
- **Languages registered in one place:** `internal/codestudio/languages.go`.
- **Projects are `project.Unit`s** (`go.mod`, tomorrow `pom.xml`/`package.json`); a folder can mix languages. `Project` has no Go fields: use `goLayoutOf(project)` (backend) or `goProjectLayout`/`goModules` from `lib/code-studio/goProject.ts` (frontend).
- **The UI learns languages from the backend** (`GetCapabilities().languages`). Monaco providers register on `languageServerEditorLanguages()`, never on a literal `'go'`.
- A language server is an `lsp.ServerSpec` built by its adapter; managed servers expose the existing `lsp.ServerProvider` capability (`internal/ide/lsp/provider.go`). Reuse it rather than introducing a parallel provider interface.
- A language whose server covers several units groups them with `language.ServerRoots` (Rust: one rust-analyzer per Cargo workspace). The host never starts more than `maxUnitServers` (8) unit servers per language and session.
- Run-configuration DTO keeps its flat Go fields **on purpose**: it is the `.adomnia/run-configurations.json` format shared via Git. Migrate in loaders; never break persisted JSON.
- `ide/sdk` tool-version cache stays process-wide.

### Deliberate non-goals — do NOT "finish" these without a real second consumer
- Mass move of `components/code-studio` into `components/ide` (move a file when a second language uses it).
- A parallel `LanguageServerProvider` interface or a tool-window registry without a concrete consumer.
- Removing flat Go fields from the run-config DTO.

---

## Adding things

**A language:** package `internal/languages/<lang>` implementing `language.Language` + the capabilities it really supports; one line in `internal/codestudio/languages.go`; `lsp.ServerSpec` builder if it has a server; frontend folder `components/ide/languages/<lang>/` with its contribution (icon: add the Simple Icons slug to `scripts/generate-brand-icons.mjs`, regenerate) and one line in `IDE_LANGUAGES`.

**A feature:**
1. Place it (see above), expose in `code_studio_bindings.go`, regenerate bindings with the `wails3` pinned in `go.mod` (`go run github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0 generate bindings …` if the CLI is absent).
2. Add the command to `components/code-studio/codeStudioCommands.ts` (menu, label, binding, availability reason when disabled), or to the language's `commands.ts` with `requires: { language }`; handle it in `CodeStudioPanel.tsx`. Menus, shortcuts and help read that registry.
3. Route backend events by `sessionId`/`resourceId` (+ `language` for language servers) in the matching `stores/codeStudio*.ts`. **State never crosses sessions.**
4. Stores import pure helpers from `lib/code-studio/`, never from `components/`.
5. **Keep Code Studio lazy:** never import its modules from `App.tsx` or startup code (`npm run check:startup` enforces it).
6. Update `docs/CODE-STUDIO.md` (+ the active mds plan) when behaviour, storage or shortcuts change.

---

## Product quality bar (IDE-specific)

- **Never lose user work:** unsaved buffers, crash recovery, resilient saves, terminals/processes closed on trust revoke.
- **Responsiveness:** nothing blocks the UI thread; heavy analysis is async/cancellable; respect low-resource mode; gopls lifecycle and resource monitor exist — reuse them.
- **Trust model:** untrusted project = no process launches, no tool execution. Errors shown to the user are clean (no raw terminal dumps).
- **Windows first-class:** hide spawned CLI consoles (`hide_windows.go`), path/URI and UTF-16 offsets handled in the lsp layer.
- **Visual cohesion:** IDE panels use the shared tokens, `ResizeHandle`, `PanelHeader`; both themes; no hardcoded palette colors; consistent hover/active/loading/error feedback; keyboard-friendly (tabs, menus, dialogs).
- **AI features** (Copilot, Ask AI, fixes): minimal context, cache, stream, measure token/latency; credentials never reach the renderer.

---

## Verification

Per CLAUDE.md root: focused tests, not the whole suite after every change.

```bash
# backend
go vet ./internal/ide/... ./internal/languages/... ./internal/codestudio/...
go test ./internal/ide/... ./internal/languages/golang/... ./internal/codestudio/ -run <Focus>
# a new test package that starts processes or commits to git: func TestMain(m *testing.M) { idetest.Main(m) }
go test ./internal/ide/ -run 'Architecture|CoreDoesNot|AdaptersDo'   # layering gate
# frontend (from frontend/)
npx tsc --noEmit
npx vitest run src/components/code-studio/<file> src/lib/code-studio src/stores/codeStudio
npm run check:startup     # whenever imports around the entrypoint change
```

- **Never `go build .` in the repo root** (overwrites `adomnia.exe` with a console exe without icon): use `go vet` or `go build -o NUL`.
- Final integration of a big change: `npm run build`, then try it for real (`wails3 task dev`) — open the IDE, open a Go project, edit, run, debug, test. Verify the actual user flow, not just green tests.
- Manual smoke checklist: the Code Studio items in `mds/MANUAL-CHECK.md` (local).

---

## Don'ts

- Don't add feature logic to the root binding files.
- Don't hardcode `'go'`, `.go` or `gopls` in generic code (core, generic stores, generic editor providers).
- Don't duplicate tool-locator / process-spec / event-routing logic.
- Don't store per-session state in module-level globals.
- Don't touch persisted formats (`.adomnia/run-configurations.json`, bbolt schema, localStorage keys) without a loader migration and a note in `docs/CODE-STUDIO.md`.
- Don't ship a language that works only inside the editor: its HTTP routes, datasources, topics must reach the shared Developer Context entities so API Workspace, Mock and Live Session work like for Go (see "Language parity" below).

---

## Platform rules (moved from the root CLAUDE.md)

Code Studio is the **adOmnia IDE Platform + Go Language Adapter**: the 12-phase migration from "a Go IDE" is complete; the package layout and its rules are in `docs/architecture/ide-package-rules.md`. Go is the primary language; the web frontend languages (TypeScript/JavaScript, HTML, CSS, JSON) are the second adapter (`internal/languages/web`, Live Preview in `internal/ide/preview`, see `docs/LIVE-PREVIEW.md`); Java (JDT LS, Maven/Gradle, debug) and Python (basedpyright, pytest, debugpy) are delivered adapters; Rust (`internal/languages/rust`) is complete in code and tests — Cargo crate/workspace detection, toolchain selection, run with build diagnostics, `cargo test`, CodeLLDB debug, rust-analyzer and the product entities — and waits only for its manual app checks (RS-M1…RS-M10 in `mds/MANUAL-CHECK.md`, RS-M7 being the integration gate; see `mds/MULTILANGUAGE-IDE.md` §9.6).

- **The host only wires.** `internal/codestudio` keeps the session map, the trust check and one-screen `Service` methods; feature logic lives in a core package (`ide/workspace` for the shared Project/Session/Document types, `ide/langserver` for language servers, `ide/terminal`…) or in an adapter. Moved types keep their names and get an alias in a `codestudio/*_aliases.go` file, so the `GoIDE` bindings and their TypeScript models do not change. Server-specific knobs travel in `lsp.ServerSpec` (e.g. `HiddenCodeActionKinds`, `ChangeSignatureCommand`), never as an adapter import in the core. Full rules: `docs/architecture/ide-package-rules.md`.
- **Test setup:** a package whose tests start processes, commit to git or fake a language server uses `func TestMain(m *testing.M) { idetest.Main(m) }` (empty global git config, fake gopls). Shared helpers: `internal/ide/idetest`, `internal/ide/process/proctest`.
- **The Wails service `GoIDE` stays the stable facade**; moved types are re-exported as aliases in `internal/codestudio` so bindings and call sites keep working. The run-configuration DTO keeps its flat Go fields on purpose: it is also the `.adomnia/run-configurations.json` format shared through Git.
- **Legacy names kept on purpose (persisted or public contracts, rename only with a migration):** Wails service `GoIDE` (binding file `bindings/github.com/Andrea-Cavallo/adOmnia/goide.ts`), bbolt bucket and data dir `goide`, Docker label `adomnia.goide.session`, plugin events `onGoStudio*` (user plugins subscribe to them). Renamed with migration: rail id `goide` → `codestudio` (alias in `normalizeRailItem`), localStorage `adomnia.goide.*` → `adomnia.codestudio.*` (`lib/legacyStorageMigration.ts`, old keys are kept).
- The Go adapter package is named `golang` (`go` is a keyword).
- **Installing a language tool (language server, debugger, SDK helper) is always visible and explicit — reuse `frontend/src/stores/codeStudioToolInstall.ts`, never a silent or ad-hoc install.** The install is confirmed with the exact command (`confirm`), then `beginToolInstall(sessionId, '<tool-task-id>', 'Installing <name>…')` opens the Run console (where the output goes) and shows a spinner task in the status bar; on `run.finished` call `endToolInstall(sessionId, id, succeeded)` (a failure brings the Run console back). The editor notice (`CodeStudioWebServerNotice`) shows `Install…` while the tool is missing and `Show output` while it installs, then disappears and the server starts by itself. Every new language (Python, Rust…) implements `lsp.ServerProvider` (`InstallPlan` = the one command shown in the confirm) and sets `providedServer: true` in its UI contribution; the generic store runs the confirm → Run console → status bar task. Never copy `service_web.go`. Pin the download to a fixed release (JDT LS: a moving `latest` snapshot started requiring Java 25) and adds an in-app check to `mds/MANUAL-CHECK.md` (see ML-9.M8). Keep the status label short (the bar truncates it).
- **Language parity (every language, not just Go).** A language is not "supported" until it plugs into the whole adOmnia, with the same standards Go has: Run/Debug/Test with the shared tree and rerun, build errors clickable, tool install via `codeStudioToolInstall`, and the cross-product integrations. In particular, HTTP handlers of any language (Spring `@RestController`, tomorrow Express/FastAPI…) must become Developer Context `route` entities (`internal/devcontext`, one small detector per language that reuses the adapter's parser — see `javaroutes.go`), because API Workspace, Mock, cURL, OpenAPI, Live Session and the "Open API" collection all read those entities. Never write a Go-only regex path for something another language can reach through entities. Same for datasources, topics, gRPC and WebSocket: detect → entity → shared lens/action. Before closing a language feature ask "does it work from the API test side, the mock server and the live session too?". Add the check to `mds/MANUAL-CHECK.md`.
- **Deliberate non-goals (do not "finish" them without a real second consumer):** no mass move of `components/code-studio` into `components/ide` (move a file when a second language uses it), no tool-window registry (managed language servers — web, Java — implement `lsp.ServerProvider`: locate, `ServerSpec`, one visible `InstallPlan`; the host's generic `Provided*`/`PreviewServerInstall` methods and the frontend `ideLanguageServers` store serve every language, Go keeps its own gopls lifecycle), the tool-version cache in `ide/sdk` stays process-wide (it caches facts about files).
