# Code Studio

## Live templates and workspace Undo (2026-11-26)

**Code → Insert Live Template…** (`Ctrl/Cmd+J`) opens a searchable palette for the
current editor language. **Surround With…** (`Ctrl/Cmd+Alt+T`) wraps selected code.
The editor context menu exposes both actions. Twenty built-in templates cover Go,
Java, Python, Rust and TypeScript/JavaScript. Fields with the same name stay linked;
Tab moves to the next field. Neither action needs a language server or starts a process.

Typing an abbreviation also offers a snippet in normal completion. This follows
Monaco's completion acceptance rather than taking over Tab globally. Automatic
suggestions skip comments/strings and stop tokenizing when the prefix or current
line exceeds 131,072 UTF-16 code units; the explicit palette remains available.
Postfix completion is not part of this first implementation.

**Code → Export Live Templates…** exports a JSON array. Edit the exported data and
use **Import Live Templates…** to merge custom templates by id: matching ids replace
their previous definitions, other custom templates stay. The supported fields are
`id`, `abbreviation`, `description`, `body`, and `languages` (Monaco language ids).
Bodies use `$NAME$` for linked fields, `$SELECTION$` for selected code, `$END$` for
the final caret and `$$` for a literal dollar. Template bodies are data, never
evaluated as expressions or commands. Import is limited to 1 MiB, 200 templates
and 32,768 characters per body. Invalid imports or storage failures leave the old
set intact. The new localStorage key is `adomnia.codestudio.liveTemplates.v1`;
there is no change to existing settings or workspace formats.

After a text-only refactoring of several existing documents, **Edit → Undo
Workspace Change / Redo Workspace Change** restores all its buffers together.
These actions keep ordinary editor Undo/Redo intact. History is local to the
session and window, bounded to ten entries and approximately 16 MiB of UTF-16
snapshots, and cleared on project close. If a target was changed, closed or became
read-only, the entire undo/redo is refused. Restored buffers use normal dirty/save
and autosave behavior; history does not roll back external disk changes.
Refactorings that create files remain supported but explicitly do not provide
workspace Undo. Filesystem transactions for creation/deletion/moves are still pending.

Focused tests and a browser fixture with real Monaco exercise insertion, linked
fields, indentation, keyboard palette navigation, cancellation, both themes and
multi-model Undo/Redo with conflict refusal. Native Wails acceptance, including
file dialogs, editor emulation and detached windows, remains open in
`mds/OPENIDEA-IDE-PORT.md` (local plan).

## Source and runtime Context (2026-10-10)

The Context side pane connects a source line to goroutines created or waiting there. It shows their actual channel/mutex waits, links to debugger threads and labels source-only findings as STATIC. Error lines show the matching paused frame's error values and reuse the on-demand Unwrap inspector. Runtime values are optional and appear only for the matching paused frame.

Trace Studio's **Runtime context in gO** action routes a span through the entity router, opens its source in the owning project and reveals Context with service, duration, status, trace ID and attributes. Clear the selection when finished. No process or debugging session starts from this action.

Implemented and checked with TypeScript and focused concurrency/error/line-context tests. Native desktop acceptance remains in `mds/todo-ide.md`.

Code Studio is the Code Studio built into adOmnia. It opens real Go projects, understands them through gopls, and runs, tests and debugs them with the project's own Go SDK. It connects to the rest of adOmnia: Git Studio, Docker Lab, Database Studio, Broker Studio, the API Client, plugins and the AI provider.

Everything stays on your machine. Nothing in a project runs until you trust it.

## IDE platform refactor status (2026-10-03)

The product still exposes the Code Studio UI and the existing `GoIDE` Wails service. The backend now separates the shared IDE core (`internal/ide`) from the Go adapter (`internal/languages/golang`); this does not add another language or change the trust model.

The debugger lifecycle, breakpoint store and DAP operations live in `internal/ide/dap`. Adapter startup supports both stdio and TCP readiness; Delve supplies its launch/attach parameters, Go error messages and explicit console evaluation retry. Goroutines, runtime defer chains, memory inspection and register configuration belong to the Go adapter and use the core's `dap.Session` interface. Existing saved line-number breakpoints and current breakpoint options remain readable.

Run configurations also have additive `language` / `languageOptions` fields. The core stores language options as opaque JSON. Legacy Go fields remain accepted and exposed by the facade for the current frontend; persisted state keys, workspace schema and `.adomnia/run-configurations.json` format/version remain unchanged. Explicit secret environment values are still removed from snapshots and shared files.

Play, Build and Debug resolve their target through the registered language adapter before a command is built. For Go, a project whose `go.mod` is at the root and whose executable is under `cmd/` runs that package from the owning module. Nested modules and `go.work` members keep separate working directories. On the first Play, Code Studio saves a shared module-scoped Run configuration. With several `main` packages it prefers the active file, then `cmd/<module-name>`; if neither identifies one target, it asks instead of guessing.

Phases 1–12 are complete. The shared core owns processes, configurations, Run chains/compound execution, generic Make/Docker/command workflows and test lifecycle/history/publication. Go adapters own command options, test2json, race reports and Go source interpretation; the Wails facade preserves existing APIs and persisted fields. A fixture language runs and tests through the registry with no Go on PATH, including saved opaque options, environment files and generic commands. In the UI, `GetCapabilities().languages` lists the registered languages; each one contributes its icon, menu, commands and editor languages from `frontend/src/components/ide/languages/<id>/`. The project model carries language units only: Go modules, `go.work` and loose folders are derived from them (`goLayoutOf` in the backend, `lib/code-studio/goProject.ts` in the frontend). The package layout and its rules are in [ide-package-rules.md](architecture/ide-package-rules.md).

Phase 8 was published in [`fe3456a`](https://github.com/Andrea-Cavallo/adOmnia/commit/fe3456ac351ebae9ce7d8cbd76b2ca0b070df4e4), following the phase 9 backend in `daa2e89`. Validation passed: full Go suite with managed gopls/Delve, build/vet, focused race regressions, pinned Wails bindings, TypeScript, frontend build and startup budget. Real Make passed; real Docker integration was skipped because the daemon was stopped. The new desktop build has not received the complete manual smoke check, and macOS/Linux validation remains open in phase 12.

## Flexible tool views

Go optimization and Git open from the bottom status bar. Their duplicate left-stripe shortcuts have been removed; the Go action remains conditional on a Go module. Existing panel IDs, shortcuts and saved layout remain compatible.

Git opens on **Log**, with the commit graph, branch/tag labels and merge connections visible beside each commit. The graph reuses Git Studio's layout and renderer with compact IDE rows; **Git** still shows local changes and **Worktrees** lists linked checkouts.

Git also detects separate repositories inside the open project folder, including worktrees with a `.git` file. Select the repository in the Git panel header to inspect its branch, changes and history or run Git actions. File history follows the file's owning repository; staging and commits reject files belonging to a different repository. Discovery stays local, does not follow symlinked directories and skips hidden/generated/dependency folders, with a depth limit of eight and a limit of 10,000 visited directories. Repository selection is session-only; persisted workspace formats are unchanged.

Project and chat columns resize to the available workspace width instead of fixed 420/360 px caps. The bottom panel also follows the available height. Existing saved pane dimensions use the same storage fields and remain readable; no migration is required.

Run output, Terminal, Service logs, Copilot Chat and milk have common controls: choose **Bottom / Left / Right**, **Maximize tool**, or **Open tool in separate window**. Open Service logs with its left tool-stripe button; it shows the selected run's stdout/stderr without the command/exit headers, with an independent text filter. Run and logs can be visible together.

Native tool windows share the existing project's processes and AI conversations. **Bring back to project**, or closing the tool window, returns its view without stopping the process or cancelling the conversation. Settings and source links open in the owning project window. Closing or moving the project closes its detached tool views.

Tool positions are saved locally per session in the additive `adomnia.studio.toolLayout.v1` key. Chat drafts, console filters/stdin and terminal active/split selections are shared between the project and its tool windows for the current app session; they are not written to disk by this feature. Existing workspace and IDE persistence schemas are unchanged. Native window bounds, drag-and-drop docking, arbitrary tab groups and named layout presets are future work; see [the modular workspace plan](architecture/modular-workspace.md).

## Using Code Studio

1. **Open a project** with *File → Open Project* (Ctrl+O), a recent project, or *New Project* (a Go template runs `go mod init` after you confirm; the **Static website** and **Node.js script** templates run no command and only write their files). New Project offers Go templates — empty module, CLI, REST service, gRPC service, worker, Kafka producer/consumer, library — plus your own templates: folders in `<user config dir>/adomnia/go-templates/`, where `__MODULE__`, `__NAME__` and `__PACKAGE__` are replaced in file contents and paths. The gRPC and Kafka templates run `go mod tidy`, pinned to the versions adOmnia itself uses, so they resolve from the module cache; if that fails (offline) the project is still created and a warning asks you to run Tidy. A project may be a module, a `go.work` workspace, or a folder inside a larger repository.
2. **Trust it.** A newly opened project is *opened* only: you can browse and edit files, but no tool runs. The first time a folder is opened, a dialog asks whether to trust it; *Trust Folder* allows local Go tools and is remembered for that folder, so reopening it never asks again. *Browse Only* keeps tools off for the session; trust later with *Go → Trust Project Tools* (the same command revokes it).
3. **Pick a Go SDK.** Code Studio detects Go on `PATH`, or installs an official release from *Go → Go SDKs & Toolchains…*. Each project can use a different SDK; click the Go version in the status bar to switch quickly. The toolchain dialog shows `GOROOT`, `GOPATH`, the module proxy/privacy settings and the target platform, and edits them for *This project* or as the *Global default* used by projects without their own settings: Go binary, `GOPROXY`, `GOPRIVATE`, `GONOPROXY`, `GONOSUMDB`, CGO, `GOOS`/`GOARCH`, build tags (written to `GOFLAGS` as `-tags=`) and other variables. It reads the `go` and `toolchain` directives of `go.mod` and warns when the selected SDK is older: with `GOTOOLCHAIN=local` the build would fail, otherwise `go` would download the newer toolchain. Its *Go tools* section health-checks gopls, the linter and Delve, and installs or updates them to `@latest`.
4. **Write code.** gopls provides completion, diagnostics on unsaved buffers, hover, signature help, navigation (Ctrl+click or Ctrl+B for the declaration), usages, rename with preview, code actions and refactoring. golangci-lint or staticcheck add lint findings.
5. **Run, test, debug.** Use Build, Run with stdin, the gutter ▶ next to `func main` and tests, the structured test runner with coverage, the Delve debugger (launch, attach or remote) and a real terminal. Makefile targets and Dockerfiles run for real too (see below). All active execution kinds expose Program input, including Rust `bin` and `example`. Click console output to focus the field and press Enter to send a line, including an empty line. Selecting text and clicking source links retain their original behavior.
6. **Commit and integrate.** The toolbar shows the Git branch and changes, and the gutter shows diffs against HEAD. Commit from Code Studio — the Commit Dialog can draft the message with AI from the changes you are committing — and stage or unstage single change blocks from the gutter popup (or single lines from *Stage single lines…* and the Git workbench rows). Git Studio follows the open project's repository for push, pull and merges. *Tools → Project Services* opens Docker Lab, Database Studio or Broker Studio for the services detected in the project manifests (`go.mod`, Python manifests) and for the databases declared in Spring's `spring.datasource.*` configuration. HTTP handlers get an *Open in API Workspace* CodeLens that shows the matching request beside the code. Package-level functions, methods, types, constants and variables show **Code Vision** above the declaration: the usage count from gopls (click it to list the usages) and the git author of the latest change, with `*` for uncommitted lines. The author is hidden while the buffer has unsaved changes, because blame describes the file on disk. Code Vision is small and neutral; turn it off in *Settings → Editor → Code Vision*.

*View → Maximize Editor* (Ctrl+Shift+F12, or a double-click on an editor tab) closes Project, Structure and the bottom tool window so the code takes all the space; press it again to bring them back exactly as they were. Every pane also closes on its own with its — button or its shortcut (Project Alt+1, Structure Alt+7, bottom tool window Alt+4).

**Monaco loads with the first open file.** Opening a project with no file open does not load the editor bundle (~2.7 MB). Editor-feature modules read Monaco from `lib/monacoRef.ts`, never from `lib/monacoSetup.ts`, `monaco-editor` or `@monaco-editor/react`; components that render an editor or diff editor are `lazy` and mounted only when shown. Model keys use Monaco's own URI module (`monaco-editor/base/common/uri.js`), so they keep the `file:///c%3A/...#session%3D…` encoding. `lib/monacoRef.test.ts` fails if one of these modules imports or touches Monaco at load time.

The code editor enables Monaco's inertial and smooth scrolling for touchpads and
compatible continuous-scroll mouse input. Device classification stays with Monaco;
ordinary stepped wheels are not forced into touchpad inertia. The system's
**Reduce motion** preference disables these animations, including changes while
the editor is open. The caret also moves and blinks smoothly; Reduce motion
turns off its movement animation and keeps it solid. Main, split and detached
editors use the same behavior.

Font families, sizes, weights and ligatures stay unchanged. The code editor
avoids forced text compositing layers and refreshes Monaco's cached glyph
measurements after local fonts load. Global font smoothing follows the platform
instead of forcing grayscale. Rendering can still differ between WebKitGTK and
Chromium; compare on the same monitor and display scale.

The status bar starts with the file name (full path in its tooltip; click to open file symbols) and enclosing symbols (click to jump to siblings). Document controls convert LF/CRLF with undo support and select the editor language mode. Text files are read and saved as UTF-8 only; no encoding conversion is offered. Line:column and the Go SDK remain visible. Save and Maximize editor sit at the right of the tab row. Double-click an italic preview tab to keep it open; double-click a regular tab to maximize the editor. The close button is visible on the active tab and on hover. The top-right corner shows problems for the open file, above the first code line: a green check when clean, otherwise counts and arrows for the previous and next problem (Shift+F8 / F8).

The main menu uses a compact first column, aligned command icons and visible reasons for disabled items. The project header keeps its actions inside narrow panes; at 220 px the New menu contains file/folder creation. Git markers use a fixed column (`M`, `A`, `?`, `D`, `!`, `I`), with their meaning in tooltips. Language contributions provide source/manifest icons, including Cargo manifests and lockfiles. Run shows running/starting/retry states beside the active configuration; Stop remains a separate action.

The chrome follows the compact reference layout: anthracite surfaces in the dark theme, small corner radii, project and branch centered in the top bar, and an icon for Search Everywhere. The Files header also links to Find in Files, Project Git and Recent Locations (History); narrow panes show action icons with accessible names. The `+` opens resource creation; root actions appear on hover or keyboard focus. The editor's default size is 14 px; saved font preferences take precedence.

Document controls target the displayed file and session even when a secondary split owns keyboard focus. LF/CRLF conversion preserves undo history; Go to line and file-symbol navigation target the mounted editor for that document.

The selected editor language remains in effect for the open tab after saving, including changes made while a save is pending. This does not change the persisted document format.

*View → Maximize Code Studio* (Ctrl+Shift+F11, or the ⤢ button at the right of the toolbar) hides adOmnia's rail, the Code Studio header and adOmnia's status bar, so the IDE fills the window. Press it again to restore them; leaving Code Studio restores them too.

The project menu in the toolbar lists the open projects and, below them, the recent projects that are not open, so you can reopen one with a click (*File → Open Recent* shows the same list).

Several projects can stay open at the same time, isolated from each other, grouped into Code Studio workspaces that are separate from adOmnia's API workspaces. A project can also move into its own window (*File → Open Project in New Window*).

## Editor

Project rules in the workspace root (`.rules`, `AGENTS.md`, `CLAUDE.md`,
`.cursorrules`) are attached automatically when sending Copilot, milk or Claude
chat messages, including drafts opened by AI actions. The **Project rules**
control disables attachment for that chat; message context chips name the files
actually loaded and mark individually truncated files. Files are read again on
each send, limited to 8 KiB per file, filtered by the project AI policy and
`.adomnia/aiignore`, then passed through the existing secret redactor. Linked,
binary and unreadable files are skipped; parent folders and referenced files
are not followed. Slash commands are unchanged. Existing layouts default the
additive `includeRules` view flag to true; no workspace/storage migration is needed.
Direct AI gateway actions are separate from these agent chat transports.

Language-server document updates use incremental UTF-16 ranges when negotiated;
full-sync servers retain full-buffer updates. Complete buffers remain available
for restart replay. New completion/hover and other replaceable read queries cancel
older queries for the same document and method; synchronized buffer changes and
document closure invalidate these reads. Rename, formatting and commands remain
explicit operations. Sessions keep separate server connections and unsaved
overlays, including when they open the same workspace root.

- **View:** Sticky Scopes (on by default), Font Ligatures, Preview Tab, Zoom (Ctrl+= / Ctrl+- / Ctrl+0, including the `+` key of Italian layouts and the numeric keypad) and Zen Mode (Alt+Shift+Z: only the code; leaving it restores the panes as they were).
- **Preview Tab** (off by default): a single click in Project opens the file in an italic tab that the next click replaces. Editing it or double-clicking the file keeps it open.
- **Code → Type Hints:** the inferred types of `:=` and `range`, composite literal types and constant values, on top of parameter hints.
- **File → Save Files on Focus Change:** saves modified files when adOmnia goes to the background or you switch file, never while you type.
- **Auto save** (*File → Settings… → Save actions*, off by default): saves every modified file after a pause in typing (1, 2, 5 or 10 seconds), like `files.autoSave: afterDelay`. The timer restarts at every keystroke, so nothing is written while you type; format-on-save, imports and the other save actions still apply, and a save already in flight is never overlapped. The delay is a global preference (`adomnia.codestudio.lsp.v1`, `autoSaveDelayMs`); it is independent of *Save Files on Focus Change*, and both can be on.
- **File → Trim Trailing Whitespace on Save** and **`.editorconfig`:** the project-root `.editorconfig` sets indentation, trailing whitespace and the final newline for non-Go files; Go, assembly and Makefiles keep tabs. Only the changed characters are edited, so the cursor stays and Ctrl+Z undoes it.
- **Navigate:** Test (Alt+Shift+T) jumps between a file and its `_test.go` and between a function and its test, and offers to generate a missing test. Call Hierarchy (Ctrl+Alt+H) shows callers and callees, and Type Hierarchy shows supertypes and subtypes, as lazy trees with recursion marked. Recent Locations (Ctrl+Shift+E), Last Edit Location (Ctrl+Shift+Backspace) and Next/Previous Problem (F8 / Shift+F8) are also there.
- **Code → Generate… (Alt+Insert):** Constructor, Getters and Setters (only for unexported fields), Extract Interface (exported methods), Test (gopls writes a table-driven test), Benchmark and Fuzz Test (added to the `_test.go` file, created when missing; missing imports are added on save). The generated code is inserted after the struct or function, and the rest of the file is untouched. Ctrl+Z undoes it.
- **Code → Vulnerability Diagnostics** (off by default): after you confirm, gopls downloads the Go vulnerability database from vuln.go.dev and marks the `go.mod` requirements whose imported code has known vulnerabilities. Your source code is not sent.
- **Replace in Files:** *Replace All… (preview)* in Find in Files opens every change in the change preview, applied all or nothing and undoable. With regular expressions, `$1`, `$2`… insert the captured groups.
- **Find in Files runs on ripgrep.** The engine is `rg` when the app ships or finds it (release packages bundle a pinned 14.1.1 with its license files; `ADOMNIA_RG` overrides the path), with the built-in Go engine as a fallback so search always works. A build without the bundled binary can install it from *Code Studio → Installer → Go tools → ripgrep* (same pinned release, SHA-256 verified, into the managed tools folder). Typing starts the search 200 ms after the last keystroke, the previous job is cancelled on every change, and results stream into the panel as `search.matches` events instead of waiting for the scan to end. The list is virtualized: only the rows in the viewport are rendered, so a search with thousands of hits scrolls without freezing. Exit code 1 from `rg` is "no matches" (not an error); exit code 2 is reported as a real search error. `.git`, `vendor`, `node_modules` and build output stay excluded, and `.gitignore` is honoured even outside a Git checkout.

## Start workspace

*Run → Start Workspace* brings the local environment up in order. The first time, it detects what the project needs and saves a shared **Start workspace** compound:

1. **Containers**: every Compose file of the project starts attached (`docker compose up`, logs in the Run console).
2. **Ready check**: adOmnia polls `docker compose ps` until every container runs (and is *healthy* when it has a healthcheck) or finished with exit code 0. An unhealthy or crashed container, or 3 minutes without being ready, stops here with the container's name.
3. **Tasks**, one after the other: database migrations, then seed data. Detected from `package main` folders named like `cmd/migrate` or `cmd/seed` (run with `go run`; they are no longer started as services) and from Makefile targets such as `migrate`, `db-migrate` or `seed`. Folders of golang-migrate (`*.up.sql`) or goose (`-- +goose Up`) migrations are reported but not wired, because they need your tool and DSN: add them as a Command task.
4. **Services**: the Go `main` packages, with restart on save.

A failed task keeps the services stopped. Every stage writes a line in the console of the run you are looking at. Any compound can use the same order: its *Tasks after the containers are ready* list is in the run configuration editor. Without Compose members or tasks, a compound still starts everything at once.

**Ordering by port.** In any compound the members start in the order of its list. A member with a *Port* holds back the ones after it until that port accepts connections (up to 90 seconds; it gives up early if the process stops), so a frontend listed after its backend starts when the backend answers. Members without a *Port* start immediately.

**Monorepos.** Run configurations are grouped by build unit (`orders · Go`, `billing · Java`). A language server of a language whose units all live in subfolders receives those folders as its workspace folders, so a monorepo without `go.work` works without opening each module separately.

**Scripts and SQL.** Shell scripts at the project root or in `scripts/` (`.sh`, `.ps1`, `.bat`, `.cmd`) are offered as *Detected* Shell Commands when their interpreter is installed. In a `.sql` file, *Run SQL in Database* (Ctrl/Cmd+Enter) sends the selection, or the statement under the caret, to a new query tab of the Database module; you run it with the connection you pick. **Restart on save** skips commands that reload by themselves (Vite, air, nodemon, `npm run dev`…) and files in generated folders (`node_modules`, `target`, `build`, `dist`, `.git`).

Before anything starts, adOmnia compares the ports the workspace binds (Compose `ports:`, a run configuration's *Port*, `docker run -p`) with the sockets already listening on the machine. A port held by another process is listed with its process and PID: *Start anyway* or *Cancel* and free it. Ports that Docker already publishes for the project's own Compose stack are not reported.

While the services run, a **Workspace** bar under the toolbar lists them with the port each one opened. *Open API* adds a `<service> API` collection to the API Workspace with one request per detected route; the requests use `{{service:NAME}}`, so they always reach the running service. *Open logs* streams every running service into the Log Inspector. Both are also in the Run menu.

*Snapshot* (also *Run → Runtime Snapshots…*) saves what a running service looks like now: goroutines and heap in use by function, read from its `/debug/pprof` (the service must `import _ "net/http/pprof"`; otherwise those two parts are skipped with a note), plus what adOmnia observed — recent requests with status and duration, broker messages, SQL with duration, logs, error lines and traces. Snapshots are JSON files in `.adomnia/snapshots` (commit them to share). *Compare* two of them — for example before and after a load test — to see the totals that moved, the functions holding more goroutines or heap, and the error lines that are new.

*Run → Analyze Startup…* measures how a service starts. It builds the main package, starts it with the same environment as a run plus `GODEBUG=inittrace=1`, and records: every output line with its time, the gaps between events (slow configuration loading or dependency setup show up as long gaps before the next line), the first connection to each database or broker (recognized by port: PostgreSQL, MySQL, Redis, MongoDB, Kafka, NATS, RabbitMQ…), the moment it listens and the moment it is ready (port open, or the health path you give answers below 500). The slowest `init` functions of the packages are listed with their time and allocations. Connections and ports are sampled from the sockets every 100 ms (on Windows `netstat` can add about half a second); log lines carry exact times. The process is stopped as soon as it is ready.

*Analyze shutdown*, in the same drawer, starts the service, waits until it is ready, sends it an interrupt (SIGINT; on Windows a CTRL_BREAK to its process group, sent by a tiny helper adOmnia builds once with your Go toolchain and keeps in its cache) and watches it stop for the grace period you set: whether it logged the cancellation, when it stopped listening, when each database or broker connection closed, and when it exited. A process still running at the end is killed and described: the connections it leaves open and, if it imports `net/http/pprof`, the goroutines that keep it alive.

*Run → Clean Workspace…* undoes it: it stops every run of the project and runs `docker compose down --remove-orphans` on each detected Compose file. A second dialog asks whether to delete the volumes too (local database and broker data); *Keep data* leaves them.

## adOmnia environments in runs

Every Run, Build, Test and configured run receives the variables of the active
adOmnia environment (the one chosen in the API Workspace header or in the
environment manager) as process environment. A run configuration's own
Environment entries take precedence and may reference them as `{{NAME}}`, e.g.
`DSN={{DB_URL}}?sslmode=disable`. Names that are not valid environment names
(spaces, dashes) are skipped. `vault:` values are decrypted only while the Vault
is unlocked; otherwise they are not passed. Switching environment applies to the
next run, not to processes already running.

## Security and project authorization

- **Opening is not trusting.** An opened project reads and saves files only. Every action that starts a process requires *Trust*: gopls, linters, build, run, tests, debugging, the terminal, Go Tools, dependency changes and tool installation. Revoking trust stops the project's processes and gopls.
- **Nothing runs implicitly.** Opening a project or restoring a session never runs code. Recovered unsaved buffers are offered, never applied silently.
- **Files stay inside the project.** Paths are confined to the project root, including after resolving symlinks. Run targets and Go Tools arguments that look like flags (for example `-toolexec=…`) are rejected.
- **Secrets are not persisted.** Run configurations store the names of secret environment variables but never their values, which you enter when you start the run. Local history never records `.env` files, keys or certificates.
- **Network access only on request.** Code Studio contacts the network only when you install an SDK or tool, or when your own commands do (for example `go get`). SDK downloads come from the official Go catalog and are verified with SHA-256.
- **Fix with AI sends code only when you click.** It sends the file with the problem and, for `undefined: pkg.Name` errors, the non-test files of that local package, to the AI provider configured in *Settings → AI*. A local provider such as Ollama keeps everything on the machine. The answer may change only the files that were sent and always opens in a preview before anything is applied.
- **AI actions only prepare a prompt.** *AI: Explain Code*, *Generate Tests* and the other editor AI actions collect the selection or enclosing declaration, the file's problems, gopls references, the uncommitted Git diff, failing tests and coverage. They put the result in the milk or Copilot chat box: nothing is sent until you press Enter. Secrets are redacted first. Files excluded by `.adomnia/aiignore`, or by a project AI policy that is `off` or `local-only`, are refused.
- **The Inline Assistant writes only what you accept.** *AI: Inline Assistant…* (Ctrl+Enter on a selection) asks for an instruction and sends the selected code, its surrounding context and that instruction to the AI provider configured in *Settings → AI* when you press Enter. The answer is never applied automatically: it opens as an inline diff in the editor where you accept or reject every change block, or all of them at once. Accepted changes are unsaved, undoable editor edits. Secrets are redacted before sending, `.adomnia/aiignore` and the project AI policy are enforced like the other AI features, and a reply that is prose instead of code is refused rather than used to replace code.
- **Commit messages are drafted, never sent behind your back.** *Draft message with AI* in the Commit Dialog (Ctrl+K) sends the diff and the changed symbols of the ticked files to the AI provider configured in *Settings → AI* when you click. The draft fills the message box and is yours to edit before committing. Secrets in the diff are redacted and stay redacted in the draft (a commit message must not put them back into Git history), files excluded by `.adomnia/aiignore` are listed without their content, and the project AI policy is enforced like the other AI features.
- **Makefiles and Dockerfiles are project code.** They run only in a trusted project. Arguments go to `make` and `docker` as a list, never through a shell. Make accepts targets and `VAR=value`, not flags (use `MAKEFLAGS`). Docker stages, tags and ports are validated. The Dockerfile, the build context and every volume must stay inside the project, so the Docker socket or arbitrary host folders cannot be mounted. Secret build args and secret container variables reach `docker` only through the process environment (`--build-arg NAME`, `-e NAME`), so their values never appear in the command line, the Run console or the saved state.
- **One window edits a project.** When a project moves to a separate window, the main window cannot edit or close it until it moves back. Closing a window with unsaved files asks first.

## Debugger workspace (2026-10-17)

Opening Debug uses the central IDE surface: the existing source editor remains in the center with its execution-line, breakpoint and inline-value decorations. Goroutines and the selected call stack share the left pane; Variables and Watch occupy the right pane. Previous project/assistant/run placements return when the debug view closes. Console, Breakpoints, Memory and Disassembly share a collapsible lower dock, resizable with mouse or keyboard. Memory/disassembly are mounted on demand. Goroutine origin/context and deferred calls are behind the selected goroutine's details control.

The toolbar reads shortcuts from the active keymap, with Restart Debugging available as Ctrl+Alt+F5 by default. Session state is labelled separately from goroutine runtime states captured at the pause. Loaded locals, nested values and watches highlight changes against earlier observations in the same thread/frame; first observations and unloaded values are not changes. Highlights reset per backend pause independently of asynchronous goroutine refresh. Values remain read-only: the current adapter binding does not expose variable mutation.

Automated coverage includes 43 focused debug decoration/value/keymap/localization tests. TypeScript and the frontend build passed before concurrent response-memory edits; the subsequent integration typecheck reported errors in `stores/tabs.ts` outside this debugger change. The startup graph check passes with no deferred modules on the entry graph. Native Wails verification remains pending for resize/collapse, stepping with inline values, split/editor restoration and concurrent goroutine-state presentation.

## Optional external tools

Code Studio works without any of these installed. Each feature says clearly what it needs, and offers to install it after you confirm.

| Tool | Used for | How Code Studio gets it |
| --- | --- | --- |
| **Go SDK** | Build, run, test, `go mod`, and running the tools below | Detected on `PATH`, or installed from *Go → Go SDKs & Toolchains…* (official releases, checksum-verified). Stored per user in the adOmnia data folder and selectable per project with `GOTOOLCHAIN=local`; the system `PATH` is never changed. |
| **gopls** | Language intelligence, refactoring, navigation | *Go → Install gopls…* runs `go install golang.org/x/tools/gopls@latest` with the project SDK. |
| **golangci-lint** or **staticcheck** | Lint findings, lint on save | *Go → Install golangci-lint…* or *Install staticcheck…* runs `go install` for `golangci-lint/v2` or `staticcheck` at `@latest`. The project's own `.golangci.yml` is respected. |
| **Delve** | Debugger (launch, attach, remote) | *Go → Install Delve (debugger)…* runs `go install github.com/go-delve/delve/cmd/dlv@latest`. |
| **Git** | VCS in the editor | Uses the Git already installed for Git Studio. |
| **make** | Makefile targets | Found as `make`, `gmake` or `mingw32-make` on `PATH`, or in the GnuWin32 folder, or set in *Go → Tool Paths*. On Windows: `winget install ezwinports.make`, `choco install make` or `scoop install make`. |
| **Docker** | Dockerfile build and run | Docker Desktop or Docker Engine with `docker` on `PATH`. Code Studio checks that the daemon answers before starting and says so when it does not. |

gopls starts with `GO_TELEMETRY_CHILD=2`, so Go's telemetry library starts no `** telemetry **` process and collects nothing for it; your global `go telemetry` mode is left untouched. It also starts with `GOMEMLIMIT=768MiB`, a soft garbage-collector budget rather than a cap on resident process memory. Values you set yourself in the environment win. The first hover or Ctrl+hover after opening a project waits for gopls to load the module and its dependencies; the status bar shows its progress. On Windows, excluding `%LOCALAPPDATA%\go-build` and `go env GOMODCACHE` from Defender speeds this up.

**Hover detail.** *Hover detail* in settings chooses how much gopls returns for a symbol without opening it: *Synopsis* (the signature and the first paragraph of the doc comment, the default), *Full documentation* (the entire doc comment of the symbol and of the dependencies it references) or *Signature only*. The full kind is what makes browsing a package you never loaded yet expensive, because documentation is resolved for the whole referenced set. The choice is sent to gopls and restarts the server like the other language-server settings; it is never lowered behind your back, and a value imported from a settings file that gopls does not know falls back to synopsis.

**Installer.** *Tools → Installer…* lists every download adOmnia can ask for in one dialog, grouped by purpose: language servers (gopls, web, Eclipse JDT LS), linters (golangci-lint, staticcheck), Run & Debug (Delve), security (govulncheck, Strix) and Go tools (goimports, mockgen, stringer). Each row shows installed (with its path) or missing; tick what you want, or *Select all missing*, and *Install selected* confirms the exact commands once. Output goes to the Run console and a status-bar task, like every other tool install. The catalog is `codeStudioInstallerTools.ts`: a new tool is one entry there.

**Low-Resource Mode, per service.** The Resource panel lets you choose what Low-Resource Mode pauses: AI assistants, optional analyses (staticcheck / vulncheck), completion, navigation, hover documentation. The default is the previous behaviour (AI + analyses). Changing the choice while the mode is on re-applies it; the choice is stored in `adomnia.codeStudio.lowResources.services.v1`.

Managed tools are installed into `<data>/goide/tools/bin`. A tool on `PATH`, or a path set in *Go → Tool Paths (gopls, linter, dlv)…*, is used instead when present.

Language-server shutdown bounds protocol writes and the final wait for process exit. On Windows, tree termination has a five-second timeout (plus at most one second to drain output); if it fails, Code Studio logs the error and attempts to kill the direct child. An unconfirmed exit is reported as an error and stays in the managed-child registry until the process watcher confirms exit. Automated regressions cover failed tree termination, missing exit confirmation and an unread protocol pipe; native Wails shutdown acceptance remains a separate manual check.

**Supported versions.** The Go SDK runs the project, so any release the project's `go.mod` accepts works. gopls, the linters and Delve are built with the project SDK and follow their upstream support policy, which usually covers the two most recent Go releases. If the SDK is too old for the installed Delve, Code Studio says so and suggests selecting a newer SDK or a compatible `dlv`. The opposite also happens: tools built with an older Go cannot read packages of a newer one. After moving to Go 1.27, reinstall golangci-lint, staticcheck, gopls and Delve with `go install <tool>@latest`: golangci-lint 2.5.0 built with Go 1.25, for example, fails with `export data version 5 is greater than maximum supported version 2`. Development and verification use Go 1.26.5, gopls v0.23.0 and Delve 1.27.2.

`<data>` is `%APPDATA%\adomnia` on Windows and `~/.config/adomnia` on macOS and Linux.

**Fast, cached SDK detection (VPN and proxy friendly).** Go is usable as soon as its binary is found and its version is read from the SDK's `VERSION` file — no process, no network. `go version` (only if `VERSION` is missing) and `go env` run outside the project folder, so a `go.mod` asking for a newer toolchain can never trigger a download through a slow GOPROXY; `go env` runs in the background and a timeout keeps the SDK valid with the last known values. The last detection is saved: on the next start the same binary (same size and date) is loaded from the saved config in a few milliseconds and only re-validated in the background. *Go → Toolchains* shows each phase's time (also written to adOmnia's log as `goide.toolchain`). Processes started by Code Studio inherit `GOPROXY`, `GOPRIVATE`, `GONOPROXY`, `GONOSUMDB`, `HTTP(S)_PROXY` and `NO_PROXY` unchanged and run with `GOTOOLCHAIN=local` unless you chose a `GOTOOLCHAIN` yourself (environment, project variables or `go env -w`): Code Studio never downloads a Go toolchain on its own. Installing a tool (golangci-lint, staticcheck, gopls, dlv…) pins the newest version compatible with the selected SDK, or explains which Go it needs.

**More Go tools.** *Go → Toolchains* also lists **govulncheck**, **goimports**, **mockgen** and **stringer**, plus any tool you add (binary name and, optionally, a `module@version` to install it). Each is found in adOmnia's tools folder, `GOBIN`, `GOPATH/bin` or the `PATH`; **Install…** runs `go install` with the project SDK after confirmation, **Run…** runs it with your arguments in a project folder (no shell), with the output in the Run console. Running needs a trusted project.

**Dependency graph.** *Tools → Dependency Graph…* reads `go list -m -json all`, `go mod graph` and `go list -deps` offline: direct → transitive tree, duplicate versions with who requires each and the shortest chain from your module, license (from the module's LICENSE file), estimated weight on disk, package count, and **unused** / **indirect** badges. *Check updates* (`go list -m -u`) and *Scan vulnerabilities* (`govulncheck`) contact the network and run only when clicked. Needs a trusted project.

## Editor-only languages

These languages get the editor and, when their language server is on PATH, completion, diagnostics, hover, navigation, rename, semantic colours and inlay hints:

| Language | Server (first found wins) |
|---|---|
| C/C++, Objective-C | `clangd` |
| C#, F# | `csharp-ls`, `fsautocomplete` |
| PHP | `intelephense`, `phpactor` |
| Ruby | `ruby-lsp`, `solargraph` |
| Kotlin | `kotlin-lsp`, `kotlin-language-server` |
| Swift, Dart, Scala, Elixir | `sourcekit-lsp`, `dart language-server`, `metals`, `elixir-ls` |
| Haskell, Zig | `haskell-language-server-wrapper`, `zls` (no built-in grammar: colours come from the server) |
| Lua, Perl, R, Julia, Clojure | `lua-language-server`, `perlnavigator`, R `languageserver`, `LanguageServer.jl`, `clojure-lsp` |
| Shell, XML/WSDL/XSD, Dockerfile, Terraform, GraphQL | `bash-language-server`, `lemminx`, `docker-langserver`, `terraform-ls`, `graphql-lsp` |
| YAML, TOML, Markdown, SQL | `yaml-language-server`, `taplo lsp stdio`, `marksman`, `sqls` |
| Nix, LaTeX, OCaml, Erlang | `nil` (fallback `nixd`), `texlab`, `ocamllsp`, `elp` |
| Groovy, CMake, Vue, Svelte | `groovy-language-server`, `neocmakelsp` (fallback `cmake-language-server`), `vue-language-server`, `svelteserver` |

When one is missing, the editor notice says how to install it, and *Dismiss* hides it for the session. The npm-distributed servers (`bash-language-server`, `intelephense`, `docker-langserver`, `graphql-lsp`, `perlnavigator`, `yaml-language-server`, `@taplo/cli`, `vue-language-server`, `svelteserver`) also get *Install…*: after confirmation, adOmnia runs `npm install` with a pinned version into its own tools folder (the one the web language servers use), never into the project, and the server starts by itself. These servers also get *Install…* from a pinned GitHub release whose SHA-256 is checked before anything is extracted into the tools folder: `clangd` (C, C++, Objective-C), LuaLS, `clojure-lsp`, LemMinX (XML), PowerShell Editor Services, `marksman`, `texlab`, `neocmakelsp` and `buf`. `csharp-ls` and `fsautocomplete` are installed with `dotnet tool install --tool-path` at a pinned version into the same folder, never into your global .NET tools. A copy already on PATH keeps working. Every installable server is also listed under *Tools → Installer → Language servers*. The rest come from their ecosystem's installer (gem, ghcup, opam, Coursier, R, Julia, Nix) or need a toolchain-matched build (`zls`, `elp`), and adOmnia only shows the command.

**Run and Debug of native programs.** C/C++, Objective-C, Zig and Swift have an *Executable* run configuration: pick the built program inside the project, and put the build (`make`, `cmake --build build`, `zig build`, `swift build`) in *Before launch*, so adOmnia never guesses a build system. Debug (Shift+F9) starts that executable under CodeLLDB, the same adapter Rust uses: install it with *Rust > Install CodeLLDB (debugger)…* or the CodeLLDB VS Code extension. Without CodeLLDB, LLVM's `lldb-dap` on PATH is used (it ships with LLVM and Swift 6 toolchains). Breakpoints, stepping, variables and the disassembly work as for Rust; build with debug info (`-g`, `-O0`) to see sources and locals. For C/C++ (and the other native rows) *Tools → Install Native Debugger (C/C++, Swift, Zig)…* installs the pinned CodeLLDB from inside the editor, with the exact command in the confirmation and its output in the Run console; a CodeLLDB already on PATH or in the VS Code extensions is used as before.

**C/C++ Build & Run from main.** A C or C++ file with `main` gets a ▶ in the gutter: *Build & Run* compiles it (a C++ file also compiles the other C++ sources of its folder when only one of them defines `main`) and runs the program, with the file's folder as working directory. adOmnia picks `clang`/`gcc` (or `clang++`/`g++`) and `make` from PATH, writes the generated Makefile and the executable in the system temp folder (never in the project), and adds `-Wno-implicit-int` for C so old K&R-style `main()` files build like they did before C99.

**clangd without a compilation database.** adOmnia passes `--enable-config` and, for a project with no `compile_commands.json`/`compile_flags.txt`/`.clangd` whose C sources declare functions without a return type, a generated `compile_flags.txt` with `-Wno-implicit-int` in its own cache. Old C projects no longer show an error on every file, while projects with a real database are left untouched.

**Run of interpreted scripts.** PHP, Ruby, Lua, Dart, Elixir, Perl, R, Julia and PowerShell have a *Script* run configuration: pick a file inside the project and Play runs it with the interpreter on PATH (`php`, `ruby`, `lua`/`luajit`, `dart run`, `elixir`, `perl`, `Rscript`, `julia`, `pwsh` or Windows PowerShell with `-NoProfile -NonInteractive -File`). The execution policy is never changed for you. A new *Script* configuration starts from the file open in the editor when it is of that language. Debug (Shift+F9) works for PHP, through the PHP Debug adapter with Xdebug enabled, and for Dart, through `dart debug_adapter`; the other script languages run only. **PHP doesn't need a manual install:** *Tools → Install PHP Debug Adapter…* (also in the command palette) downloads the pinned vscode-php-debug VSIX, verifies its SHA-256, extracts it into adOmnia's tools folder and runs its `phpDebug.js` on Node; a `php-debug-adapter` already on PATH is still used when present. Lua, Perl, R and Julia stay Run-only deliberately: there is no maintained DAP adapter with a simple launch configuration (Lua debuggers are editor-specific or need a custom client, Perl has no standard DAP server, R's DAP support is experimental, Julia's Debugger.jl has no DAP front end), so the row does not advertise a Debug it cannot honour.

**Why the remaining declared languages have no Debug row.** The plan allows a language to advertise Debug only when its adapter has a simple launch configuration; otherwise the reason is documented here. **Ruby** (`rdbg --open`) is the debuggee and hosts its DAP server on a TCP socket, so it needs a debugpy-style flow rather than a stdio `debugger`; **Elixir** (`elixir-ls-debugger`) needs an ElixirLS install and a Mix project (`type: mix_task`), not a single-file launch; **Shell** (`bash-debug-adapter`) needs bashdb plus explicit script/argument paths, which are project-specific; **Kotlin** (`kotlin-debug-adapter`) needs `mainClass` and `projectRoot` and the JVM classpath, and the Java adapter already owns JVM debugging; **OCaml** (`ocamlearlybird`) debugs a compiled executable with debug info, and the row has no build/run to produce it; **PowerShell** exposes DAP on a separate PowerShell Editor Services endpoint, not on the stdio wrapper used for its language server. None of these is installed on this machine, so they stay Run/editor-only until the adapter is designed and verified with its runtime.

**Run of .NET projects.** C# and F# have a *Project* run configuration: `dotnet run` in the working directory, or `dotnet run --project <file>` when a project file is set; program arguments go after `--`. Debug (Shift+F9) runs `dotnet build -c Debug` on that project (or the only `.csproj`/`.fsproj` of the working directory), takes the assembly from MSBuild's `TargetPath` (with an older SDK, the newest `bin/Debug/<tfm>/<name>.dll`) and launches it under `netcoredbg --interpreter=vscode`, installed with *Tools → Install .NET Debugger (C#, F#)…* (the pinned netcoredbg 3.2.0-1092, SHA-256 verified, into the adOmnia tools folder; no build is published for Intel Macs) or found on PATH. A failed build shows its last lines.

**HTTP routes of the declared languages.** ASP.NET minimal APIs (`MapGet`, `MapGroup` prefixes) and attribute-routed controllers (`[Route]`, `[HttpGet]`, `[controller]`/`[action]`), Laravel (`Route::get`, `prefix(...)->group`, `resource`/`apiResource`, the implicit `/api` of `routes/api.php`), Symfony `#[Route]`, Rails `config/routes.rb` (`namespace`, `scope`, nested `resources`, `member`/`collection`), Sinatra, Phoenix routers (`scope`, `resources`, `live`) and Vapor (`grouped`, `group`) become Developer Context routes, so API Workspace, Mock, cURL, OpenAPI and Live Session show them like Go or Spring routes. The scan is static and line-based (nothing runs): routes built at runtime, custom macros or helpers are not seen, and nested resource parameters use the naive singular (`users` → `:user_id`).

**Tests.** C/C++ (`ctest --test-dir build`, after the build), C# and F# (`dotnet test`, TRX report), PHP (the project's `vendor/bin/phpunit`, else `phpunit` on PATH) and Swift (`swift test`) appear in *Run all tests* for each project unit. The runner writes a JUnit XML or TRX report into a temporary folder, read when it exits and then deleted, so the results land in the shared Test tree with pass, fail, skip, times and the failure message. A solution or parent project is run once, not again for the projects below it. Single-test rerun and failure locations are not available for these languages.

**Project units.** Only the languages listed here report project detection to the UI. A folder with a manifest is a project unit of its language: `CMakeLists.txt`/`meson.build`/`*.vcxproj` (C/C++, only the outermost CMake or Meson file counts), `*.sln`/`*.csproj`, `*.fsproj`, `composer.json`, `Gemfile`/`*.gemspec`, `*.rockspec`, `Package.swift`, `pubspec.yaml`, `build.sbt`, `mix.exs` (umbrella apps are one unit each), `*.cabal`/`stack.yaml`, `build.zig`, `cpanfile`/`Makefile.PL`, R `DESCRIPTION`, Julia `Project.toml`, `deps.edn`/`project.clj`, `dune-project`, `rebar.config`. Units come from the same single disk walk as the other languages.

**SQL and PowerShell.** `.sql` files use sql-language-server (one-click install into adOmnia's tools folder) or `sqls` on PATH. PowerShell Editor Services ships as a module folder: *Install…* downloads it and adOmnia starts `Start-EditorServices.ps1 -Stdio` with `pwsh`, or Windows PowerShell 5.1 when `pwsh` is missing. A `powershell-editor-services` wrapper script on PATH still works.

Every other declared language is editor-only. Each one is a row in `internal/languages/declared/table.go`, which also holds its interpreter, debugger and test command; the capabilities reported to the UI follow the row. A language that grows framework knowledge moves to its own adapter.

## Java and Spring in the same product

Java follows the same rules as Go: whatever works for a Go project works for a Spring one.

- **Run.** A `main` class runs with `java` directly when JDT LS is ready (classpath and JDK resolved by the server, the same as Debug; very long classpaths go through an argfile). Otherwise it falls back to Maven `exec:java` / the Gradle run task. The ▶ in the gutter appears on the classes JDT LS lists as launchable; without the server a source regex decides.
- **Build-tool debug.** Maven `spring-boot:run` preserves configured JVM options and disables DevTools restart during the debug session. On Windows, JVM options use a temporary Java argument file (JDK 9+) so they do not pass through the batch shell; it is removed when the build exits. Gradle accepts qualified tasks such as `:billing:run`, `:billing:test` and `:billing:bootRun`; it uses port 5005 and reports a busy port. Non-secret environment overrides are forwarded. Attach resolves the JDT project identity for expression evaluation; ambiguous multi-project roots must select a single module as working directory.
- **Ant (legacy projects).** A folder with a `build.xml` whose root is `<project>` and no `pom.xml` / `build.gradle` is an Ant unit, named after `<project name>`. Run proposes one configuration per public target (`ant -noinput <target>`): the default target first and marked *(default)*, the target `description` in the title, private targets (leading `-`) hidden, at most 40. `test`/`junit` targets go under Test, `run`/`start`/`deploy` under Run, the rest under Build. Ant is found on PATH (saved by name, so a configuration shared through Git works everywhere), then in `ANT_HOME/bin`; without it nothing is proposed. The project JDK applies as for Maven and Gradle. Run also proposes the `main` classes of the project (source folders from the Eclipse `.classpath`, else `src`, `JavaSource`, `source`); they run and debug with the classpath of the Java language server, as Ant has no model of it. **Tests of Ant and Eclipse projects** fill the shared Test tree (run all, a file, a method, rerun): with no build tool to run them, they run on the JUnit Platform Console Launcher 1.11.4 (JUnit 5, and JUnit 3/4 through its Vintage engine, which needs junit 4.12 or newer on the classpath) with the classpath and JDK the Java language server resolves after compiling the project; the launcher's JUnit XML reports are read when it exits. Install it once with *Java → Install JUnit Console Launcher (Ant, Eclipse)…*: the exact `curl` command from Maven Central is confirmed, runs in the Run console and writes into adOmnia's tools folder only. Coverage is not available for these runs.
- **Eclipse WTP projects (Kepler workspaces).** Open the workspace folder or one project: Eclipse Java projects (`.project` with the Java nature and a `.classpath`, not managed by Maven/Gradle) that use WTP containers are given to JDT LS through a shadow workspace in the tools folder (`jdtls-wtp/<project>`), like PDE bundles: one plain Java project per real project, source folders linked (never copied), the real metadata never read by JDT LS nor written. The containers JDT LS does not know are resolved: the server runtime (`org.eclipse.jst.server.core.container`) to the jars of `CATALINA_HOME/lib` (servlet, JSP, EL APIs), the Web App Libraries to `<web root>/WEB-INF/lib` (web root from `.settings/org.eclipse.wst.common.component`, else `WebContent`), the EAR/module container to project references (`dependent-module`), `lib` entries relative, workspace (`/Project/lib/a.jar`) or absolute, `var` entries from an environment variable of the same name; the JUnit container is kept. Compliance comes from `.settings/org.eclipse.jdt.core.prefs`, raised to 1.8. The Tomcat is found, in order, from `CATALINA_HOME`, the *Tomcat home* of a shared Tomcat run configuration (`.adomnia/run-configurations.json`), the Tomcat server runtime registered in the Eclipse workspace (`.metadata/.plugins/org.eclipse.core.runtime/.settings/org.eclipse.wst.server.core.prefs`, the workspace folder or up to three folders above the project), then `catalina` on the PATH; the Tomcat run configuration uses the same search when its *Tomcat home* is empty. Without any of them the servlet API stays missing. JDT LS compiles into the output folder the project's `.classpath` declares (for example `build/classes`, created if missing), as Eclipse did: the Tomcat run configuration publishes that folder with a reloadable context, so a saved change reaches the running application without an Ant build (Tomcat reloads the context; in Debug, hot code replace applies method-body changes at once). Classes are compiled at the shadow level (1.8 or the project's newer level), so the server's JVM must be Java 8 or newer. A changed `.classpath` needs a restart of the Java language server. The Tomcat run configuration publishes the same web root and adds the output folders of the project and of its dependent modules to `/WEB-INF/classes`.
- **Tomcat server (WAR projects).** A *Tomcat server* run configuration runs a web module on a local Apache Tomcat (7 or newer), the way an Eclipse WTP server does: the installation (*Tomcat home*, or `CATALINA_HOME`) is never modified; adOmnia writes a private `CATALINA_BASE` per module in its cache (`adomnia/tomcat/<hash>`), with the installation's `conf` copied, `server.xml` set to the chosen HTTP port (default 8080), the shutdown port disabled and the AJP connectors removed, so it never clashes with another Tomcat. The module is published **in place** with a reloadable context descriptor (`conf/Catalina/localhost/<context>.xml`): no copy, no WAR. The exploded WAR is the configured folder or, in order, `target/<finalName or artifactId-version>` (after `mvn package`), `WebContent` (Eclipse/Kepler), `WebRoot`, `web`, `src/main/webapp`; a source webapp without `WEB-INF/classes` gets `target/classes`, `build/classes` or `bin` mounted as `/WEB-INF/classes` (`VirtualWebappLoader` on Tomcat 7, `PreResources` from Tomcat 8). The context path is the configured one, or the WAR name (Maven `finalName`/`artifactId`, else the folder); `/` is ROOT. The console shows the application URL. **Debug** starts `catalina jpda run` with JDWP on a free local port (`JPDA_SUSPEND=y`, so startup code stops on breakpoints too) and attaches the Java debugger. Run suggests the configuration for web modules (Maven `packaging war`, or a `WEB-INF` in one of the folders above) when `CATALINA_HOME` is set. Not handled: building the module first (run `mvn package` or the Ant target), several modules on one Tomcat, hot code replace beyond the JVM's own, TomEE/WebLogic/WebSphere.
- **WildFly server (WAR projects).** A *WildFly server* run configuration runs a web module on a local WildFly or JBoss EAP 7+ the same way: the installation (*WildFly home*, else `JBOSS_HOME`, the WildFly/JBoss runtime of the Eclipse workspace, or `standalone` on the PATH) is never modified; adOmnia writes a private server base directory (`adomnia/wildfly/<hash>`, passed as `jboss.server.base.dir`) with the installation's configuration files and, in the chosen configuration (`standalone.xml` by default, `standalone-full.xml` for JMS and the full profile), the module as an unmanaged `fs-exploded` deployment: WildFly serves the folder in place. The HTTP port goes in `jboss.http.port` (default 8080); the context path is the configured one, else `WEB-INF/jboss-web.xml`'s `context-root`, else the WAR name (`/` = ROOT). WildFly needs a complete exploded WAR (`target/<war>` after `mvn package`, or a web root with `WEB-INF/classes`): a source webapp without its classes is refused with that reason (Tomcat can run it). VM options go in `JAVA_OPTS` and, as in WildFly itself, replace the defaults of `standalone.conf`. **Debug** starts `standalone --debug` on a free local port and attaches the Java debugger. A configuration that already lists `<deployments>` is refused.
- **Tests.** The Tests panel shows passed/failed/skipped counters on each class. *Rerun failed* reruns only the failed methods of a class (several at once).
- **API.** Spring MVC endpoints (`@RestController`, `@RequestMapping`, `@GetMapping`…) are routes of the Developer Context, so the same actions as Go routes are available above the handler: *Open in API client* (`⇄`), *Run*, *Last response*, *History*, *Mock*, *Copy cURL*, *OpenAPI*. *Open API* in the endpoint list creates the `<service> API` collection linked to the running service.
- **Apache Camel.** *Java → Camel Routes…* lists the routes of Java, YAML and XML DSL, read statically (no build, no run, untrusted projects included), with runtime (Spring Boot, Quarkus, Main) and Camel version per module. The selected route shows its flow (`from`, EIP steps indented by branch, endpoints), who calls it and which route each `direct:`/`seda:`/`vm:` step reaches; every node opens its line. Diagnostics: an explicit route ID repeated in a module, a `direct:` endpoint with more than one consumer, a `direct:`/`seda:` endpoint that no route in the module consumes. Route identity is per module, so two modules can reuse an ID. Runtime-built destinations (`toD`, `recipientList`, string concatenations, `{{placeholders}}`) are marked *dynamic* and never resolved by guessing; string constants of the same file (`static final String`) are resolved. REST DSL (`rest().get()…`, YAML `- rest:`, XML `<rest>`) and HTTP consumers (`platform-http:`, `rest:<verb>:<path>`, `servlet:`, `undertow:`, `jetty:`, `netty-http:`; `httpMethodRestrict` gives the method) are Developer Context routes, and `kafka:`/`jms:`/`activemq:`/`amqp:`/`rabbitmq:`/`nats:` endpoints are topics (`consumer: true` for `from`), so the API, Mock, cURL, OpenAPI, Live Session and Broker actions work like for Spring. XML DSL is read from files with `.camel.` in the name, `camel-context*.xml` or a `camel/` folder. Not yet: Camel language server, catalog, route debugger, visual editing (see `mds/APACHE-CAMEL.md`).
- **Servlets and web.xml (WAR projects).** A servlet (a class extending `HttpServlet`, annotated `@WebServlet`, or overriding `doGet`/`doPost`/… with a servlet request, `javax` or `jakarta`) is a route as soon as it has a URL: from `@WebServlet(urlPatterns…)` or from a `<servlet-mapping>` in `WEB-INF/web.xml` / `web-fragment.xml`, wherever the descriptor sits (`src/main/webapp`, Kepler's `WebContent`). One route per overridden method (`service()` or no override → `ANY`), opening that method in the `.java` file; the same actions as Spring routes apply (API client, Mock, cURL, OpenAPI). URL patterns become route paths: `/orders/*` → `/orders/**`, the default servlet `/` → `/**`, an extension mapping `*.do` → `/{action}.do`. A servlet whose class is not in the project (a jar, a `<jsp-file>`) is still a route and opens web.xml at the mapping. Framework dispatchers (Spring `DispatcherServlet`, Jersey, CXF, Faces…) are not endpoints and are skipped: their controllers are. The WAR context root (`/<war-name>` on Tomcat) is not added: put it in the base URL of the environment.
- **JAX-WS and EJB.** A `@WebService` / `@WebServiceProvider` implementation (plain class or `@Stateless` EJB, `javax` or `jakarta`, the annotation qualified or imported) becomes a `POST` route with `soapService`, `soapOperations` (the `@WebMethod` operations with their `operationName`, `exclude = true` skipped; every method when none is annotated) and `text/xml` as content type. The URL comes from `sun-jaxws.xml` (`url-pattern`, JAX-WS RI/Metro) or a CXF `<jaxws:endpoint address>` (any `*cxf*.xml`); otherwise `/<serviceName>`, the Java EE default (inferred). The WSDL is found by `wsdlLocation`, else by a WSDL that declares the same `<service>`: the route gets *Open in SOAP Studio* with that WSDL, and the WSDL contract gets *Go to implementation*, which opens the class. Service endpoint interfaces are not routes (the implementation answers). `@MessageDriven` beans make their JMS destination (`destination`/`destinationLookup` activation property or `mappedName`) a topic entity with `broker: jms`, `destinationType` queue/topic and the bean as declaration. In the Java index `@Stateless`/`@Stateful` are services, `@MessageDriven` a component and `@EJB` an injection point, like Spring beans.
- **JPA, JSP and EAR.** A `persistence.xml` unit with a JDBC URL (`javax`/`jakarta.persistence.jdbc.url`, Hibernate, EclipseLink, OpenJPA) is a datasource (PostgreSQL, MySQL/MariaDB, Oracle thin, SQL Server…; user, never the password; a `jta-data-source` is a JNDI name the server owns and is not shown); *Connect* opens Database Studio for every non-broker type. An `@Entity` class is a table entity (`@Table(schema, name)`, else `@Entity(name)`, else the class name) opened at the class. A JSP (`.jsp`, `.jspx`) under a webapp folder (`WebContent`, `WebRoot`, `web`, `src/main/webapp`) is a `GET` route at its path; pages under `WEB-INF` are not public and are skipped. JSP and tag files open with HTML highlighting. An EAR's `META-INF/application.xml` gives each web module its `context-root`: the routes of the module whose folder is the WAR name (`billing.war`, `billing-1.0.war` → `billing/`) get that prefix, servlets, SOAP endpoints and pages alike. Not handled: JSP language intelligence (EL, taglibs, scriptlet Java), JPA queries and relations, EAR packaging and deployment.
- **pom.xml / build.gradle.** Dependencies without a `<version>` show the version inherited from a parent or imported BOM (read offline from the local Maven repository); it is updated where it is defined. *Scan vulnerabilities* works on Gradle scripts too (static read: only dependencies with a written version, no transitive ones).
- **External Libraries (Maven / Gradle).** Under the project, a second *External Libraries · Maven/Gradle* node lists every library the build resolves, transitive ones included (declared first, transitive dimmed), with scope and version. **Maven:** the list follows every module of the reactor (`<modules>`), skips the modules of the project itself and reads only the poms and the local Maven repository (`maven.repo.local` respected): no process, no network, no trust needed. **Gradle:** a read-only task injected with an init script resolves `compileClasspath`, `runtimeClasspath`, `testCompileClasspath`, `testRuntimeClasspath` and the annotation-processor configurations across the build; it runs Gradle only for trusted projects (the same trust as run/test/debug) and falls back to the versions written in `build.gradle(.kts)` when the build cannot run, with a warning. Jars and sources are read from the Gradle cache (`GRADLE_USER_HOME` respected), falling back to the local Maven repository for `mavenLocal`. Expanding a library browses its sources: the `-sources.jar` is extracted once, text files only, into a read-only cache, and files open like the Go module cache. A library without sources offers *Download sources*, which runs `mvn dependency:get -Dartifact=g:a:v:jar:sources -Dtransitive=false` for Maven or a detached sources configuration for Gradle after a confirmation (trusted projects). In a pom.xml or a Gradle build file, *{ } View source* above each dependency and Ctrl+click/F12 inside it open the library's code at the version the build resolves (managed versions included); opening a library file expands the tree to it. Ctrl+click on a library type in Java code keeps going through JDT LS.
- **Java decompiler (Vineflower).** *Java → Install Java Decompiler (Vineflower)…* downloads Vineflower 1.10.1 (the maintained Fernflower, Apache-2.0) from Maven Central into the tools folder, with the exact `curl` command confirmed and the output in the Run console. Then *Decompile (Java)* on a `.jar` or `.war` of the project tree turns its classes back into Java source (generic signatures kept, synthetic members hidden) on the project JDK when it is Java 11 or newer, else on the oldest installed JDK 11+ (Vineflower 1.10 is Java 11 bytecode: a Java 6 or 8 project decompiles with a modern JDK next to it), in a read-only cache (`decompiled/<hash>-<name>`, one per jar path, size and modification time, so a rebuilt jar is decompiled again), and opens it like library sources. A library of External Libraries that publishes no sources jar opens decompiled too (`maven-decompiled/<group>/<artifact>/<version>`); a real sources jar, once downloaded, always wins. Decompiled code is reconstructed, not the original: local variable names and comments are not in the bytecode, and obfuscated jars stay hard to read. Jars above 512 MB are refused; one run is bounded to 10 minutes; the project must be trusted. Ctrl+click on a library class without sources still shows JDT LS's outline: open the library in External Libraries to read it decompiled.
- **External Libraries (Python).** A second node lists every distribution installed in the unit's environment (`site-packages` read statically, no interpreter process): name, version, declared/transitive, dev scope and the environment that provides it. Expanding a distribution browses its package files read-only; a package declared in `pyproject.toml`/`requirements*.txt` but not installed stays visible with a note instead of disappearing. No pip call, no installation and no network are involved.
- **Install Python dependencies from the tree.** Right-click `requirements*.txt` or `pyproject.toml` in a Python project and choose *Install Python Dependencies*. The exact command is shown first; when the unit has no `.venv`, the same action offers to create it and then installs into it. Output streams to the Run console. When the run succeeds, basedpyright is restarted so the packages just installed resolve in the editor instead of leaving *Import "numpy" could not be resolved*. Packages declared but not installed remain visible in *External Libraries (Python)* until then.
- **External Libraries (C/C++).** The node lists what the build scripts declare: CMake `find_package` and `pkg_check_modules`, FetchContent/CPM, `vcpkg.json`, Conan (`requires`) and Meson `dependency()`, with the declared version and the manifest that declares it. When the code is in the project (`build/_deps/<name>-src` for FetchContent/CPM, `vcpkg_installed/<triplet>/share/<name>` for vcpkg) it expands and opens read-only; a system package or a dependency not downloaded shows the declaration and why its source is not local. Nothing is configured or downloaded by opening the node.
- **Datasource → Database Studio.** *Tools → Project Services* also reads `spring.datasource.*` from `application.properties`/`.yml` and their profiles: URL or the separate `host`/`port`/`database` keys, `username`, `driver-class-name` and `sslmode`, with the file and line it came from. Base values apply to every profile and a profile overrides only the keys it declares, so `application-prod.yml` yields its own row marked with the profile; `spring.profiles.active` marks the one actually selected. PostgreSQL, MySQL/MariaDB, SQLite and Db2 can be opened in Database Studio with host, port, database and user prefilled; another vendor (SQL Server, Oracle, H2…) is listed as not supported instead of being silently dropped. Placeholders such as `${DB_HOST}` stay unresolved and are named as still needed instead of becoming fake values. **Passwords are never read**: only their presence is recorded, the connection is created without one, and Database Studio asks for the credentials (sealed in the Vault like every other connection). No connection, process or network call happens when the project opens or the list is read.
- **Java without the language server.** With Eclipse JDT LS absent, stopped or still importing, completion and Structure come from a local analysis of the current buffer only (no process, no network, no project scan): nested types, records, anonymous classes, overloaded methods with signatures, fields, enum constants, parameters and locals with their scopes, keywords and snippets. It never invents members of external types, resolved overloads or auto-imports — that stays JDT's job. The status bar states the source: *Local Java analysis (Eclipse JDT LS …)* while the server is not ready, the server name when it is; when JDT is ready its results win and no duplicate provider is active. Limits are declared (256,000 characters / 50,000 tokens per buffer) and over them the editor says nothing rather than guessing. **PDE workspaces get JDT LS on a shadow workspace.** JDT LS cannot read a target platform and does not know the PDE natures, so it never sees the real Eclipse metadata. Once a target platform is chosen, adOmnia writes a mirror in its tools folder (`jdtls-pde/<project>`): one plain Java project per bundle, its source folders *linked* to the real ones, the target bundles its manifest requires as libraries (the same closure *Build OSGi Bundles* compiles against), the workspace bundles as project references, compliance 1.8 (the lowest JDT LS accepts; a Java 6 bundle's sources are valid 1.8). The editor keeps the real files: completion, errors while typing, go-to-definition across bundles and into the target, and the Java debugger all work on them. The mirror is rewritten at every server start, so a changed manifest needs a restart of the Java language server; the real build stays on the target's ECJ at the bundle's own level. Without a target the server stays off with that reason. **Java 6/7 Maven, Gradle and Eclipse projects keep JDT LS too.** JDT no longer compiles levels below 1.8, so m2e/Buildship import them with an error on every file (*Compiling for Java version '1.6' is no longer supported*); adOmnia answers that error by raising the level of JDT LS's own model of that project to 1.8 (`java.project.updateSettings`, never written to the project) and the real diagnostics appear. A re-import (changed `pom.xml`) resets the level and the repair runs again, at most 3 times per project and server process. Java 7/8 syntax and APIs are not flagged by the editor: the build (Maven/Gradle on the selected JDK 6) stays the judge.
- **Code Vision and override markers.** Above each class, interface, enum, method, constant or package variable, Code Vision shows the usage count from JDT references (click for the list) and the git author of the latest change, with `*` for uncommitted lines; it is hidden while the buffer has unsaved changes, because blame describes the file on disk. A gutter marker (I↓) marks types and methods that have implementations or overrides in the project: the tooltip carries the count and one click opens the list, or the only target. JDT LS answers `textDocument/implementation` downwards — subtypes and overridden methods — so the direction is declared by the adapter (`implementedBy`) instead of being guessed in the core. **Inlay hints are not enabled for Java**: JDT LS 1.60 ignores the inlay-hint preference from our client, so the toggle would do nothing; the setting stays off rather than pretending.
- **Large multimodule projects.** A Maven/Gradle reactor is one project: the toolchain required by the modules (`maven.compiler.release`, Gradle toolchains) is read from every module, so the JDK suggestion is the one that really compiles (e.g. Java 25 declared only in the modules is still seen). The selected JDK in `.adomnia/java.local.json` is the same for Run, Debug and Tests, and it is passed to JDT LS as an execution environment. Eclipse JDT LS starts as soon as a Java project is the active session (without waiting for the first open file) because importing a reactor takes minutes; Java projects restored in the background start it only when selected or when one of their files is opened, so each project in the list does not cost a JDT LS (~400 MiB) at every launch. The terminal starts with the real panel width, and the Run console renders process output with terminal semantics: lines split across output chunks stay one line, `\r` redraws overwrite the line instead of smearing it, and verbose runs (`mvn test`) publish coalesced output so the UI — project tree, Stop — stays responsive.
- **OSGi bundles and target platform (legacy Eclipse PDE).** *Java → OSGi Control Center…* lists the bundles of the project: Eclipse projects (`.project` with `META-INF/MANIFEST.MF`), the opened folder itself or nested up to four levels. Choose a target platform (a folder of bundles, an Eclipse installation such as Kepler, or a `.target` file) and each bundle shows *Resolved*, *Warning* or *Unresolved*, with every missing `Require-Bundle`, `Import-Package` or `Fragment-Host`, the required range and the versions found in the target. Workspace bundles satisfy each other, `system.bundle` maps to `org.eclipse.osgi`, and packages of the JavaSE-1.6 profile count as provided by the JRE. It is a diagnostic read of the manifests: nothing runs, the Eclipse metadata is never written, and it needs a trusted project. The choice is saved in `.adomnia/eclipse-target.json` (relative when inside the project, so it can be shared through Git). Pick a folder with *Folder…* or a definition with *.target…*. **Tycho:** *Target from pom.xml* reads the p2 repositories of the build — including the parents it inherits from (`<relativePath>`, default `../pom.xml`) and their properties — seeds the units the workspace requires and writes `.adomnia/tycho.target`, so the p2 download fetches only that closure. The index of a target is cached and reused while no jar, manifest or `.target` changes; *Reindex* reads every manifest again. **p2 locations:** for a `.target` with `InstallableUnit` locations, *Download p2 bundles…* resolves the units like PDE (planner or slicer, platform filters, `includeSource`), shows the repositories before anything is downloaded, and stores the bundles in the adOmnia cache of the machine after checking the repository checksums. It goes through the network settings (proxy, company CA, offline mode, connection log) and can be cancelled; afterwards the target works offline. Repositories that publish their metadata only as `content.xml.xz`/`artifacts.xml.xz` are read too (tried after `.jar`, before `.xml`). **Accuracy:** the resolution matches Equinox 3.9.1 in PDE's development mode, checked by a differential test on a real Kepler target (104 bundles, states and wiring). Equinox at runtime is stricter: a bundle whose dependency is unresolved and the older version of a singleton show as warnings here; `uses` conflicts are checked one level deep (see below). **Not there yet:** bnd workspaces (no static manifest), method-level live tracing. *Build OSGi Bundles* compiles each bundle, dependencies first, with `org.eclipse.jdt.core` from the target on the project JVM (Java > Select JDK, up to Java 8; *Choose folder…* accepts a Java 6 home), at the level of `Bundle-RequiredExecutionEnvironment`, into the output folder of `.classpath`; errors reach Problems. *Run OSGi Bundles in Equinox* writes `.adomnia/osgi/` (`config.ini`, `dev.properties`, git-ignored) and starts `java -jar org.eclipse.osgi…` directly. Both need a trusted project. *Debug OSGi Bundles in Equinox* starts the same launch with JDWP on a free loopback port and `suspend=y`, and attaches the Java debugger: breakpoints in the bundles' real sources stop, `Activator.start` included. Until the Java language server runs on the target, the editor widget says *Not checked* for Java files in a project with bundles.

- **Eclipse applications (`.product`, `.launch`).** The *Applications* tab of the OSGi Control Center lists the `.product` files and the PDE launch configurations (Eclipse Application, OSGi Framework) of the workspace projects, each with Run and Debug. A launch takes the plug-ins it lists, or the plug-ins of its features (included features followed, from the workspace and the target's `features/` folder), plus everything they require, the product's start levels (`<configurations>`), its VM and program arguments (the generic ones and those of this OS), `-product`/`-application`, and an instance location under `.adomnia/osgi/<name>/workspace` unless the arguments set `-data`. The configuration goes to `.adomnia/osgi/<name>/` (git-ignored). The framework stops when the application returns (`-Dosgi.noShutdown=false`, no console), so the Run console shows its exit code. A listed plug-in or feature that is in neither the workspace nor the target is reported, not fatal.
- **Extensions (`plugin.xml`).** The bundle detail lists the extension points it declares (with the workspace bundles that extend them) and the extensions it contributes, each class one click from its source and each extension one click from its line. Diagnose reports an extension of a point no bundle declares and a class missing from the bundle's own packages (a typo), at the `plugin.xml` line. The extension points of the target are read once per jar and cached. The Flow Explorer graph has an `extension-point` node: a bundle refers to the points it extends, and a point starts the classes its extensions name.
- **Dependency Explorer.** The *Dependencies* tab of the OSGi Control Center takes a class (`org.eclipse.swt.widgets.Shell`, a path such as `org/acme/Foo.java`) or a package and shows the bundles that export it (workspace and target, with the export version), every workspace bundle that uses it — through `Import-Package` or `Require-Bundle`, the provider the resolver wires it to, and the first `import` in its sources, one click away — and the bundles whose sources import it while `MANIFEST.MF` declares neither (the classic `ClassNotFoundException` at runtime). JRE packages are never reported as missing. It reads `import` statements only: a fully qualified use without import is not seen.
- **`uses` conflicts.** Diagnose checks the class-space constraint Equinox enforces: when a bundle gets a package from a provider whose export says `uses:="q"`, the bundle must see `q` from the same provider. A violation is reported with both providers. One constraint level is checked; Equinox may still find a wiring the static pick did not try.
- **Export and p2.** *Java → Export OSGi Bundles…* (or *Export…* in the Control Center) writes every compiled bundle as `plugins/<id>_<version>.jar` from its `bin.includes` (`.` = the output folder, `bin.excludes` honoured, manifest first) and every workspace feature as `features/<id>_<version>.jar`, with `.qualifier` replaced by `vYYYYMMDD-HHMM` and feature plug-ins at `0.0.0` pinned to the exported (or target) version. *Export OSGi Bundles as p2 Repository…* then runs the target's own `FeaturesAndBundlesPublisher` on the project JVM in the Run console (its own configuration area under `.adomnia/osgi/p2-publisher`, the installation's is never written), leaving `content.jar`/`artifacts.jar` next to the jars. It needs an Eclipse SDK installation as target (launcher and p2 publisher bundles).

Full guide: [Eclipse RCP / PDE](RCP-PDE.md) — target platforms, the JDT LS shadow workspace, applications, `plugin.xml` extensions, Dependency Explorer, `uses` conflicts, p2 repositories and export, with limits and a manual acceptance checklist.

## Flow Intelligence

The Semantic Workspace Graph (`internal/ide/graph`) gains an execution layer for legacy Java/OSGi workspaces: **flows and subflows**, the methods they call, the bundles they cross, the services they use and the external systems they touch. `internal/flowintel` discovers it; the same engine answers the Flow Explorer (next) and the MCP tools, so the IDE and an agent never disagree.

- **Adapters, not one framework.** Declared flows in `.adomnia/flows.json` (id, kind, `method`, `subflows`, `flowsTo`, `calls`, `external`), generic XML (`<flow id>`, `<subflow ref>`, `<call flow>`), Java annotations (`@Flow`, `@Subflow`) and OSGi metadata (`Bundle-Activator`, `Service-Component` provide/reference) are all read. Adding a proprietary format means adding an adapter, not touching the graph.
- **Every link states its reliability.** Edges carry `declared` (written in config/XML/annotation), `derived` (target resolved in the workspace), `inferred` (name/import heuristic) or `observed` (runtime trace, later). A call resolved in the same class is derived; a call matched only by a unique method name is inferred and says so.
- **Java, without requiring JDT for every bundle.** A small comment/string-aware reader extracts packages, types, methods, annotations and calls, with exact file/line. It does not pretend to be semantic analysis: unresolved receivers stay inferred.
- **External systems are first-class**: SOAP (`javax.jws`/`javax.xml.ws`/`@WebService`), REST (JAX-RS/Spring MVC), database (JDBC/JPA/Hibernate) and queues (JMS/AMQP/Kafka) become `external` nodes with the import or annotation as evidence.
- **Bounded and cached**: discovery walks at most 20k relevant files (1 MiB each), skips `target/`, `bin/`, `build/`, `node_modules`, `vendor` and `.adomnia`; the graph is cached per workspace and rebuilt on `refresh` or after a write. Queries return bounded subtrees, never the whole graph.
- **Queries**: `Trace` (downstream/upstream/both, depth), `FindPaths` (shortest routes with the weakest confidence), `Impact` (flows, bundles, services, externals that reach a node) and `Explain` (incoming/outgoing edges with the reason and the source snippet).
- **MCP**: `flow_discover`, `flow_trace`, `flow_find_paths`, `flow_impact`, `flow_explain`, all read-only and rooted at the project folder. The Flow Explorer UI and the live tracing (ACTIVE call paths, `observed` edges) are the next phases.
- **Flow Explorer panel** (*Java → Flow Explorer…*): search over flows/subflows/methods with bundle and kind filters, the execution path rendered by depth and grouped by OSGi bundle (Down / Up / Both, depth 1–8), the impact of a change (direct callers, flows that can break, bundles, services, external systems) and the evidence for each node (relations with declared/derived/inferred confidence plus the source snippet, one click to the line). The bindings (`FlowOverview`, `FlowSearch`, `FlowTrace`, `FlowFindPaths`, `FlowImpact`, `FlowExplain`) call the same engine as the MCP tools; the index is cached per session and dropped after a write or a refresh.
- **Runtime evidence**: with the framework started in the OSGi Control Center, *Runtime* in the Flow Explorer correlates ACTIVE bundles, registered services (provider and consumers) and counts the edges the runtime proves; active bundles are marked in the list and in the trace. Method-level call paths keep their static confidence: observing them needs bytecode instrumentation, which is the next step.

## Makefiles and Dockerfiles

Code Studio runs Makefiles and Dockerfiles with the real `make` and `docker`, and streams their output to the Run console like `go run`. Any file type opened in the editor is highlighted: HTML, CSS, JavaScript/TypeScript, SQL, XML/WSDL, Protobuf, shell, PowerShell, Dockerfile, Makefile, `.env`, TOML/INI and more.

- **▶ in the gutter.** In a Makefile, every target gets *Run 'make target'*. Variables, special targets (`.PHONY`) and pattern rules (`%.o`) do not. In a Dockerfile, every named stage (`FROM … AS builder`) and the final `FROM` get *Build image* and *Build & Run container*. Both menus offer *Save as Run Configuration…*.
- **docker compose.** In `docker-compose*.yml` and `compose*.yaml`, `services:` gets *Compose Up (all services)* and *Compose Down*, and every service gets *Compose Up 'service'*. `docker compose up` stays attached, so the logs stream to the Run console. *Stop* runs `docker compose stop` on the same services, because killing the client would leave the containers running. The run configuration type *Docker Compose* accepts only `up [services]` or `down`.
- **`.http` request files.** `.http` and `.rest` files are highlighted (methods, headers, `{{variables}}`, `###` separators), and every request gets *▶ Open GET in API Workspace* above its first line. It opens that request, with its headers and body, in an API Workspace tab, where `{{variables}}` resolve from the active environment. Unsaved edits are included.
- **Postman and other collections.** Right-click a `.json` or `.yaml` file in the project tree and choose *Send to API Workspace*. Postman, Insomnia, Bruno JSON, OpenAPI and Swagger 2 files are imported into adOmnia's API Workspace, including unsaved changes in the editor. You stay in Code Studio, and a notice offers *Open API Workspace*.
- **Keys and certificates.** Right-click a `.pem`, `.key`, `.crt` or `.cer` file and choose *Open in Power Tools: Inspect / Encrypt Key*. The PEM / JKS tool opens with the file loaded and inspected. A private key can be encrypted there with a password, as standard encrypted PKCS#8 (PBKDF2-SHA256, 600,000 iterations, AES-256-CBC) that OpenSSL, Java and Go open. It can also be decrypted back. Certificates in the same file stay unchanged, and everything happens locally.
- **Working directory.** Commands start in the folder that contains the file, so `make -f Makefile` and a Docker build context of `.` behave as they do in a terminal opened there.
- **Build & Run.** `docker build` runs first. Only when it succeeds does `docker run --rm -i --name adomnia-…` start the container, with the ports the Dockerfile declares with `EXPOSE`. *Stop* runs `docker stop` on that container, because killing the client alone would leave it running. The same happens when trust is revoked, the project closes or adOmnia quits. *Rerun* runs the build and the container again.
- **Run configurations.** Three types join the existing ones:
  - *Make target*: the Makefile, targets and `VAR=value`, plus environment.
  - *Docker build*: Dockerfile, context, tag (default `<project>:dev`), stage, `--no-cache` and build args.
  - *Docker build & run*: the same, plus published ports, volumes, container command and container environment.

  *Save as Run Configuration…* from a Dockerfile lists its `ARG`s as build args. Names that look sensitive (`password`, `token`, `secret`, `key`…) are marked secret: only the name is saved, and the value is asked once when you start. When an environment variable and a build arg share a name, one value serves both.
- **Execution options.** Every run configuration also has: an *env file* (`.env` syntax, confined to the project; variables set in the configuration win), a *port* (exported as `PORT` and checked free before the start, so a busy port fails immediately instead of at bind time), and, for Go kinds, `GOOS`/`GOARCH`, the race detector (`-race`, with `CGO_ENABLED=1`) and coverage (`-cover`; for run and build the data goes to `.gocoverdata` through `GOCOVERDIR`). Test configurations add profiling (`cpu`, `mem`, `block`, `mutex` or `trace`, written next to the package). Package and build configurations add *debug build flags* passed to Delve, for example `-gcflags=all=-N`. The toolbar *Build* compiles a saved package/build configuration with all of these; secret variables are left out of builds.
- **Before launch / after it finishes.** A configuration can run other configurations first (for example *Docker Compose up* or a *make* target) and afterwards (cleanup, reports). They run in order in the Run console. A failing task before launch stops the launch; tasks after it run whatever the exit code, unless you stopped the run; a failing task after it skips the rest. Only one level is followed: the tasks' own before/after lists are ignored.
- **Command, Go tool and Compound.** *Command* runs any program on the PATH or a script inside the project (`./scripts/seed.sh`), with arguments passed as a list, never through a shell. *Go tool* runs `go <command>` with the project toolchain (`generate`, `vet`, `tool pprof -top cpu.pprof`…). *Compound* starts two to ten other configurations together, in parallel; a compound cannot contain another compound.
- **Shared or private.** A configuration is private by default (stored on this machine). *Share with the project* also writes it to `.adomnia/run-configurations.json`, readable JSON meant to be committed: teammates who open the repository get the same configurations. Secret values, pins and restart-on-save are never written there; for shared configurations the file wins when it changes.
- **Pin, history, hot restart.** Pinned configurations come first in the toolbar and in Search Everywhere. The editor shows the last runs of each configuration (time, exit code, duration), kept locally per project. *Restart on save* restarts a running execution when you save a Go file of the project (several saves restart it once).
- **Run Current Context** (Ctrl+Shift+F10) runs the test that contains the cursor, the `main` of a main package, or the tests of the current package otherwise.

## Breakpoints

A click on a line number toggles a breakpoint; a **right-click** opens its editor:

- **Condition:** stops only when a Go expression is true (`len(items) > 10`). Delve evaluates it.
- **Hit count:** `3` stops only on the third hit, `>= 5` from the fifth on, `% 10` every tenth.
- **Log message (logpoint):** prints the message without stopping; `{expression}` is evaluated when the line runs and the text appears in the Debug console.
- **Enabled:** a disabled breakpoint stays in place, grey, and is not sent to Delve.

In the gutter a plain breakpoint is a red dot, one with a condition or hit count shows a `?`, a logpoint is a diamond, a disabled one is grey, and a hollow dot means Delve has not verified it yet (the tooltip says why). Options follow the line while you edit and are saved with the project; breakpoints saved by older versions (line numbers only) are read as plain breakpoints.

**View Breakpoints (Ctrl+Shift+F8)** lists every breakpoint of the project: enable or disable each one (or all of them: *Run → Mute / Unmute Breakpoints*), edit its options, remove it, or double-click to open the line. The same dialog holds:

- **Function breakpoints:** stop on entry to a function, e.g. `main.handler` or `(*Server).Serve`, with optional condition and hit count. Delve reports whether it found the function.
- **Stop on every panic:** also stops on panics that are recovered later, by breaking in `runtime.gopanic`; the stack shows where the panic started. Unrecovered panics always stop the debugger.

**Debug with AI** (debugger toolbar, while paused) prepares a chat draft from everything adOmnia knows at the stop: stack, locals of the selected frame, goroutines (blocked ones listed), the request being served and its trace, debug console and service logs, runtime metrics, uncommitted changed functions, the tests and callers/callees from the workspace graph, and for *Compare with previous working commit* the recent commits of the file with the function in HEAD and now. It recognizes the situation — panic, data race, deadlock, context deadline, database, Kafka or gRPC error, slow request — and asks the matching questions. Actions: *Open relevant code*, *Show likely cause*, *Explain why*, *Generate fix*, *Generate regression test*, *Reproduce*, *Compare with previous working commit*. The draft is redacted and bounded, files excluded from AI stop it, and nothing is sent until you press Enter.

**Run to Cursor (Alt+F9)** resumes a paused program until the line with the caret, through a temporary breakpoint removed at the next stop, whatever the reason. On a line without code it says so and the program stays paused. *Set next statement* is not available: Delve does not support jumping over code through DAP.

## Concurrency-first debugger

The Debug tool window (Alt+5) is built around goroutines. Delve still does
the debugging through DAP; Code Studio reads every goroutine stack once per
pause and explains it.

- **Session view.**
  - Goroutines are grouped by package and by the function the `go`
    statement started. Each goroutine shows its state (running, chan
    receive/send, select, mutex, WaitGroup, cond, sleep, I/O wait, syscall)
    and what it is blocked on, read from the source line (for example
    `s.orderChannel`).
  - Selecting a goroutine shows its detail card (state, blocked on,
    started in, location and the source line) and its call stack. Runtime
    and library frames are folded.
  - Variables show package globals too, colour values by type, copy a value
    with one click and load expensive scopes on request.
  - While paused, variable values also appear at the end of the lines of
    the current function.
- **Concurrency view.**
  - A state summary and diagnostics: possible deadlock (every goroutine
    waits on another one), blocked channels, mutex contention, possible
    goroutine leaks (10 or more goroutines from the same function stuck at
    the same line), saturated worker pools (every goroutine started by
    the same function, at least 3, is busy while others wait to send on a
    channel) and data races.
  - A flow lays out, for every starting function, its goroutines and the
    channels, mutexes and WaitGroups they wait on. A resource shared by
    several functions is highlighted.
- **Race detector.** *Run → Test Current Package with Race Detector* runs
  `go test -race`. Reports from tests, runs (a `-race` flag in a run
  configuration) and the debug console become cards with both conflicting
  accesses and the goroutine creation stacks; every frame opens the
  source.
- **Filters and grouping.** Filter goroutines by All, Blocked or Running or
  by text, and group them by starting function or by identical stack.
  Relation chips show channels, locks, WaitGroups, contexts, network,
  database and timers.
- **Evidence.** Diagnostics are OBSERVED (paused snapshot) or CONFIRMED
  (race detector). A timeline shows goroutines per state at each pause, and
  *Copy snapshot* exports goroutines, diagnostics and races as JSON.
- **Run with Race Detector** runs the active configuration with `-race`.
  Races are compared across runs: new, recurring or gone. *Analyze with AI*
  on a race card puts both accesses and the goroutine origins in a chat draft.
- Goroutine states are inferred from the stack because DAP does not expose
  Go's wait reason. The analysis covers the first 1000 goroutines of a
  pause.

## Flaky tests

- **Run N times.** In the Tests panel, **↻ ×** with 10/20/50/100 reruns the current run with `-count=N -shuffle=on`; the ↻ on a test row runs that test 20 times. Repetitions are counted from the `go test -json` events, never from text.
- **Analyze failure.** Select a failed test or package and use **Analyze failure** in its detail header. This prepares a draft in the currently selected milk/Copilot chat (milk by default), with recorded output, reported source location and the scoped reproduction command. Review before sending: preparing the draft never calls a provider or reruns a test. Project AI policy and source-location exclusions apply; recognized secrets are redacted and output is capped at 40 KiB with a visible truncation marker. Source files are not read by this action. Native desktop/provider smoke remains tracked in `mds/todo-ide.md`.
- **Flaky badge and filter.** A test that both passed and failed shows *flaky failed/runs*; a test that always failed stays a plain failure. The *N flaky* toggle shows only flaky tests. One failed repetition keeps the test red even if the last one passed.
- **Failure rate and durations.** The detail header shows the failure rate and min/avg/max duration across repetitions.
- **Possible causes.** For a flaky test the detail lists hints read from the output of every repetition: data race, deadlock, timing, port conflict, unreachable service, channel or map misuse, or (with shuffling and no other hint) test-order dependency. *×N with -race* repeats it with the race detector. These are hints, not a diagnosis.
- **Flaky history.** Tests found flaky in a repeated run are remembered per project in local storage (package, name, runs and failures, never output). Later runs mark them *was flaky*, the flaky filter includes them, and the trash button next to it forgets them.
- **Reproducible scenario.** The copy button in a test's detail copies the `go test` command that reproduces it outside the IDE: working directory, `-run` filter, `-count`, the `-shuffle` seed the package printed, `-race` and build tags.
- **Benchmark comparisons.** A benchmark's detail compares it with a chosen baseline: the previous run, measurements saved on main/master (default when you are on another branch), any earlier commit, or a run pinned with *Pin as baseline* (before a refactor). With `-count=N` every repetition is kept: medians are compared with a Mann-Whitney U test like benchstat (*significant* or *~ noise*, at least 4 runs per side). Slowdowns over the *Regression ≥ N%* threshold (default 5%, per project) are highlighted. Saved history stores branch and commit, never output.
- **Seed replay.** Selecting a package shows the `-shuffle` seed it printed; clicking it reruns the package in the same order.

## Linting

- **Whole project or changed files.** *Code → Run Linter* runs golangci-lint or staticcheck on `./...`; *Run Linter on Changed Files* only on the packages of modified, staged or new Go files and keeps only those files' findings.
- **Custom analyzers.** Set any analyzer binary in *Go Tool Paths → Linter*: it runs as `<binary> ./...` and every `file.go:line[:column]: message` line becomes a finding.
- **Baseline.** *Save Lint Baseline* writes the current findings to `.adomnia/lint-baseline.json` (file, linter, code and message, no line numbers). Later runs hide those findings and show only new ones; the status bar shows how many are hidden. Commit the file to share the baseline; *Remove Lint Baseline* deletes it.
- **Pre-commit check.** The commit dialog lints the changed files and stops on gopls errors or lint warnings in the checked files, with *Show Problems* or *Commit anyway*.

## Performance Studio (pprof)

- **Capture.** A test run configuration can profile the run: CPU (`-cpuprofile`), Memory (`-memprofile`), Blocking (`-blockprofile`), Mutex (`-mutexprofile`) or Execution trace (`-trace`), chosen in the configuration's *Profiling* menu. Go writes the file (`cpu.pprof`, `mem.pprof`, …) in the package directory of the test.
- **Open it.** *View → Performance Studio* (Alt+0) or the status-bar *Profile* button lists every `*.pprof` under the project, newest first, and opens one. It is read locally with the same parser as `go tool pprof`; no process starts and no file leaves the machine.
- **Top functions.** Flat or cumulative, one row per function, with a value bar, the percentage of the total, package grouping and a search box. *Hide runtime* drops `runtime.*` and Go SDK frames.
- **Flame graph.** Real frame widths from the sample stacks; *Flame (root on bottom)* and *Icicle (root on top)*, each frame hoverable with its value and percentage.
- **Sample type.** A CPU profile exposes `samples` and `cpu`; a memory profile exposes `alloc_objects`, `alloc_space`, `inuse_objects` and `inuse_space`. The selector switches every view, so allocations and in-use memory are separate reads of the same file.
- **Callers.** Pick a function in Top or the flame graph to see its callers and callees with weights; without a selection the 200 heaviest edges are listed.
- **Diff.** Compare the open profile with a second one: per-function base, target, delta and percentage, heaviest changes first. Useful for before/after a refactor. With a diff open, *Ask Copilot* asks the right question: for two heap profiles, in-use growth is analysed as a memory leak suspicion and allocation growth as an allocation regression.
- **Go to source.** Every function that has a `.go` frame opens it, project files in the editor and standard-library files read-only.
## Documentation

- **Open it.** *View → Documentation*. It reads the doc comments of every Go package with `go/doc` and every `.proto` file with its comments — parsing only, no process, so it works before the project is trusted.
- **Packages.** Each package rendered like `go doc`: overview, index, constants, variables, functions, types with their constructors and methods, and `BUG`/`TODO` notes. Every *source* link opens the declaration.
- **Missing docs.** Optional hints: exported symbols without a doc comment, or whose comment does not start with their name. *Add doc comment* inserts `// Name ` above the declaration (in groups, above the single spec) for you to complete.
- **Proto.** Services with their RPCs (streaming marked), messages with fields, numbers and comments, enums. A file that cannot be parsed is listed with the reason; imports do not need to resolve.
- **Route lenses.** Above every HTTP route in the editor: *Open in API Client*, *Mock* (adds it to the Mock Server), *Copy cURL* (base URL from the environment's `baseUrl` or the address in the code) and *OpenAPI* (a description of that route in API Docs). *Open in API Client* opens the matching request **beside the code** in the shared split view.

## API Workspace ↔ Code Studio

A request and the handler that serves it are two views of one development context. The link is kept in one place (`lib/api-code-link`) and both panels read it.

- **API → Code.** The request bar has a compact **Code** action. It resolves the method and path in the projects open in Code Studio and opens the shared split: the request on one side, the handler declaration (not the route registration) on the other. Resolution uses the Developer Context entities, so Go (`net/http`, Gin, Echo, Fiber, Chi, Gorilla) and Java (Spring MVC, JAX-RS/Jakarta REST) work the same way. Nothing is scanned until the action is used, and a request linked to a live service is resolved only in that service's project.
- **Endpoint catalog.** The API sidebar lists every HTTP route of the open Code Studio projects, grouped by project and controller/package, with a filter over method, path, handler and project. One click opens (or creates) the request; the row action opens the split at the handler. Changes reported by the Developer Context update the list in place; nothing is re-scanned when the list is already cached.
- **Generated request.** A request created from a route is prefilled from the handler, not only from its path: path and query parameters, headers and cookies come from `@PathVariable`/`@RequestParam`/`@RequestHeader`/`@CookieValue`, `@PathParam`/`@QueryParam`/`@HeaderParam`/`@FormParam` (and the implicit JAX-RS entity parameter), Gin/Echo/Fiber `Param`/`Query`/`DefaultQuery`/`GetHeader` (and `r.URL.Query().Get`, `r.Header.Get`, chi `URLParam`, net/http `PathValue`), and the body is a valid example built recursively from the `@RequestBody` class (fields, record components, `@JsonProperty`) or the decoded Go struct (`json` tags): nested DTOs are inlined, array bodies stay arrays, form parameters become a `urlencoded` body. A single `server.servlet.context-path` / `quarkus.http.root-path` from the project configuration is applied to Java routes (several different values are not guessed). Go routes registered with package/local string constants, `http.HandlerFunc(…)` wrappers and closures are resolved too. Unknown shapes are left for the user to edit.
- **Code → API.** *Tools → Open Handler in API Workspace*, the `⇄` CodeLens above a handler and *Open in API Workspace* in the Architecture Explorer open the split without leaving the code. The matching request is reused when a tab, a saved collection request or a live request already exercises the endpoint; otherwise a prefilled draft tab is created and can be sent and saved. With no `route` entity for the line, the request is prepared from the buffer and a notice says so.
- **Several matches.** A lightweight chooser lists every candidate with its project and source location (`method path · handler · file:line`). An endpoint is never linked across projects silently. A hard project scope applies when the request belongs to a live service or when the action starts from a handler.
- **Layout.** The split can be reversed, resized by dragging (side and ratio are saved in `adomnia.apiCode.split.v1`), and either pane can be maximized, hidden or restored from the split menu; closing the split keeps both panels mounted. Tabs, scroll, selections, request configuration and unsaved buffers survive every one of these changes.
- **Staleness.** When a rescan no longer contains the linked route, the header shows an amber dot instead of silently keeping a wrong mapping; closing the linked request tab removes the tab reference. Re-open the endpoint to refresh the link.

- **Generate.** *API docs* (`docs/API.md`), *Architecture docs* (`docs/ARCHITECTURE.md`, with Mermaid diagrams of packages and modules, entry points, services and interfaces), *OpenAPI from the routes* (`docs/openapi.json` with request bodies, responses and `components.schemas` from the handlers' DTOs and their `json` tags, also opened in API Docs) and *Proto docs* (`docs/PROTO.md`). A new file is created and opened; an existing one is updated in the editor without saving, so the change can be reviewed and undone. Architecture and OpenAPI reuse the Architecture Explorer analysis (trusted project).
- **Diagrams.** ` ```mermaid ` blocks render as diagrams in the Markdown preview of Code Studio and of the Markdown module. Source links such as `/pkg/file.go#L12` open that line (and work on GitHub too).

## Architecture and Interface Explorer

- **Open it.** *View → Architecture Explorer* (or *Interface Explorer* for the Interfaces tab), then **Analyze**. Every module is loaded with `go/packages` (trusted project only) and the model is built from the types; no code runs. Both windows share the last analysis.
- **Package graph.** Pan and zoom with the wheel and drag; *fit* resets the view. Select a package to focus on it with *Depth* 1-4 hops; the counter shows how many packages are visible. *Reduce* hides an import already implied by another path, *Group* collapses packages that share a top-level folder (click a group to expand it), *Cycles* keeps only packages that import each other in a loop (drawn dashed in red), *Std* and *External* add the standard-library and external-module imports as leaf nodes. Test packages are never part of the report.
- **Goroutines.** *View → Goroutines* (or the *Goroutines* tab) lists where the code starts concurrent work, grouped by package and function: `go`, `errgroup.Go`/`TryGo`, `sync.WaitGroup.Go`, `time.AfterFunc`, `context.AfterFunc` and package-level initializers. Badges show the launch kind and shape, loops (bounded by a constant, `SetLimit` or a semaphore, or not), context use, WaitGroup/errgroup tracking, channel use and `recover`. Risk chips are static hints, not proof: `unbounded-loop-spawn`, `loop-var-capture` (only for modules targeting Go < 1.22), `no-wait`, `fire-and-forget-in-handler`, `no-ctx-cancel`, `no-recover`. The "from" list names the entry points that reach the function via static calls (depth 8). In the Concurrency view, a "created at" frame of a race that matches a static launch offers *Static launch*. Needs a trusted project and the last Architecture analysis.
- **Markdown and Mermaid.** `.md` files open in **Preview**; use the eye / split / editor switch at the top right, the choice is remembered per file (also in the split pane). `.mmd` and `.mermaid` files work the same way and render as a Mermaid diagram; a syntax error is shown under the diagram. Next to the mode switch, a **Markdown tools** button opens the side panels: the document outline (click a heading to jump to its line), the notes that link back to the file (found by project search, click to open) and a **local graph** of the note with its outgoing links and backlinks (unresolved links and orphan notes can be toggled, plus a folder filter).
- **Certificates and keys.** A `.pem`, `.crt`, `.cer` or `.key` text file opens already decoded, with the same reading as the Power Tools PEM tool: one card per block. A certificate shows subject, issuer, validity with a *Valid / Expiring soon* (30 days) / *Expired* / *Not yet valid* badge and the days left, subject alternative names, public key, signature, key usage, serial number and SHA-256/SHA-1 fingerprints. A private key shows only its type, size and whether it is encrypted, never its content; *Decrypt…* / *Encrypt…* opens the file in the Power Tools PEM key encryptor, where you type the password. The view follows unsaved edits; the switch at the top right shows the PEM source in the editor. A binary (DER) `.cer` is not decoded here.
- **Packages.** The import graph, or the volume of calls between packages. Click a package to focus on it and its neighbours (its external imports are listed), double-click to open it; the filter jumps to a package by name.
- **Call graph.** Find a function: its callers (two levels up) and callees (two levels down) as a graph. Calls through an interface point to the interface method. Click to move the focus, double-click to open the code.
- **Interfaces.** Every interface with its methods (the ones never called through the interface are dimmed), its implementations, *almost* implementations with the missing methods, who uses it (parameters, fields, results, variables, assertions) and a graph of consumers above and implementations below. Non-invasive hints: interface too broad for its callers, implemented only once, declared next to its implementation but consumed elsewhere.
- **Entry points and services.** `main` and `init`, HTTP routes (`net/http`, chi, gin, echo, gorilla/mux, fiber, httprouter — one adapter line per framework) with group prefixes (`Group`, chi `Route`, mux `PathPrefix().Subrouter()`), their handler (functions, methods, closures, `http.HandlerFunc(…)`, wrappers and handler factories), middleware (`Use`, per-route and wrapping) and the request/response DTOs the handler decodes and writes (`json.Decoder`/`Encoder`, `Bind`/`ShouldBindJSON`, `c.JSON`, `BodyParser`, JSON helpers), gRPC services (`Register…Server`), Kafka producers and consumers with their topics (sarama, kafka-go, confluent-kafka-go, franz-go), NATS publishers and subscribers with their subjects (nats.go), AMQP publishers and consumers with their exchange, routing key or queue (amqp091-go, streadway/amqp), WebSocket servers (the function that upgrades the connection) and clients (the `ws://` URL they dial; gorilla, nhooyr, coder, x/net), DB repositories (structs holding `database/sql`, sqlx, GORM, pgx, MongoDB or Redis handles), scheduled jobs (tickers, `time.AfterFunc`, cron, gocron) and CLI commands (cobra, urfave/cli, `flag`). Routes open in the API Client, gRPC services in the gRPC client, topics in Broker Studio, WebSocket client URLs in the WebSocket client, repositories in Database Studio. The workspace graph lists WebSocket servers among the routes a function serves and the URLs it dials among its calls.
- **Data access.** Every call to database/sql, sqlx, pgx and GORM (one adapter line per library) with the SQL when it is a constant (`fmt.Sprintf` queries are marked *dynamic*), the tables it touches (GORM models by `TableName()` or GORM's naming), and whether it runs in a transaction (`Begin…`, `Transaction(func…)`, `BeginFunc`) or on a prepared statement. *By table* lists, for each table, the functions that read or write it; *Database Studio* opens a query on the table, *Open SQL* opens the statement (never runs it).
- **Runtime SQL.** With SQL capture on (Live Session service tools), each statement of a request shows its time and the rows returned or affected, failed statements show the database error and code (with hints for deadlocks, lock waits and statement timeouts), and repeated statements are flagged as possible N+1. Transactions appear with how long they stayed open. *Code* jumps to the line that runs the statement when the Architecture Explorer analysis is available, otherwise it searches the project.
- **Modules.** The project's modules, how they require each other and their external requirements.

## Context propagation

*View → Context Propagation Inspector* (Alt+9) checks how `context.Context` flows.

- **File.** Offline, on the unsaved buffer, with editor markers: `Background()`/`TODO()` in call chains, missing or too-wide timeouts (limit configurable, default 30s), context in structs, leaked `cancel`, ignored cancellation, broken chains, trace-ID keys.
- **Graph.** *Context graph* draws who passes a context to whom: red = drops the caller's context for `Background`/`TODO`, amber = creates a root, green = applies a timeout. *File* uses the buffer; *Project* uses the typed Architecture Explorer analysis (trusted project), so it follows calls across packages and lists every broken chain with its line. Double-click a node opens its code.
- **Runtime.** In the debugger, the context inspector of a `context.WithValue` with a trace/request/correlation id key shows *Trace … in logs*, which opens the Log Inspector on that id.

## Error Handling Intelligence

- **Open it.** *View → Error Handling Intelligence*, then **Analyze**. Every module is loaded with `go/packages` (it runs `go list`, so the project must be trusted) and checked with full type information; nothing is sent anywhere.
- **Problems, grouped by rule.** Returned error ignored; error discarded with `_` (not in tests); unhandled error (assigned, then overwritten or forgotten before any check — a rewrite in another `if`/`else` branch does not count); `:=` shadowing an outer `err` that is read after the block; errors formatted with `%v`/`%s` instead of wrapped with `%w`; `%w` with a non-error; `err.Error()` passed to a constructor; `==` with a sentinel instead of `errors.Is`; type assertions and type switches instead of `errors.As`; `errors.As` with a target that is not a pointer to an error type; errors from other packages returned without context; `panic` in library code; `recover()` that has no effect or swallows the panic; `return nil, nil`.
- **One-click fixes.** *Wrap with %w*, *Use errors.Is* (adds the import) and *Wrap with context*, which generates `fmt.Errorf("read file: %w", err)` from the failing call. A fix is applied to the open buffer (unsaved, undoable) only if the code still matches the analysis.
- **Sentinel errors.** Every package-level error variable with its message and its uses: `errors.Is` checks, `==` comparisons, `case` clauses, returns and wrapping. Each use opens the code.
- **Error types.** Every type implementing `error`, whether it has `Unwrap`/`Is`/`As`, the errors it holds (with a warning when it holds one but has no `Unwrap`) and where it is created, matched with `errors.As` or asserted.
- **Error paths.** For each function of the file in the editor (or any file), every `return` classified by where its error comes from: `nil`, a new error, a wrap with `%w`, a sentinel, a typed error or an error propagated from a named call.

## Fuzzing Studio

- **Open it.** *View → Fuzzing Studio* lists every `func FuzzXxx(f *testing.F)` of the project. Nothing runs until you press **Fuzz** or **Replay**, and both need a trusted project.
- **Fuzz.** Pick the duration (`-fuzztime`, or *Until stopped*) and the workers (`-parallel`, *Auto* = GOMAXPROCS); the run appears in the Run console and can be stopped there.
- **Corpus.** *Seeds and failures* are the files in `testdata/fuzz/FuzzXxx/` (run by every `go test`); *Generated* are the inputs Go keeps in `$GOCACHE/fuzz/<import path>/FuzzXxx/` (`GOCACHE` from the environment or Go's default). Selecting an input shows its typed values; identical inputs are marked *dup*.
- **Crashes.** Every finished fuzz run is parsed: the failing input Go wrote (already minimized when the output says so), the failure message and the throughput. Crashes with the same normalized message are grouped with a ×N counter.
- **Actions.** *Replay* reruns the target on one testdata input (`-run=^FuzzXxx$/^name$`) or the whole corpus; *Promote to test* copies a generated input into `testdata/fuzz`, so `go test` runs it as a regression case; *Copy f.Add* copies the values as a seed call; delete removes an input from the project or the cache.
- **Sessions.** Duration, executions, executions per second, new interesting inputs, corpus size and workers of each run, stored per project in local storage (never the output).

## Go trace

- **Capture.** A test run configuration with the *Execution trace* (`-trace`) profiling option writes `trace.out` in the package directory.
- **Open it.** *View → Go Trace* (or the **Trace** button in the status bar) lists every `trace.out` / `*.trace` under the project and opens one. It is read locally with Go's own trace parser (`golang.org/x/exp/trace`); no `go tool trace` and no external process.
- **Goroutine timeline.** One track per goroutine with colored spans for `running`, `runnable`, `waiting` and `syscall`, plus the total busy time; filter by goroutine id or starting function.
- **Scheduler.** One track per P with its running intervals.
- **Blocking.** The longest waits by category — network, synchronization, GC, sleep — and the goroutines that are still live or ran longer than 5 ms.
- **GC.** GC/STW ranges appear in the timeline header and their total is in the stats chips.
- **Runtime events.** Logs, tasks and user regions with time and goroutine.
- **Go to source.** Clicking a span, an event or a goroutine opens the corresponding frame — project files in the editor, standard-library files read-only.
- **Stats.** Duration, goroutine count, running/waiting/syscall time, GC, network wait and synchronization wait.

## Images and local Markdown assets

- **Image tabs.** Clicking an image in the Project tree opens a read-only preview tab (zoom, fit-to-window, dimensions) instead of failing as a non-text file. Supported: png, jpg/jpeg, gif, webp, bmp, ico, avif, svg, up to 16 MB. Image tabs are never sent to gopls.
- **Markdown.** Relative image links in the Markdown preview (`![](img/a.png)`) are read from the project as data URLs, because a `file://` URL is not readable inside the WebView.

### Markdown and Yuque syntax

The renderer is a closed reconstruction, never raw HTML: every supported syntax escapes its text, and the raw-HTML allowlist (tags and attributes) stays the same for each extension. The acceptance corpus is `frontend/src/lib/markdownYuque.test.ts`.

**Supported** (verified by the corpus): headings (with a stable `id` for internal links and a TOC entry; duplicates get `-1`, `-2`), bold/italic/strikethrough, inline code, fenced code with a language label, tables, ordered/unordered and task lists, blockquotes, horizontal rules, links (HTTP/HTTPS/mailto/tel/anchor only), images, wiki links `[[Note|alias]]`, frontmatter block, `<details>` and the other safe raw HTML tags, Mermaid blocks, Yuque callouts `:::info`, `:::note`, `:::tips`, `:::success`, `:::warning`, `:::danger` (unknown types become a neutral callout; an unclosed block stays readable), and highlight `==text==` as `<mark>`.

**Not supported, by decision** (they remain visible as plain text, never executed): inline/block maths `$…$` and `$$…$$` (no maths renderer is bundled), footnotes `[^1]`, `[TOC]` as a generated list (use the Markdown outline pane), PlantUML/Flowchart blocks, and Yuque-specific board/spreadsheet/card objects (they are not Markdown). This is a Markdown subset, not a claim of full Yuque compatibility.

## Security

*View → Security (Code and Dependencies)* or the **Security** button in the status bar. Two views share the panel and keep their results when you switch.

### Code (offline static scan)

- **What it checks.** *Scan code* reads the project files (no network, no processes; dependencies, `vendor/`, `node_modules/`, tests and fixtures are skipped):
  - **Secrets** in any text file: AWS, GitHub, GitLab, Stripe, OpenAI/Anthropic, Slack and Google keys, JWTs, passwords in connection strings, private keys with a real PEM body, and random-looking strings assigned to credential names. Values are masked (first 4 characters only); dev defaults (`postgres`, `guest`), placeholders and label names such as `tokenKey` or `passwordField` are ignored.
  - **Go rules** from the AST (aliases resolved, generated files skipped): `InsecureSkipVerify`, TLS 1.0/1.1, MD5/SHA-1/DES/RC4, RSA keys under 2048 bits, plain HTTP URLs and `http.ListenAndServe`, SQL built with `fmt.Sprintf` or concatenation, `sh -c`/`cmd /C`/`powershell -Command` with a runtime command line, file paths from request input, archive entry names joined to a destination (zip slip), `gob` decoding of request bodies or connections, request bodies decoded without `http.MaxBytesReader`, world-writable modes (`0666`, `0777`, `os.ModePerm`).
- **Severity.** High (exploitable as written), Medium (risky in context), Low (hardening). Each finding shows why it matters and how to fix it, and opens its line in the editor.
- **Suppress with a reason.** A suppression always needs a written reason. From the panel it is saved in `.adomnia/security.json`; in the code, put `// adomnia:security-ignore <rule>: <reason>` on the line or the line above (a comment without a reason is ignored). Findings are matched by rule, file and the code of the line, not the line number, so they survive code moving.
- **Exposure.** In a trusted project each finding is checked against the workspace graph: one reachable from an HTTP route, a gRPC method or a consumed topic is marked *exposed*, listed first, and its detail names those entry points under *Reachable from*. Findings in code no entry point reaches say so.
- **Baseline.** *Save baseline* accepts the current findings in `.adomnia/security.json` (commit it): later scans show only new ones. *Clear baseline* brings them back. Suppressed and baselined findings stay visible with the filters.
- **Export for AI.** *Copy for AI*, *Save .md* and *Ask Copilot* export only the active findings with each rule's risk and fix. Secret values stay masked.

### Dependencies (govulncheck)

- **Scan.** *Scan with govulncheck* runs `govulncheck -json ./...` on the chosen Go module of a trusted project. It is on demand: govulncheck downloads the Go vulnerability database from vuln.go.dev (shown in *Settings → Network & Privacy* under **Vulnerability DB**; offline and air-gapped modes block it). Install govulncheck from *Go → Toolchains* if it is missing.
- **Priority from reachability.** The Go database rarely publishes CVSS scores, so findings are ranked by what govulncheck proves: **High · Called** (your code calls the vulnerable symbol), **Medium · Imported** (the package is imported, no call found), **Low · Required only** (the module is only in the build). A CVSS vector is shown when the advisory has one. Priority always has an icon and a label, never colour alone.
- **Detail.** Each finding shows ID and aliases (CVE, GHSA), summary and details, found → fixed version, vulnerable symbols, references and a link to the advisory.
- **Call paths and dependency path.** Up to five call paths per finding, from your function to the vulnerable symbol. Every step opens its source: project files in the editor, dependencies and the standard library read-only (resolved from `GOMODCACHE` and `GOROOT`). The dependency path is the shortest module chain from your module, read offline from `go mod graph`.
- **Upgrade preview.** The `go.mod` change (`require module old → fixed`, or the new indirect requirement) and the exact `go get module@fixed` command. *Upgrade…* asks for confirmation and runs it like the other dependency actions; standard library findings point to a Go toolchain upgrade instead.
- **Export for AI.** *Copy for AI*, *Save .md* and *Ask Copilot* produce a Markdown report (context, glossary, summary table, per-finding fix, call paths, dependency path). Locations are project-relative or bare file names, never absolute machine paths.

## SonarQube (optional)

- **Opt-in.** *View → SonarQube* (or the **Sonar** button in the status bar) is off until you enable it for the project. The server URL is the SonarQube instance (for example `http://localhost:9000`), **not** the microservice's HTTP/API URL: the scanner analyzes the local project folder open in Code Studio. Configure its SonarQube project key, sources (default `.`) and exclusions; `sonar-scanner` must be installed and is detected on the managed tools folder or the PATH (a custom path is accepted). Nothing is installed or started by adOmnia on its own.
- **Token.** The SonarQube token is kept in memory for the session only: it is never persisted and never sent back to the UI. Saving a scan without a token asks for it again after a restart.
- **Network.** The scan uploads the analysis to your server; adOmnia's **Offline mode** blocks it and the corporate proxy/CA apply. Every connection is recorded in *Network activity*.
- **Scan and import.** *Scan now* runs `sonar-scanner` on the trusted project and waits for the server's Compute Engine to finish processing the report (`.scannerwork/report-task.txt` → `/api/ce/task`, up to 3 minutes), then imports the open issues from `/api/issues/search` (at most 5,000, below the server's 10,000-result limit). Works with SonarQube 9.9 LTA, 10.x (including MQR severities HIGH/MEDIUM/LOW) and SonarCloud: the token is sent as Basic credentials, which every version accepts. If processing takes longer, use **Refresh** (which only reimports, without rescanning). Calls appear in *Settings → Network & Privacy* under **SonarQube**.
- **Issues.** Listed by severity with file:line navigation, a text filter, a severity filter and a *Security only* toggle; the header shows totals, security count and how many are hidden by the baseline.
- **Copy problems.** Copies every shown finding as `file:line [SEVERITY rule] message`, ordered from the most severe.
- **Resolve with AI.** Sends the findings grouped per file to the AI configured in *Settings → AI*, through the same preview-before-apply flow as *Fix with AI*: nothing is written without confirmation and the change is undoable.
- **Baseline.** *Save baseline* records the current findings in `.adomnia/sonar-baseline.json` (versionable with the project) so later scans show only new problems; *Clear baseline* removes it. Suppression keeps the file, rule and message, not the line, so it survives code moving.

## Language server activity

- **Always visible.** Starting, restarting, indexing or a gopls crash shows a small panel in the bottom-right of Code Studio with a spinner, elapsed time, the indexing message and percentage, and its own progress bar.
- **Force reload.** The panel's reload button (and *Go → Restart Language Server*) restarts gopls from scratch; **Log** opens the language-server log. On a crash the panel stays with the error and the same reload action.

## Crash recovery

- **Unsaved buffers.** Every dirty buffer is snapshotted about 750 ms after the last keystroke, outside the file and on this machine only (bbolt, one atomic transaction per write). The last three versions of each file are kept with their SHA-256: if the newest is corrupt, the previous one is used. The original file is never touched until you save.
- **Crash detection.** At start adOmnia writes `runtime.lock` (random instance id, PID, start time) and refreshes its heartbeat every 10 s; a clean shutdown removes it. A lock whose heartbeat stopped for more than 30 s means the previous run ended abnormally. The PID alone is never trusted, because the system can reuse it.
- **Restore after a crash.** Code Studio opens *adOmnia closed unexpectedly* with every recovered file, its time, `+added/−removed` lines and a status: *Safe to restore* (disk unchanged since the snapshot), *Already on disk*, *Conflict* (the file changed after the snapshot) or *File no longer exists*. Each file offers **Use Recovered**, **Keep Disk** and **Open Diff** (Disk Version ↔ Recovered Version); **Restore All**, **Review** and **Discard** act on all of them. Restored text opens as unsaved changes: nothing is written to disk until you save.
- **Session view.** Open tabs, the active file, the cursor position in each file, the editor split with its own tabs, layout, bookmarks and breakpoints are saved with the session (a couple of seconds after the cursor stops) and restored when the project reopens. Processes are never relaunched on their own; gopls alone restarts automatically after a crash (at most three times).
- **Interrupted runs.** A process supervisor, independent of the UI, records every run started from a run configuration and clears the list on a clean shutdown. After a crash the recovery dialog lists the runs that were still going: **Relaunch** starts the configuration again through the normal Run flow (trust and secrets are asked again), **Dismiss** forgets it. Each configuration has an *After a crash* policy: ask (default), never (for migrations and scripts with side effects) or relaunch automatically (only if you choose it, and only for a trusted project).
- **Storage and limits.** Snapshots stay in adOmnia's local store, isolated per project by a stable hash of its path, so they follow the project even when its Code Studio session is recreated. If the project folder is moved or renamed, opening it at the new location picks its snapshots up again: they are matched by the module path(s) in `go.mod`, and only when the old folder no longer exists. Snapshots older than 14 days are removed. If a snapshot cannot be written (disk full, permission denied, recovery space exhausted) a red bar warns that unsaved changes are not protected.

## Persistence and migrations

Code Studio stores metadata only. Source files stay where they are, and file contents are kept only in the recovery and local-history stores described below. All stores live in adOmnia's local bbolt database, in the `goide` bucket.

| Key | Contents | Schema |
| --- | --- | --- |
| `state` | Open sessions (project path, authorization, Code Studio workspace), recent projects, run configurations (Go, Make and Docker) without secret values, mirrored per-session layout (open tabs, active file, panes, navigation history, bookmarks, breakpoints), Code Studio workspaces, per-project and global toolchain settings (Go binary and variables; values with credentials in URLs are never written) | `version` 4 |
| `session-view:<id>` | One session layout (open tabs, active file, panes, navigation history, bookmarks, breakpoints) per session, written on every layout change: saving tabs or breakpoints never rewrites the other sessions. The `state` snapshot keeps mirroring the same layouts for stores without per-session keys and for downgrade. | — |
| `recovery` | Unsaved buffers, kept so that a crash or restart does not lose them. Up to 200 buffers of 4 MB each. | `version` 1 |
| `localHistory` | Previous versions of saved files: at most 20 per file, 2 MB per version, 32 MB in total, kept 14 days. `.env`, keys and certificates are never recorded. | `version` 1 |

Managed Go SDKs are stored under `<data>/goide/toolchains` and tools under `<data>/goide/tools`.

**Migrations run in memory when the state is read, and are saved on the next write:**

- **Version 1 → 2.** Recent projects are rebuilt from the open sessions.
- **Version 3 → 4.** Sessions without a Code Studio workspace move into the default workspace, *Main*, without losing any session.
- **Newer than supported.** A state saved by a newer adOmnia is refused rather than overwritten, so a downgrade cannot destroy it.
- **Unreadable state.** Code Studio starts empty and rebuilds the state on the next save; this state holds only metadata. An unreadable recovery store is discarded in the same way.
- **Transient read errors.** If the store is not ready yet, the load is retried on the next action instead of failing permanently.

Ownership of projects by separate windows is not persisted: after a restart every project belongs to the main window.

## Project settings and keymap (`.adomnia/settings.json`)

Settings live in two layers: the **user** settings (the Settings window, stored as JSON on this machine and exportable) and the **project** file `.adomnia/settings.json`, which wins key by key and is meant to be committed to Git. The project file has a schema: opening it in the editor gives autocompletion for every key and value, and unknown keys or invalid values are underlined and skipped — the rest of the file keeps working.

```json
{
  "format": "adomnia-settings",
  "version": 1,
  "editor": {
    "tabSize": 4,
    "softTabs": true,
    "fontSize": 14,
    "editorMode": "vim",
    "wordWrap": "on",
    "lineNumbers": "on",
    "fontLigatures": true,
    "stickyScroll": true
  },
  "keymap": {
    "preset": "goland",
    "bindings": {
      "file.save": { "key": "s", "mod": true, "when": "!input" },
      "code.rename": null
    }
  }
}
```

- **`editor`** applies to the IDE editors of this project and wins over `.editorconfig` and over the user settings. Only keys with a real effect exist in the schema.
- **`keymap`** layers over the user keymap: `preset` picks the base map (`goland`, `vscode`), `bindings` rebinds commands by id (autocompletion lists the real command ids) and `null` removes a shortcut.
- **`when`** limits a shortcut to a context: `editor`, `input`, `terminal`, `vim`, `emacs`, `vim.normal`, `vim.insert`, `vim.visual`, combined with `&&`, `||` and `!` — for example `editor && vim.normal` or `!input`. When the condition does not match, the shortcut falls through to the next layer (project → user → preset → default).
- The shortcuts dialog (`help.shortcuts`) edits the user layer; `.adomnia/settings.json` is the place for team-shared bindings and contexts. The old `adomnia.codestudio.keymap` browser key is migrated into the user settings once and kept up to date so a rollback loses nothing.

## Keyboard shortcuts

Code Studio follows the GoLand keymap. The table below is generated from the command registry that also drives the menus and the *Help → Keyboard Shortcuts* dialog. Editor-owned keys (for example Ctrl+Z and Ctrl+F) are handled by the editor. Ctrl+W closes the active editor tab, so *Extend Selection* is Shift+Alt+→.

**Keymaps and custom shortcuts.** *Help → Keyboard Shortcuts* switches between the **GoLand** (default) and **VS Code** keymaps, searches actions by name or by key (`ctrl shift f`), and lets you click any shortcut to record a new one, remove it or reset it. Shortcuts shared by two actions are flagged; the first available action wins. Choices are stored on this machine. *View → Vim Mode* / *Emacs Mode* turn on keyboard emulation in the editor (monaco-vim / monaco-emacs, loaded only when enabled). The table below lists the GoLand defaults.

**Settings** (*File → Settings…*, Ctrl+Alt+S) gathers every Code Studio preference in one searchable dialog: editor, save actions, gopls options, low-resource mode, plus links to keymap, toolchains, tool paths and Copilot.

**Search Everywhere** (Shift Shift) also finds tests and benchmarks (Enter runs them in the Test Explorer), run configurations (Enter runs them), adOmnia settings (Enter opens the right Settings section) and actions by shortcut; with an empty query it shows the recently used actions. Matching is fuzzy and ranked: prefix beats word starts, word starts beat substrings, and loose matches (a subsequence like `bld` for *Build*) are scored by contiguity and word starts, so `bui` finds *Build* before *Rebuild*. Actions you ran recently — from a keybinding, the menu or the palette — rank higher among the matches.

### File

| Action | Windows / Linux | macOS |
| --- | --- | --- |
| Settings… | Ctrl+Alt+S | ⌘⌥S |
| Open Project | Ctrl+O | ⌘O |
| Save | Ctrl+S | ⌘S |
| Save All | Ctrl+Shift+S | ⌘⇧S |
| Close Editor | Ctrl+W | ⌘W |
| Reopen Closed Tab | Ctrl+Shift+T | ⌘⇧T |

### Edit

| Action | Windows / Linux | macOS |
| --- | --- | --- |
| Undo | Ctrl+Z | ⌘Z |
| Redo | Ctrl+Shift+Z | ⌘⇧Z |
| Find | Ctrl+F | ⌘F |
| Replace | Ctrl+H | ⌘H |
| Go to Line | Ctrl+G | ⌘G |
| Toggle Line Comment | Ctrl+/ | ⌘/ |
| Duplicate Line or Selection | Ctrl+D | ⌘D |
| Delete Line | Ctrl+Y | ⌘Y |
| Move Line Up | Ctrl+Shift+ArrowUp | ⌘⇧ArrowUp |
| Move Line Down | Ctrl+Shift+ArrowDown | ⌘⇧ArrowDown |
| Add Caret at Next Occurrence | Alt+J | ⌥J |
| Select All Occurrences | Ctrl+Alt+Shift+J | ⌘⌥⇧J |
| Column Selection Mode | Alt+Shift+Insert | ⌥⇧Insert |
| Inline Assistant (on the selection) | Ctrl+Enter | ⌘Enter |

### View

| Action | Windows / Linux | macOS |
| --- | --- | --- |
| Go to File | Ctrl+P | ⌘P |
| Zoom In / Out / Reset | Ctrl+= / Ctrl+- / Ctrl+0 | ⌘= / ⌘- / ⌘0 |
| Zen Mode | Alt+Shift+Z | ⌥⇧Z |
| Maximize Editor (Hide All Tool Windows) | Ctrl+Shift+F12 | ⌘⇧F12 |
| Maximize Code Studio | Ctrl+Shift+F11 | ⌘⇧F11 |
| Project Pane | Alt+1 | ⌥1 |
| Project Overview Pane | Alt+7 | ⌥7 |
| Run / Problems Pane | Alt+4 | ⌥4 |
| Problems | Alt+6 | ⌥6 |
| Terminal | Alt+F12 | ⌥F12 |
| Tests | Alt+8 | ⌥8 |
| Performance Studio | Alt+0 | ⌥0 |
| Debug | Alt+5 | ⌥5 |
| Split Right | Ctrl+\ | ⌘\ |

### Navigate

| Action | Windows / Linux | macOS |
| --- | --- | --- |
| Search Everywhere | Shift Shift | Shift Shift |
| Declaration | Ctrl+B | ⌘B |
| Implementation(s) | Ctrl+Alt+B | ⌘⌥B |
| Super Method | Ctrl+U | ⌘U |
| Find Usages | Alt+F7 | ⌥F7 |
| Show Usages | Ctrl+Alt+F7 | ⌘⌥F7 |
| Quick Definition | Ctrl+Shift+I | ⌘⇧I |
| File Structure | Ctrl+F12 | ⌘F12 |
| Back | Alt+ArrowLeft | ⌥ArrowLeft |
| Forward | Alt+ArrowRight | ⌥ArrowRight |
| Toggle Bookmark | F11 | F11 |
| Bookmarks | Shift+F11 | ⇧F11 |
| Symbol in Workspace | Ctrl+T | ⌘T |
| Find in Files | Ctrl+Shift+F | ⌘⇧F |

### Code

| Action | Windows / Linux | macOS |
| --- | --- | --- |
| Code Completion | Ctrl+Space | ⌘Space |
| Parameter Info | Ctrl+Shift+Space | ⌘⇧Space |
| Quick Documentation | Ctrl+Q | ⌘Q |
| Type Info | Ctrl+Shift+P | ⌘⇧P |
| Show Context Actions | Alt+Enter | ⌥Enter |
| Implement Interface | Ctrl+I | ⌘I |
| Rename | Shift+F6 | ⇧F6 |
| Refactor This | Ctrl+Alt+Shift+T | ⌘⌥⇧T |
| Extract Variable | Ctrl+Alt+V | ⌘⌥V |
| Extract Constant | Ctrl+Alt+C | ⌘⌥C |
| Extract Function/Method | Ctrl+Alt+M | ⌘⌥M |
| Inline | Ctrl+Alt+N | ⌘⌥N |
| Move to New File | F6 | F6 |
| Move Symbol to Package (another package of the module; references, imports and tests rewritten, build checked before the preview) | Code menu | Code menu |
| Change Signature (reorder or remove parameters; gopls rewrites every call, preview first) | Ctrl+F6 | ⌘F6 |
| Reformat Code | Ctrl+Alt+L | ⌘⌥L |
| Optimize Imports | Ctrl+Alt+O | ⌘⌥O |
| Run Linter | Ctrl+Alt+Shift+L | ⌘⌥⇧L |

### Run

| Action | Windows / Linux | macOS |
| --- | --- | --- |
| Run | Ctrl+F5 | ⌘F5 |
| Debug | Shift+F9 | ⇧F9 |
| Build | Ctrl+Shift+B | ⌘⇧B |
| Build Current Package | Ctrl+F9 | ⌘F9 |
| Run Current Context | Ctrl+Shift+F10 | ⌘⇧F10 |
| Rerun Failed Tests | Ctrl+Alt+Shift+F10 | ⌘⌥⇧F10 |
| Build All (go build ./...) | Ctrl+Shift+F9 | ⌘⇧F9 |
| Test All (go test ./...) | Ctrl+Alt+F10 | ⌘⌥F10 |
| Stop | Shift+F5 | ⇧F5 |
| Restart | Ctrl+Shift+F5 | ⌘⇧F5 |
| Toggle Line Breakpoint | Ctrl+F8 | ⌘F8 |
| View Breakpoints | Ctrl+Shift+F8 | ⌘⇧F8 |
| Run to Cursor | Alt+F9 | ⌥F9 |
| Resume Program | F9 (also F5 while paused) | F9 (also F5) |
| Step Over | F8 (also F6, F10 while paused) | F8 (also F6, F10) |
| Step Into | F7 | F7 |
| Step Out | Shift+F8 | ⇧F8 |
| Stop Debugging | Ctrl+F2 | ⌘F2 |

### Git

| Action | Windows / Linux | macOS |
| --- | --- | --- |
| Commit | Ctrl+K | ⌘K |

Other mouse gestures: Ctrl+click (Cmd+click on macOS) goes to the declaration, Alt+click adds a cursor, Shift+Alt+drag selects a column, a click on a line number toggles a breakpoint, and a right-click on a line number edits it (condition, hit count, logpoint).


**Local replaces in go.mod.** Saving a go.mod with `replace example.com/lib => ../lib` comments out the other replace of the same module as `// adomnia-off: …` (Go accepts one replace per module) and restores it when the local replace is removed. Commits of a go.mod with a local replace show a warning, and pushes from adOmnia ask for confirmation while the pushed commits contain one.
**Reading dependency code from go.mod.** On a `require` (or `replace`) line of go.mod, *View code* opens the source of that module and shows it in the Project tree. Ctrl+click (Cmd+click on macOS) on the module path opens the same source. The source is resolved from the local `replace` folder, from another module of the project (go.work) or of a project imported in adOmnia, or from the Go module cache. Code of the project and of imported projects opens in the editor; module cache sources and replacement folders outside the project open read-only. A module that is not in the cache yet offers `go mod download <module>` first, and opens the code right after the download.

**Colours while gopls loads.** A Go file gets its function, method and type colours as soon as it opens, from a local reading of the code, also in a folder that is not trusted. gopls replaces them with the exact ones when it has loaded the workspace; the request waits for it (up to five minutes), so they arrive as soon as gopls is ready.

**External Libraries.** Under the project in the Project tree, a node lists the modules required by every go.mod of the project, direct ones first, with the installed version (a pseudo-version shows as commit and date). Expanding a module browses all of its folders and files, not only the Go sources. Opening a dependency file by any route (*View code*, Ctrl+click, Go to Definition) expands the tree to that file. Modules of the project itself stay in the tree above. The list reads go.mod and the module cache only: no process and no network, and it works before the folder is trusted once the Go SDK is detected. *Check for newer versions* (the arrow on the node, trusted projects) runs `go list -m -u -json all` through the configured Go proxy, also for modules without tags, and marks each module with `↑ version` or a check; local `replace` modules are not compared. A module missing from the cache offers *Download* in place.

## Performance and low-resource mode

- **Low resources** lives inside **Application resources** in the status bar, also reachable from View → Low-Resource Mode. It suspends AI assistants, Staticcheck/vulnerability analyses and expensive editor decorations; gopls and other language servers, completion, navigation, basic diagnostics, Run, Debug and terminals remain available. Click **Restore services** to restore the previous assistant enable flags and analysis settings, without restarting the application. Only the enable flags and analysis preferences are saved in `adomnia.codeStudio.lowResources.restore.v1`; credentials and chats are never copied. Failed restores retain the snapshot for retry. Exiting the earlier stop-all mode also clears its language-server stop flags; assistants disabled by that older version must be enabled individually because it did not save their prior state. Native process/RAM validation remains pending.
- **Low-Resource Mode** also pauses semantic highlighting, inlay and type hints, Code Vision, sticky scroll and lint on save. Your preferences are kept; a **Low-resource** badge in the status bar restores suspended services. **Low-Resource Mode on Battery** does the same only while a laptop runs on battery (Battery Status API, available in WebView2 on Windows; elsewhere it stays normal).
- gopls diagnostics are coalesced: at most one update per file every 150 ms, and at most 1000 diagnostics per file reach the UI (errors first).
- Large repositories, measured on Windows (2026-10-02, gopls v0.23.0, `gopls stats`): adOmnia itself (96 workspace packages, 950 with dependencies) loads in 5.4 s with a 430 MB heap; the opentelemetry-go-contrib monorepo through `go.work` (69 modules, 232 workspace packages, 1585 in total) loads in 3.7 s with a 255 MB heap once modules are cached. The first load of that monorepo took 50 s, mostly module downloads. Code Studio's own index (`TestLargeMonorepoStaysResponsive`, 40 modules / 4000 files): open ~80 ms, Quick Open ~40 ms, Find in Files ~0.5 s.
- **Find in Files, before and after ripgrep** (Windows 11, i7-14700KF, warm page cache, `BenchmarkSearchEngines`, synthetic tree of 12,000 files and 720,000 lines): the Go engine needs ~25–97 ms per search and ~85–90 MB of allocations; ripgrep needs ~45 ms in the streaming path (`--sort path` for the synchronous preview costs ~80 ms) and ~2.5 MB. The gain is memory and stability on large trees (the Go engine materialises every candidate); on small warm trees the two are comparable, which is why the Go engine remains as the fallback.
- The Run console draws the last 5000 lines; search and Copy console still use the full 4 MB buffer. Project folders with more than 500 entries show them in pages (**Show more**).
- A running test suite updates the Tests tree every 250 ms with only the tests that changed (`tests.updated` with `partial: true`; the first and last snapshots are complete, and the store merges by node id). On a 3000-test run one update went from 1.47 MB to under 100 KB of JSON (`BenchmarkPublishTick` / `BenchmarkPublishFull` in `internal/ide/testing`). Ticks without changes publish nothing; tree rows whose subtree did not change are not redrawn; flaky/benchmark histories are saved only when a run finishes.

## Platform verification

| Platform | Status |
| --- | --- |
| **Windows** | All automated suites pass with `-race`, real gopls and Delve, including process-tree cleanup, the ConPTY terminal and debugger orphan checks. `build.ps1` builds the Wails 3 executable. Manual checks in the running app are still open (M1–M31 in `mds/todo-ide.md`). |
| **Linux** | The automated suites run in CI (`go test -tags gtk3 ./...` on Ubuntu) and passed in the container used during development, including process-tree and PTY cleanup. Manual checks in a desktop session are still open. |
| **macOS** | The package cross-builds. No runtime verification yet. |

**Separate windows** (*File → Open Project in New Window*) are covered by automated tests only. They will be declared supported in the release notes once the manual check in a real window (M31) passes.

What each language can actually do — generated from the language registry, with the
verification state kept separate from the implementation — is in
[LANGUAGE-CAPABILITY-MATRIX.md](LANGUAGE-CAPABILITY-MATRIX.md). The reproducible
desktop steps (installer, updates, crash recovery, process cleanup) are in
[ACCEPTANCE-DESKTOP.md](ACCEPTANCE-DESKTOP.md).

## Dependency heatmap

*Architecture Explorer → Heatmap* shows, for every package of the project, its coupling (importers × imports), fan-in and fan-out, blast radius (packages that depend on it, directly or not) and number of functions. With a CPU or memory profile loaded in Performance Studio, each package also gets its inclusive share of the profile (time spent in the standard library counts for the project code that called it), packages are ranked by it, and the imports between project packages that no profiled call crossed are listed: candidates for dead or optional dependencies.

## API contract drift

*Architecture Explorer → Contracts* finds the project's OpenAPI file (`openapi.yaml`, `swagger.json`, `api.yml`… up to three folders deep) and compares it with the routes and the JSON request/response types the code really uses: routes served but not documented, operations documented but not implemented, fields present only in the code or only in the contract, different types, and request fields whose *required* differs. *API changes since* a branch, tag or commit analyzes that revision in a temporary Git worktree and lists new and removed operations and field changes; breaking ones are marked: removed operations, removed response fields, changed field types, request fields that are new and required or became required.

### Event contracts

The same tab compares messages. For every Kafka, NATS or AMQP producer and consumer, adOmnia reads the Go type passed to `json.Marshal`/`proto.Marshal` or decoded with `json.Unmarshal`/`proto.Unmarshal` in that function, and per topic lists the fields a consumer reads that no producer sends and the fields whose type differs (decoding fails). Avro schemas (`.avsc`) and JSON Schemas (`*.schema.json`) whose name matches the struct or the topic are checked too: Go fields not in the schema, different types, required schema fields the struct lacks. *Diff* adds how the produced messages changed since the chosen revision; removed fields and type changes are marked breaking for consumers not yet updated.

## Binary inspector

*Architecture Explorer → Binary* builds a `main` package (the folders of the entry points are suggested) into a temporary file — nothing is written to the project — and shows what the executable is made of: total size, size by package and the largest symbols (from `go tool nm`, each byte counted once and only for sections stored in the file), the files included with `//go:embed`, and the metadata Go records in every binary: Go version, main module, module versions with replacements, and build settings such as GOOS/GOARCH, CGO, `-ldflags`, `-tags` and the VCS revision. *Compare size with* builds the same package at a branch, tag or commit in a temporary Git worktree and lists how much each package grew or shrank.

## Why is this goroutine running?

When the program is paused, select a goroutine: its inspector shows *Why is this running?* — the HTTP route (from the handler on its stack) or the message topic (from a consumer) it serves, how long it has been alive (a lower bound: from the first pause that saw it), and, on *Inspect its context*, the `context.Context` held by its project frames walked through its parents (`timerCtx → cancelCtx → valueCtx`, with deadlines) and how it can be cancelled.

## Memory model helper

*Architecture Explorer → Memory model → At cursor* takes the function under the cursor and lists the synchronization it shares with the rest of its package, grouped by object: channels (send, receive, range, close), mutexes and RW mutexes, WaitGroups, `sync.Once`, atomics and the goroutines it starts. For each one it states the happens-before edges the Go memory model guarantees (a send happens before the matching receive completes, an Unlock before the next Lock, Done before Wait returns…) and flags common mistakes: a lock without an unlock in the same function, a channel only sent to or only received from, a channel closed in several places, and what an atomic does not synchronize. Every operation opens its line; *Explain with AI* puts the whole picture in the chat.

## Architecture rules and drift

*Architecture Explorer → Rules & drift* checks the code against `.adomnia/architecture.json` (*Create architecture rules* writes a template; commit it to share the rules). Package patterns are relative to the module (`internal/domain/...` is the folder and everything below, `*` one segment):

- `layers` and `allow`: which layer may import which (a layer missing from `allow` is unconstrained);
- `forbidden`: imports a package or a whole layer (`"from": "layer:domain"`) must not use, standard library and external modules included, with a reason;
- `domains` (with `shared`) and `services` (patterns on full package paths, e.g. modules): boundaries that must not be crossed;
- `databaseLayers` and `brokerLayers`: the only layers allowed to query tables or produce/consume messages;
- `noCycles`: import cycles between project packages (on by default).

Every violation opens the package or function that causes it. *Compare with* a branch, tag or commit checks that revision out in a temporary Git worktree, analyzes it with today's rules and lists the violations it introduced or fixed and the package imports added or removed since then. The worktree is removed afterwards.

## Workspace graph and change impact

Code Studio keeps a **Semantic Workspace Graph** of a trusted project: modules, packages, files, functions, methods, tests, interfaces with their implementations, HTTP routes, gRPC services, Kafka topics (producers and consumers), SQL tables and entry points. It is built from the Architecture Explorer model (go/packages with types, no code is run), saved under the adOmnia data folder (`goide/graphs`, never in the project) and reused until a `.go`, `go.mod` or `go.work` file changes.

**Code → Analyze Change Impact** opens the *Impact* tool window for the function under the cursor: direct and indirect callers (calls through an interface reach every implementation), the interface contracts it implements, the tests that reach it (**Run N tests** starts exactly those), routes, gRPC services, consumed topics and entry points that depend on it, what it calls, produces and queries, the modules involved, and a low/medium/high risk with its reasons. *impact* on a row moves the analysis there; **Ask AI** opens the chat with the analysis as a draft.

The analysis also lists the environment variables (`os.Getenv`, `os.LookupEnv`) and configuration keys (viper, koanf getters) the function reads; *impact* on one of them shows every function that reads it, their callers and the tests that reach them.

Compose services are part of the graph too: the analysis names the services whose build compiles an entry point that reaches the code (the build context or Dockerfile folder contains that `main`).

When adOmnia has received OpenTelemetry spans (Observability → Traces, live or a loaded trace), the target, its callers and the routes show how they behaved at runtime: calls, p95 and errors.

From the list you can verify the change at once: *Send* on a route opens its request in the API Workspace (reusing a saved one when it exists) and sends it, *Open all in API* puts every impacted route in an `Impact: …` collection, *Run* starts an impacted `main` and *Up* starts the compose service that runs it.

*Used by other modules* lists callers from other modules of the workspace: the code is a public contract and the risk goes up. The *Risk* view scores every function of the project and ranks packages by their high-risk functions; click one to analyze it.

*Map* draws the same analysis as a picture: what reaches the changed code above it, following the real call paths, and what it touches below. Click a box to open the code, Alt+click to analyze that element.

Once the graph is built, **Search Everywhere** (Shift Shift) lists its routes, gRPC methods, topics, tables, env vars, config keys, compose services, dependencies and DTOs under *Project graph*; Enter opens the place and the Impact of that element.

On a `require` line of go.mod the analysis is about the dependency: the packages that import it, their functions and tests, and the modules that require it. A *Why is it here?* box adds the import chain from `go mod why -m`, the module's inclusive share of the profile loaded in Performance Studio, its bytes in the binary last inspected in *Architecture → Binary*, and its vulnerabilities from the last scan. Local modules (go.work or a `replace` to a project folder) work the same way.

With the cursor on a request or response type (a struct a route decodes or encodes as JSON), the analysis is about the contract: the types that contain it, the routes that read or return it, their handlers with every caller, and the tests that reach them.

Every chat message (Claude Code, milk, Copilot) with the project switch on also carries this neighbourhood for the function under the cursor, redacted and bounded like the rest of the context; if the graph is not ready within 4 seconds the message goes without it. It also carries the runtime picture of the active file when adOmnia has observed it: the OpenTelemetry spans started there (calls, p50/p95, errors), the hot lines of the last CPU or allocation profile, and the recent logs of the running service with errors first.

## Claude Code

Claude Code is the third chat next to Copilot and milk (right tool stripe, **Tools → Open Claude Code**). It reuses milk's ACP client (`internal/milk`); `internal/claudecode` only says how to start it: `claude-agent-acp` from PATH, or `npx --yes @agentclientprotocol/claude-agent-acp@<pinned>` (Node.js 22+; the first start downloads it, later starts use npm's cache). It is off until enabled in its settings (`claude-code.json` in the adOmnia data folder). It uses the account of the `claude` CLI; **Use my Claude login, ignore ANTHROPIC_API_KEY** removes that variable from the adapter's environment so a Pro/Max plan is used instead of a key. Claude Code runs its own tools in the project folder and asks before writes and commands (Allow/Deny in the chat, denied after 90 s); **Approve every tool call** skips the question. Same context switches, detachment and AI policy as milk.

**MCP servers for agents.** Claude Code (standard ACP) and milk (v0.7 and later) get MCP servers in `session/new`. The project AI policy wins over the configured list: with `.adomnia/ai-policy.json` set to `off` no server is sent at all, and with `local-only` only stdio servers are sent (HTTP servers are remote endpoints). *Context servers (MCP)* in the milk settings keeps one list for all agents (`acp-mcp-servers.json` in the adOmnia data folder; stdio `command`/`args`/`env` or HTTP `url`/`headers`); a change applies to new chats. adOmnia also adds its own server, `adomnia mcp <project folder>` (the same executable, stdio), unless you define a server named `adomnia` or untick *Give the agent adOmnia's collections and mock server (MCP)* in that agent's settings (`disableBuiltinMcp`). The project folder is also the default **workspace** of the OSGi tools, so an agent talks to the same target platform and bundles the IDE shows; `--workspace <path>` overrides it and `--write` (or `ADOMNIA_MCP_WRITE=1`) enables edits, which are off by default. Tools: `collection_list_requests` and `collection_run` (optional `collection`, `folder`, `env`, `vars`; the folder needs a `collection.json`, so export the collection first), and `mock_start` / `mock_status` / `mock_hits` / `mock_clear_hits` / `mock_stop`; the mock runs inside that MCP process, not in the open adOmnia window, so the agent can check what its code sent without touching your own mock. For large OSGi/PDE workspaces: `osgi_workspace` (overview and counts), `osgi_bundles` (state, Activator, start level, filters, paging), `osgi_bundle` (manifest, wiring, diagnostics, impact, focused graph), `osgi_search`, `osgi_impact` (bundle or class), `osgi_diagnose`, `osgi_resolve` (any MANIFEST.MF or bundle against the active target), `osgi_target` (active target and comparison), `osgi_runtime_start` / `osgi_runtime_snapshot` / `osgi_runtime_stop` (real ACTIVE states, activation order, services and Equinox diagnostics from the running framework), and `workspace_overview` / `workspace_find_files` so the agent can orient itself in a large project; with `--write` also `osgi_set_target`, `osgi_manifest_set`, `osgi_manifest_requirement` (fix an unresolved import without touching the other headers), `osgi_import_plugins`, `osgi_add_target_jars`; `workspace_read_file`, `workspace_write_file` (atomic, SHA-256 conflict check, inside the project only) and `workspace_list_files` cover the rest of the edit loop. The agent can also build: `project_build_plan` detects the build units of the project with the same language adapters as the IDE (Gradle, Maven, Go, Cargo, npm/pnpm/yarn, …) and returns the exact command each one would run, with `runnable: false` and the reason when the tool is missing; `project_build` runs them (or only the unit matching `unit`) with the project wrapper (`gradlew`, `mvnw`) preferred over the tool on PATH, `task` replacing the arguments of a command build (`clean build`) and `timeoutSeconds` per unit (default 900, max 3600), returning status, exit code, duration and the tail of the output; nothing is downloaded. All of it reads/writes the folder directly: the desktop app does not have to be open. An agent started from a terminal outside adOmnia uses the same server — for Claude Code: `claude mcp add adomnia -s user -- "C:\path\to\adomnia.exe" mcp "C:\path\to\project" --write` (drop `--write` for read-only); Claude Desktop takes the same command and args in `claude_desktop_config.json`.

**Review agent changes.** Before each milk or Claude Code turn adOmnia keeps an in-memory copy of the project's text files; when the turn ends it compares the disk with that copy. Files the agent created, modified or deleted appear above the chat box (*N files changed by the agent · Review*) and in **Tools → Review Agent Changes…**. The review dialog lists the files with added/removed line counts and shows each change as a block: **Accept** keeps it, **Reject** puts those lines back as they were before the agent. **Accept file** / **Reject file** decide a whole file (rejecting a file the agent created deletes it; rejecting a deleted file recreates it), **Accept all** / **Reject all** the whole turn. Later turns add to the same review and keep the original version of files not reviewed yet. A rejected block is written only if the file is still the one shown: if it changed in the meantime the review refreshes instead of overwriting it, and editors with unsaved changes keep their buffer. Limits: folders such as `.git`, `node_modules`, `vendor`, `dist` and `target` are not tracked; binary files and files over 1 MB can only be accepted (undo them with Git or Local History); projects with more than 20,000 files or 64 MB of text show a notice instead of a review; edits you save yourself during a turn are counted as the agent's; the review lives in memory and is lost when adOmnia closes.

**Agent tool permissions by category.** In the milk and Claude Code settings, *Tool permissions* sets a rule per category: Read (read, search), Write (edit, delete, move), Shell (execute), Network (fetch), Other. Ask is the default; Allow and Deny decide without asking, and a Deny also wins over *Approve every tool call without asking*. Permission prompts show their category, and a decision taken by a rule is published and recorded in the Agent Task timeline (a denied permission stops the automatic re-verification like a manual denial). **Settings → Agent permissions** adds rules for the open project, applied to every agent (milk, Claude Code, Pi) in that project and in its task worktrees: a Deny at either level (agent or project) wins, then an Allow. Project rules are kept in `agent-project-permissions.json` in the adOmnia data folder, never in the repository (a committed Allow would grant it to whoever clones the project), another project does not inherit them, and revoking the project's trust clears them.

**Agent tasks: isolated workspace, verifications and evidence.** *Tools → Agent Tasks* assigns deliberate work to milk, Claude Code or Pi. A task is the unit: objective, completion criteria, declared paths, the approved context preview and every attempt, and it is saved locally (the 200 most recently updated tasks; export writes the full history as JSON).

- **Isolated workspace.** *Create workspace* creates a Git worktree from the commit, branch or tag you type (`HEAD` by default), with a new branch `adomnia/<task id>`, stored under `<data>/code-studio/worktrees/<task id>` and registered by `git worktree add`. The agent then runs with that folder as its working directory, so the project's working tree and its local changes are never touched; local changes are not copied into the worktree either. The task panel shows repository, branch, starting commit, folder and state. On startup the saved associations are reconciled with `git worktree list`: a worktree removed outside adOmnia becomes *missing* with a notice and nothing is deleted. *Remove* runs `git worktree remove` without `--force`, so uncommitted work blocks the removal instead of being discarded, and no task can be removed while it is running. Tasks with different working folders may run in parallel; two tasks on the same folder are refused. Without a workspace the agent writes in the project's working tree (one such task at a time per project).
- **Verifications run by adOmnia.** A task can carry up to 20 verifications: a language test (`go test`, generic through the language registry, optional `-run` filter and coverage) or an HTTP request (method, loopback URL, headers, body, expected status, timeout). *Run* or *Run all* executes them on the current workspace content; results are **evidence**, not agent claims: outcome, command, measured content fingerprint (SHA-256 of `git diff` + porcelain status, with the changed-file count), environment, exit code or HTTP status, duration, a bounded and redacted log and observations. A check that cannot run (no adapter, tool missing, timeout, remote host without approval) is recorded as *error* or *not run*, never as passed. An HTTP request is sent only to a loopback host unless the verification explicitly approves a remote host.
- **Local changes are declared, never copied silently.** Before the workspace is created the panel shows how many files of the project are modified or untracked. By default the worktree contains only the chosen commit; starting from `HEAD` you can tick *Include the modified tracked files*, which applies the project's `git diff --binary HEAD` to the worktree (untracked files are not copied). The project working tree is not touched either way, and the task records how many files were included.
- **Start the service before the request.** An HTTP request verification can name one of the project's run configurations (*Start before the request*, available while the project is open in Code Studio). adOmnia saves a snapshot of it with the verification and, at every run, starts it in the task workspace through a hidden temporary session that inherits the project's trust and is never saved, waits until the request's port accepts connections (default 60 s, up to 300 s), sends the request, then stops every process and closes the session. The evidence records the service command, its time to become ready and the last 16 KiB of its output. A service that exits or never accepts connections is a failed verification with its output, never a pass. Compound configurations and configurations with secret values cannot be used yet.
- **Open the workspace in Code Studio.** *Open in Code Studio* opens the task worktree as a project, so the terminal, Run, Test, Debug and the language servers work in that folder. A worktree under the managed folder inherits the trust of the project it was created from at every open; the inherited trust is never saved, so revoking the project also stops it for the worktree.
- **Compare and integrate.** In the workspace section, *Compare* lists the files the task changed since its starting commit, how many commits the project's current branch received meanwhile, the files changed on both sides (likely conflicts) and the files with uncommitted changes in the project, plus how many verifications passed on this exact content (same fingerprint). *Check* runs `git apply --3way --check` without changing anything; *Integrate into <branch>* applies the workspace (edits, commits and new files; the mirrored AI policy never travels back) with a 3-way merge and stages it. Nothing is committed: conflicts stay with their markers for the Git panel, and the task records the integration (branch, head, fingerprint, files, conflicts).
- **Page verifications.** A *Page (headless browser)* verification opens a loopback URL (optionally after starting the workspace service) in a separate headless Chromium/Edge with an empty, temporary profile, never in the app's WebView. It waits the settle time, then records a PNG screenshot (kept in the app data `evidence` folder, never in the project; *Show screenshot* in the evidence), the page title, uncaught errors, rejected promises and `console.error`, and the requests with the failed ones. A JavaScript error or a document status ≥ 400 fails the verification. Correction prompts carry text only and say the screenshot was not sent.
- **What the request touched.** An HTTP verification records the calls the adOmnia mock server received while it ran (method, path, matched endpoint and response, status), or says *not collected* when the mock server was stopped. When the verification started the service, the first stack trace found in its output (Go, Java, Python, Rust, Node) is added to the evidence. *Watch topics* (Kafka, local `host:port` brokers unless remote hosts are approved, no SASL/TLS) adds the messages produced on those topics while the verification ran: adOmnia notes where each partition ends before the request and reads only what came after (up to 50, the rest counted); an unreachable broker reads *not collected*, never *0 messages*. *Watch database queries* picks a saved PostgreSQL connection of the Database panel (only its id reaches the verification; credentials stay in Go): adOmnia reads `pg_stat_statements` before and after the request and records the normalized statements that ran meanwhile, with their call counts (up to 30). The extension counts every client of that database, not only the service. Another driver, or the extension not enabled, reads *not collected*.
- **Correction with the selected evidence.** Select the results to send and press *Ask for correction*: a new attempt reuses the task's approved context and receives the task intent, objective, criteria, the selected evidence with its command and log, and an optional instruction. The attempt records which attempt it corrects and which evidence it used. When it finishes, adOmnia re-runs exactly those verifications on the new content; the earlier failure stays in the history. The agent cannot mark a task verified by replying. Consecutive corrections are capped per task (*Execution limits → Consecutive corrections*, default 3, 1–10): at the limit the button is disabled with the reason and the decision goes back to the user; a normal run of the task starts a new chain. The loop also stops by itself: a correction is refused when a selected verification has passed and then failed again twice (the corrections are going in circles), and the automatic re-run is skipped when a permission was denied or timed out during the correction attempt; the attempt's timeline says why.
- **Comment on the diff and ask for a correction.** In *Review changes* of a task, click a line number to comment on that line, Shift+click to extend the range, on the agent version or on the version before it. *Add comment* keeps it on the task; *Add and ask for correction* (or *Ask for correction (n)* in the side panel for every open comment) sends a correction whose prompt carries file, side, lines, the commented text and the comment; the confirm lists what will be sent. A comment goes *open → sent → re-review the new revision → resolved* (or reopened), and remembers the attempt it commented and the correction that received it. *Side by side* switches the diff to two columns. A file the agent moved without changing it is shown once as a rename (`R`, with its previous path); accepting or rejecting it applies to both paths. Rejecting a file or a block is disabled while the file has unsaved changes in the editor.
- **Review next to the evidence.** *Review changes* opens the existing diff review on the task's workspace (or the project when there is none), and the evidence panel beside the file list shows the task's verifications with outcome, command and log. Accepting a change only updates the review, never commits, pushes or merges.
- **Plan with verified steps.** The *Plan* section splits a task into steps (title, goal, files expected to change, the verifications that complete it, the earlier steps it depends on). Each save is a revision (the last 20 are kept) and must be approved before any step runs. *Run* shows the exact text the agent receives (objective, criteria, completed steps, the step itself; no file is attached) and starts an attempt linked to the step. When the attempt finishes the step's verifications run on the new content: all passed → completed, otherwise failed. A step without verifications waits in *To verify* until you *Confirm* it, and is marked as confirmed without verification. Stop cancels the step; a step running when adOmnia restarted becomes failed and nothing re-runs by itself. A completed step can be committed on the task branch (*Commit* shows the files, branch and message first); it is refused while another step's uncommitted changes are mixed in, and the project branch is never touched. Evidence fingerprints depend only on content, so committing does not invalidate the evidence of the same content.
- **Acceptance scenarios.** A scenario is a requirement versioned with the code in `.adomnia/acceptance/<id>.json` (format: `docs/architecture/adr-0001-acceptance-scenarios.md`): ID, title, status, description, explicit links to routes (`METHOD /path`) and files, and criteria, each with an optional check (HTTP request or language test). The task's *Acceptance scenarios* section lists the project's scenarios, creates new ones and *Add to task* turns the checks into task verifications linked to the scenario and criterion, so running them records the usual evidence; the scenario shows the latest outcome. A broken scenario file is reported and skipped. The criteria of the scenarios added to a task are included in the step and correction prompts, within the task's context limit. When the task workspace changes a file linked to a scenario, the scenario is marked *touched by this change* with *Re-run* for its verifications; scenario files are never modified.
- **Pull request draft.** *Pull request → Draft from evidence* builds an editable title and Markdown description from the task: objective, criteria, plan steps (steps confirmed without verification are said so), the latest outcome of every verification with its scenario and criterion, a *Not verified* list, and the task branch and starting commit. *Copy* puts it on the clipboard; adOmnia never pushes or opens the pull request.
- **Trust and limits.** Creating a workspace, starting a task or running a verification requires a project the user already trusted for tooling; otherwise the action is refused with the reason. A stop cancels the attempt; evidence already recorded stays. The first increment covers language tests and HTTP requests: running the project with a saved Run configuration (ports and processes attributed to the attempt), database/broker/mock observations, browser screenshots, line comments on the diff, plans with per-step verification and integration into the destination branch are not implemented yet. Revoking a project's trust stops its tasks too: the running attempt, the verifications in progress (and the service a verification started) and any pending automatic re-run.


**Company backends (Bedrock, Vertex AI, Azure AI Foundry, LLM gateways).** Configure them as for Claude Code itself: adOmnia does not duplicate that setup. The adapter loads `~/.claude/settings.json` (or `CLAUDE_CONFIG_DIR`), the project's `.claude/settings.json` and `.claude/settings.local.json`, and the IT-managed `managed-settings.json`, including their `env` blocks (`CLAUDE_CODE_USE_BEDROCK`, `AWS_REGION`, `AWS_PROFILE`, `ANTHROPIC_MODEL`…), `model`, `apiKeyHelper` and `awsAuthRefresh`. The adapter chooses the model from its own environment, so adOmnia copies `ANTHROPIC_MODEL` and `ANTHROPIC_CUSTOM_MODEL_OPTION` from those `env` blocks (managed > local > project > user) into it and relaunches Claude Code when the active project asks for a different one. The chat header shows the backend Claude Code reports and the model that answered; **Configuration** in the settings dialog shows provider, model, region, AWS profile, endpoint host, credential helpers, the files read and what is missing (for example Bedrock without `AWS_REGION`). Secret values are never shown, only that they are set.

## GitHub Copilot

**Editor context in milk, Claude Code and Copilot.** Sending an ordinary chat message attaches the active file path and its live buffer, including unsaved edits, when the file switch is enabled. Project context adds a bounded file index, not every file's contents. The question remains readable in the conversation and attachment labels identify what was included. milk has file/project switches; its slash commands remain commands. Detached milk follows active-file updates from its project window. Both chats prepare source context in that owner, apply `.adomnia/aiignore`, project AI policy and inline-secret redaction, and state explicitly when the current file is unavailable or excluded. Copilot source attachment does not depend on its language server already knowing the document. File/selection/project options are shared across detachment; selection capture is available in the editor's own window.

Code Studio integrates GitHub Copilot through the official **GitHub Copilot Language Server** (`@github/copilot-language-server`). The UI is adOmnia's own, the language server is only the engine. gopls stays the semantic engine (types, diagnostics, completion, navigation, refactoring); Copilot adds the generative layer on top.

**Turn it on.** *Tools → GitHub Copilot…* or the Copilot item in the status bar. Copilot is off until you enable it, and nothing is downloaded on its own: *Install* downloads the native language server for your platform from the npm registry and refuses it unless its SHA-512 matches the integrity npm publishes. A custom binary path is also accepted.

**Accounts: GitHub.com, Enterprise Cloud and Enterprise Server.** Nothing assumes `github.com`. Each account is a profile with a name and a host: `github.com`, `company.ghe.com` (Enterprise Cloud with data residency) or your own host (Enterprise Server). For enterprise hosts the language server is configured with `github-enterprise.uri` before sign-in. Sign-in uses GitHub's device flow on that host: adOmnia shows the code, copies it to the clipboard and opens the host's page. A project can be bound to an account (*Account for this project*), so company code never uses the personal account by mistake; switching to a project bound to another account restarts the language server on that account. The status bar always shows user **and host**.

**Ghost text.** Suggestions appear as you type in any editable file: **Tab** accepts, **Esc** dismisses, **Ctrl+→** accepts word by word, **Alt+]** / **Alt+[** browse alternatives. Every keystroke cancels the previous request (`$/cancelRequest`), and a suggestion computed on an older buffer is discarded. *Tools → Toggle Copilot Inline Completions* turns them off without disabling Copilot.

**Ask chat.** *Tools → Open Copilot Chat* (or the **AI Assistant** button on the right tool stripe) opens a per-project conversation. The message can include the current file, the live Monaco selection and a filtered workspace manifest. Only the active buffer and explicit selection include source text; workspace context is a bounded path manifest. Built-in secret exclusions, text redaction and `.adomnia/aiignore` apply before context reaches the language server. Replies stream into the pane, **Stop** cancels the active JSON-RPC request, and **New Chat** destroys the server conversation. Chat history is session-only and never written to the project.

**Context pane.** The *Context* tab of the right column (next to Structure, Alt+7) follows the cursor and shows what that code is in the running system: the HTTP/gRPC route it registers or serves with the last live requests to it, the SQL it runs with the statements the Live Session captured, the Kafka topics it produces or consumes with the messages seen, the test around the cursor and its last result, the interface declared on the line and its implementations (or the interfaces a type implements), the goroutines created on a `go` line while the debugger is paused, a `go.mod` dependency with the packages that import it, the problems of the line and its Runtime Lens numbers. It reuses the architecture analysis of the project, running it once (go/packages) only when the project is trusted for tooling.

**Right assistant tool window.** One **AI Assistant** button on the right tool stripe (and *Tools → Open AI Assistant*, Alt+2) opens the AI hub in the same right column as Structure and Project: a tab per provider (Copilot, milk, Claude Code) with its own status dot — ready, starting, not responding or unavailable — and the classified startup diagnostic as the tooltip. The button reopens the provider you used last, remembered across restarts; *Tools → Open Copilot Chat / Open milk / Open Claude Code* still open that exact provider. The three per-provider chat panes, their detachable tool windows and their settings dialogs are unchanged. The chat headers keep their quick model switch: Copilot lists the models available to the signed-in account and starts a clean conversation after a change. **AI di a0** stays a separate choice in the same column; its header switches cached or custom model IDs after live verification, without opening Settings, and it keeps its API-workspace actions. The former global floating launcher and popup no longer exist.

**Network.** A company proxy (with TLS verification on by default) and a company CA bundle (PEM, added to the system trust store through `NODE_EXTRA_CA_CERTS`) can be set in the dialog. TLS verification is never disabled.

**Privacy and data.** Your workspace stays local. When Copilot is on, the open file and nearby code are sent to the GitHub host of the selected account. `.env`, `.env.*`, keys and certificates (`*.pem`, `*.key`, `*.p12`, `*.jks`…), SSH/AWS/GnuPG folders, `secrets/**` and every pattern in the project's `.adomnia/aiignore` (one glob per line, `dir/**` for folders) are never sent. Recognized tokens (cloud keys, JWTs, private keys, passwords in connection strings and sensitive assignments) are masked in the synchronized buffer and in chat context before they reach the language server, including unsaved text; the mask keeps the buffer byte length, line breaks and UTF-16 width so completion positions stay valid. adOmnia has no telemetry and asks the language server to turn its telemetry off. The GitHub token is kept by the language server in its own credential store; adOmnia's `copilot.json` holds only profiles, hosts, bindings and network settings.

**AI policy and external agents.** `.adomnia/ai-policy.json` is the hard boundary: `off` blocks every agent (Copilot, milk, Claude Code, OpenCode) from starting a session, and `local-only` permits only local models (Copilot is remote; milk and Claude Code may use remote providers; OpenCode is restricted to a local Ollama endpoint). `.adomnia/aiignore` and the built-in secret patterns filter the context adOmnia prepares for those agents and the buffers Copilot synchronizes. They are not an operating-system sandbox: milk, Claude Code and OpenCode spawn their own process, run their own file tools and can read any file that process can open. ACP exposes no per-file read restriction that adOmnia can impose today, so the agent chat shows a notice when the project has an aiignore. To stop an agent from reading the project, set the policy to `off`, deny its tool calls in the chat, or run it without access to the folder; aiignore makes the exclusion explicit and protects what adOmnia sends, not an agent that reads around it.

**Resilience.** If the language server crashes it restarts after 1, 2, 5 and 10 seconds; after that Copilot pauses with *Restart* and *Show logs*. gopls, the debugger, Git, the terminal and the rest of Code Studio keep working whether Copilot is on, off or failing.

Edit and Agent modes with adOmnia tools (Go, debugger, API Workspace, databases, Kafka, Git) are the next phases; see `mds/todo-ide.md`. Ask chat is implemented and automatically tested, with its real-account manual check still open.

## Web projects and Live Preview

Code Studio also opens static sites, React/Vite apps and Node.js projects: JavaScript/TypeScript (JSX/TSX), HTML, CSS and JSON get their standard language servers, and **Go Live** (status bar, `Alt+L`, ▶ Run in a web-only project, *Open with Live Preview* on an HTML file) starts the right server and shows the real page in a Live Preview next to the editor (split, tab, panel or native window). Nothing runs in an untrusted project, installs always ask first, servers listen on `127.0.0.1` only, and stopping, closing the project or quitting frees every process. Go workflows are unchanged. Full reference: [LIVE-PREVIEW.md](LIVE-PREVIEW.md).

## Known limits

- Push, pull, merge, branches, stash and pull requests live in the **Git** tool window of the IDE (*Git → Open Project Git Tool Window*); rebase and drag-and-drop cherry-pick are not exposed in V1. Conflicts can be resolved in Code Studio too: *Git → Resolve Conflicts…* (or *conflict · resolve…* in the Commit dialog) opens the three-way editor — base, ours and theirs side by side, an editable result, and for each conflict block *Ours*, *Theirs*, *Both* or *Base*; saving writes and stages the file, then Continue, Skip or Abort finish the merge, rebase or cherry-pick. Other version control systems are not supported.
- Plugins receive read-only Code Studio events (contract v1) and no commands.
- HTTP route prefixes are resolved only within the same file for the *Open in API Client* CodeLens.
- Remote debugging needs the same source paths on both sides for breakpoints to bind.
- Set next statement is not available (Delve has no DAP `goto`); Run to Cursor covers moving forward.
- Refactorings are the code actions gopls offers; nothing is simulated with text replacement.
- Ctrl+click on an undefined symbol has no target; use *Fix with AI* or the gopls quick fixes.

## Project tree, terminal and AI fixes

- **Active directory pin.** Above the tree, a pinned breadcrumb names the directory that owns the active editor file (`project / path / file`). The directory and its ancestors are tinted in the tree, their folders expand automatically, and clicking the bar scrolls to the active file. It follows the active document, so switching tabs in a workspace with several repositories always shows which project and directory are in use without hunting through parallel trees.
- **Project tree context menu** (files, folders and the project root), in this order: Open and Open in Split (right/down); New Go File / File / Folder; Cut (Ctrl+X), Copy (Ctrl+C) and Paste (Ctrl+V), which copy or move files and folders inside the project; Copy Path/Reference (absolute path Ctrl+Shift+C, path from project root Ctrl+Alt+Shift+C, file or folder name, Go import path); for Go files, Find Usages, Inspect Code, Refactor This, Move to New File, bookmarks, Reformat Code and Optimize Imports; Rename or move (Shift+F6 or F2; type a path with `/` to move), Duplicate, Delete (Delete key; always confirmed, and the text of deleted files is kept in Local History); **Reload from Disk** always re-reads a file and asks before discarding unsaved text, while **Refresh Folder / Project** re-reads the loaded tree branch and marks dirty tabs for Reload / Keep / Compare without discarding them; Find in Folder; Go Package (test, test with coverage, build, vet, go generate on the package of the folder or file), plus Run / Debug Current Configuration; Open In File Explorer or Terminal (a new terminal in that folder); Local History and Git (file history, blame) for files. Folder commands use `./folder/...` (or `./...` at the module root), so tests and coverage include descendant packages. The Test Explorer keeps the real exit code and up to 64 KB of compiler diagnostics; an empty project coverage profile is reported as an error instead of 0.0%. Paste never overwrites: when the name is taken it picks `name_copy`. A cut item is dimmed until pasted. Operations stay inside the project; files with unsaved changes must be saved or discarded before moving them. On macOS, Cmd replaces Ctrl.
- **Terminal profiles**: the arrow next to `+` lists the shells found on the machine — PowerShell 7, Windows PowerShell, Command Prompt, Git Bash and every WSL distribution (e.g. Ubuntu) on Windows; `$SHELL`, bash, zsh and fish on Linux/macOS. The chosen shell becomes the default for `+`. The UI can only start detected profiles, never an arbitrary executable.
- **Terminals come back**: reopening a project reopens its terminals with the same name, shell and folder. Only that metadata is kept (per project, in local storage); output and processes are not, and the shells start only on a trusted project when the Terminal tab opens.
- **Connected workspaces come back**: Database Studio restores query tabs, the active query, row limit and timeout. Broker Studio restores the active protocol, saved profile and Kafka resource tab. Connections remain stopped until you explicitly connect; persisted broker profiles keep the existing session-only/Vault secret boundary.
- **Terminal tools**: double-click a tab to rename it; **Split** shows two terminals side by side (clicking the right-hand tab swaps sides). **Ctrl+click** on `file.go:12:5` or on a stack-trace frame (`/path/main.go:12 +0x1d`) opens the file in the project, GOROOT or the module cache. **Ctrl+F** finds in the scrollback; **Copy output** copies the buffer as plain text, without colors or control codes. **History** lists the last 50 commands typed in this project (stored locally; commands that mention tokens, passwords or keys are never saved); picking one types it into the shell without pressing Enter. Typing `go test …` offers **Run in Test Explorer** with the same packages and `-run`/`-bench`/`-race`/`-cover`/`-tags`. Limits: commands edited with arrows or Tab completion are not recorded, a path split across wrapped lines is not clickable, and the Test Explorer uses the folder the terminal was opened in, not a later `cd`.
- **Resolve all with AI** (Problems pane, with an AI provider enabled in Settings → AI): one request per file with errors or warnings (up to 10 files), then a single change preview; nothing is written until you apply it. The file contents are sent to the configured provider.
- **Code → everything**: CodeLens above SQL tables, broker topics, gRPC service registrations and WebSocket endpoints open them in Database Studio, Broker Studio, the gRPC client (with reflection) and the WebSocket client.
- **Layout**: Code Studio opens maximized; the adOmnia logo in the top-left corner returns to the hub. The button next to Save maximizes the editor alone (Ctrl+Shift+F12).


Detached tool views reserve no space in the IDE: the code and remaining tools expand automatically; bringing a tool back restores its docked area.


### Resource monitor and gopls lifecycle (2026-10-11)

The bottom-left application status bar shows live RAM (resident memory) and CPU instead of the last API response while Code Studio is selected. Click it to inspect the application and its descendant processes, language-server PIDs and associated project paths. Samples refresh every two seconds while the window is visible; CPU is a delta normalized to logical CPU count, and the first sample is unknown. Resident memory sums may include shared pages; this is process memory, not only the Go heap. No measurements are persisted or transmitted. Closed projects disappear after their servers exit and the next sample arrives.

The manager serializes concurrent starts and keeps one server per language/project session, including the same project's detached editor; a language whose units carry their own environment (Python: one interpreter and venv per service) gets one server per unit instead, so imports of one unit are never resolved with another unit's environment. Separate workspace sessions retain independent servers and buffers; this change does not merge potentially conflicting unsaved overlays across workspaces. Going idle no longer stops a language server (since 2026-10-19): a restart repeats the whole workspace load, gopls *Setting up workspace*, so an inactive project keeps its server until the global memory target below needs the memory. Pending LSP requests defer suspension. Buffer contents and versions remain in the host and are replayed at initialization when any active window returns to that project. Active detached windows protect the project; explicit server starts remain pinned. Manual stop, project close, shutdown and revoked tooling authorization prevent automatic resurrection. Unrelated activity reports do not reset when a project became inactive, which decides the memory target's choice.

**Startup log.** *Language Server Log* (and the application log, prefix `[lsp]`) records why each server starts (`first start`, `resume after memory-pressure hibernation`, `automatic restart after a crash`, `explicit restart`), the binary, workspace folders and the environment that drives load time (for gopls: `GOFLAGS`, `GOWORK`, `GOPROXY` with credentials hidden, `GOPRIVATE`, `GONOSUMDB`, `GOTOOLCHAIN`, `GOMEMLIMIT`, `GOCACHE`, `GOMODCACHE`), then the PID, the `initialize` time and every progress phase with its duration, for example `✔ Setting up workspace done in 9.3s`. A phase longer than one minute adds a `slow` line with what to check: the workspace folders, module downloads and antivirus scanning of the Go caches. Memory-pressure hibernation and every stop (PID, duration, forced termination when the server does not answer `shutdown`) are logged too.

**Workspace folders.** Servers that do not find nested projects by themselves (JDT LS, TypeScript) receive one workspace folder per unit. gopls declares `DiscoversNestedUnits` and receives only the project root: it creates a view for the module of each open file, so a folder with a dozen modules loads only the ones you work on instead of all of them at startup. Cross-module results (references, workspace symbols) cover the modules gopls has loaded.

Hidden project editors also unmount after five minutes. Tabs, recovery and buffer state stay in their existing stores; each editor split keeps its selection and scroll for wake-up. Only clean, unattached Monaco models with no undo/redo history and text matching the store are released. Dirty models and undo history stay in memory deliberately. A visible idle editor remains painted, even when its automatic language server is suspended. Returning restores the editor and the project server; no workspace schema or settings migration is required.

The first memory-reduction stage is implemented and covered by focused frontend/lifecycle/race tests. A real-gopls fixture test observed a 257.4 MiB resident process exit during hibernation and a new process restore the unsaved overlay. This is a fixture result, not an application-wide savings estimate. Native Wails checks remain pending: hide/return with dirty tabs, independent split selection/scroll, Undo after wake, active detached-window protection and project close during wake. The startup check currently flags the existing `settings.ts → lib/code-studio/legacyKeymap.ts` static import, already present in HEAD; the measured initial JavaScript is 607,943 bytes, below the 650,000-byte limit.

### Global memory target (stage 2, 2026-10-17)

The desktop uses one memory target for adOmnia and its descendant processes, including the WebView and language servers. The default is a quarter of physical RAM, clamped to 1–16 GiB (1.5 GiB if system memory cannot be read). `ADOMNIA_MEMORY_BUDGET_MIB` overrides it locally with an integer from 256 to 65536; invalid values are logged and fall back to 1536 MiB. No settings or workspace schema changes are required. The resource popover shows the target and current memory-pressure state.

The controller reuses the process-tree sampler every ten seconds while at least one language server is running; it works even when the resource panel or the application window is hidden. With no running servers it waits for the next server start instead of polling. Accounting uses resident process memory and can count shared pages more than once. It is an advisory target, not an OS-enforced allocation limit, and does not alter `GOMEMLIMIT` or forcibly collect the application heap.

Above the target, the controller selects one eligible automatic language server, preferring the longest-inactive project and then the larger measured process. The server must have been running for at least 30 seconds and its project unused for at least ten minutes, so going back and forth between projects does not reload a workspace at each switch. When the machine has under 10% of its RAM available, even below the target, the inactivity needed drops to 30 seconds until 15% is available again. Active projects in any window, explicitly started servers, in-flight requests and starting/closing servers remain protected. Owners recheck lifecycle, activity and pending requests before suspension. Each attempt has a 30-second cooldown, and pressure clears at 80% of the target; wake-up remains driven by the user's return, not by crossing a memory threshold. It is the only automatic way an inactive project's server stops.

Reclamation currently covers automatic language servers. Backend state, WebView memory, active runs/debuggers, terminals and other intentional operations are counted but never terminated by the budget controller. Byte-bounded caches are the next stage. Therefore protected work can exceed the target; the pressure indicator does not promise that memory can always be reclaimed.

Validation covers selection order, hysteresis/cooldown, missing measurements, recent use, explicit/active/busy protection, background monitoring and monitor shutdown. A real-gopls fixture under budget pressure released a 138.8 MiB resident process and restored its unsaved overlay in a new process. This is a fixture observation, not an application-wide savings estimate. Native Wails acceptance remains pending for the resource popover, changing project visibility under pressure and detached-window interaction.

Language server settings expose opt-in directory filters and module expansion, retaining gopls' default scope for existing installations. Deep diagnostics wait one second after typing; optional diagnostics on save retains completion, hover and navigation. Filters apply on blur and changing these settings restarts the active project's server. Settings are backward-compatible optional fields in the existing local settings record; no workspace-format migration is needed. Narrowing scope requires verifying workspace search, diagnostics and cross-package refactoring in the actual repository.

For a large repository, directory filters can select modules explicitly: start with `-` (exclude everything), add `+path/to/module` for each desired module, and finish with `-**/node_modules`. The last matching rule wins. Disabling module expansion reduces workspace scope when the project is opened at a nested directory; disabling it at the module root does not select a subdirectory. Dependencies needed by selected packages may still consume memory. Crash retries now share the start/stop lifecycle lock and are invalidated by stop, close or a new start, preventing a delayed retry from reviving a closed server. See [the local measurements and validation](performance/gopls-memory-2026-10-16.md).

La barra sinistra include Git e sostituisce il pannello precedente quando si seleziona Project, Service logs o una tool window. A destra, Structure contiene Structure, Context e Project; AI Assistant contiene soltanto l’hub AI. Ctrl+F apre la ricerca nel progetto in una finestra dedicata, con filtri e sostituzione espandibili; selezionare un risultato chiude la ricerca e apre la posizione nell’editor.

### Inline diagnostics

Code Studio shows errors, warnings and information beside the affected line, using Monaco markers from every connected language server, linter and plugin. The most severe message appears first; the line hover contains all messages. Hints keep their standard Monaco presentation. Long messages are shortened inline. In Settings (Ctrl+Alt+S), Editor, toggle Inline diagnostics, Inline warnings and Inline information independently. These additive preferences use the existing local preferences record and default to enabled when absent; existing settings and workspace files require no migration. Native desktop acceptance remains to be verified.


## Hub — edizione Halloween temporanea

La Hub mantiene layout, moduli e azioni esistenti con un accento ambra locale e una zucca Glyph SVG statica, compatibile con tema chiaro e scuro. Non cambia le preferenze o la palette globale. Per ripristinare la Hub standard impostare `HALLOWEEN_HUB_ENABLED = false` in `frontend/src/components/layout/HubHalloween.tsx`; nessuna migrazione dei dati richiesta. La decorazione è esclusa dall'albero accessibile e non avvia timer, processi o richieste di rete.


## CPU/RAM diagnostics and GOMEMLIMIT

Open Application resources from the status bar or Code Studio stripe. Apply the backend Go memory limit live, or save a gopls limit and restart the selected Go project without closing its buffers. Record 30/60/120 seconds, choose an individual process in the CPU/RAM charts, and export JSON/CSV for complete historical data or HTML with embedded charts. Parent PID, executable, role, session ownership, current limit and backend heap/GC are included; missing/partial measurements stay explicit. New backend budget defaults to 512 MiB unless GOMEMLIMIT was set at startup; gopls keeps its existing default. Smaller GC limits can increase CPU. Details and evidence: [resource diagnostics](performance/resources-2026-10-19.md).

### Terminal appearance (2026-10-20)

The terminal palette button opens a local appearance editor with nine bundled presets:
adOmnia Dark (default), adOmnia OLED, Tokyo Night OLED, Catppuccin Mocha, Gruvbox Material,
Rose Pine Moon, Monochrome, Nord and adOmnia Light. Font family/size, line height, letter
spacing, cursor shape/blink and scrollback are applied to existing xterm instances;
changing appearance does not recreate the PTY. Session tabs sit above the terminal canvas;
split, rename, search, command history, source links and detached windows keep their existing paths.
Source-link hover uses the preset link color through xterm decorations.

Persistence is additive: optional `appearance.terminal` in the existing settings JSON,
saved through `updateAppearance`. Older settings use defaults; imported numerical values
are bounded (10–24 px, 1,000–20,000 scrollback lines). No workspace format or Go binding change.
The palettes are bundled adaptations inspired by the named themes, not imported system configurations.

Verification: focused palette/normalization, bus, restore and link tests, TypeScript, frontend build,
and Go terminal tests. Native desktop visual acceptance (Windows/WebKitGTK, font changes with
live output, palette changes while split/detached, narrow windows) remains pending.

### Header and Save states (2026-10-20)

The compact header and document tabs use the existing palette tokens and official AppLogo.
Run uses the active accent; Debug is outlined; Stop retains its stop/danger semantics.
At narrow widths, Build/Test/Edit configurations remain available in the overflow menu.
Search Everywhere is Ctrl/Cmd+K (double Shift remains available); Commit is Ctrl/Cmd+Shift+K.
The tab toolbar includes New file using the existing path dialog, Save, overflow and maximize.

Save reflects only the selected document: neutral when clean, accent when dirty, busy while saving,
and an error border on failure. Saving uses the same store action as Ctrl+S. Duplicate requests are
rejected while saving; the response acknowledges only the submitted snapshot and retains later
editor changes as dirty, with updated disk token and buffer recovery. Undo to saved content clears dirty.

Verification: store/command/tab tests plus TypeScript and build. Browser preview with real React
header/tab components and fixture documents checked at 1440 and 760 px; dirty/clean switching was
exercised visually. Native Wails Save/Undo/Redo, live palette changes and visual acceptance against
the supplied full IDE mockup remain pending; preview actions do not prove native file writes.

### Python - supporto completo (2026-10-21)

Code Studio registra l'adapter Python con run, test, debug e editor assistito, come gli altri linguaggi. La scansione delle unità (`pyproject.toml`, `setup.cfg`, `setup.py`, `requirements.txt`, `manage.py`, pacchetti e script sciolti) legge solo nomi e manifest: il TOML viene parsato senza eseguire codice del progetto, `setup.py` non viene mai importato ed esclude ambienti e cache (`.venv`, `__pycache__`, `*.egg-info`…). Il nome dell'unità arriva da `[project] name`; le unità annidate restano distinte.

**Interprete per unità.** La scelta è automatica — scelta salvata → ambiente del progetto (`.venv`/`venv`/`env` nella working directory o nei genitori) → `python3`/`python` nel PATH — o esplicita per configurazione (campo "Python interpreter", opzionale: le configurazioni restano portabili via Git). Il comando **Python → Select Python Interpreter…** elenca i candidati con origine e, con il progetto autorizzato, versione, architettura ed strumenti presenti (`pytest`, `debugpy`, `basedpyright`); un interprete la cui versione non soddisfa `requires-python` dell'unità viene segnalato con il motivo invece di essere usato in silenzio. La scelta si salva in `.adomnia/python.local.json` (locale, non condiviso), anche per singola unità. Un ambiente `VIRTUAL_ENV` attivato fuori dal progetto viene segnalato e mai usato implicitamente; gli alias `WindowsApps\python.exe` vengono scartati. Nessuna installazione automatica di Python o pacchetti.

**Run.** Kind `script` e `module` nella form comune (schema del provider): argv senza shell, output non bufferizzato (`-u`), script confinati al progetto (symlink risolti), env/env-file/Before launch/compound come per gli altri linguaggi. Il ▶ nel gutter di uno script esegue o debugga quello script (glifo sulla riga di `if __name__ == "__main__":`, sulla prima riga se il guard manca). Le proposte Detected riconoscono script di avvio verificabili (`main.py`, `cli.py`…), `manage.py runserver` (Django), `uvicorn module:app --reload` (FastAPI) e `flask --app … run` (Flask) solo con app univoca riconosciuta staticamente e dipendenze dichiarate, `python -m modulo` solo per entry point verificabili (`[project.scripts]` con modulo eseguibile), e **pytest** quando ci sono file di test. Gli script console del manifest non diventano mai comandi automatici.

**Test (pytest).** Il pannello Test esegue pytest con l'interprete scelto e un plugin di adOmnia (`adomnia_pytest_events.py`, scritto in una cartella temporanea per-utente e caricato via `PYTHONPATH` del solo processo) che registra node ID veri, esiti delle tre fasi, durate, traceback e salti: albero strutturato, run singolo per node ID (parametrizzati compresi), rerun failed, errori di collection marcati sul file. Niente parsing dell'output umano; il trasporto è il file di eventi del plugin, con marcatore finale per il flush. `xfail`/`xpass` mappati a skip/pass con nota. Lo stdout/stderr catturato da pytest resta nell'output del singolo test (anche quando passa) e la vista distingue run in corso, run interrotto, comando fallito prima dei risultati e nessun test. **Coverage** è opzionale: *Run with coverage* aggiunge `--cov --cov-report=json:<file temporaneo>` quando `pytest-cov` è installato nell'interprete; il report diventa la scheda Coverage e l'overlay dell'editor (una riga per istruzione, token del file per non mostrare annotazioni superate). Senza pytest-cov il comando fallisce con il suo messaggio: nessun pacchetto viene installato automaticamente.

**Debug (debugpy).** Run/Debug su script, modulo o test pytest selezionati: `python -m debugpy --listen 127.0.0.1:<porta> --wait-for-client` avvia il programma come debuggee e il DebugManager generico si collega alla porta di loopback riservata (nessuna interfaccia esterna). Breakpoint (inclusi gutter/con condizione), exception breakpoint (Raised/Uncaught, dal dialog Breakpoints), continue/step, thread, stack, variabili, watch ed evaluate sono i pannelli comuni. debugpy deve essere installato nell'interprete del programma: se manca, **Python → Install debugpy…** esegue un comando visibile e confermato (`python -m pip install debugpy==1.8.22`, versione pinnata); nessuna modifica silenziosa agli ambienti. `justMyCode` di default come VS Code. In alternativa **Python → Attach to Running Debugpy…** si collega a un listener già avviato (`python -m debugpy --listen host:port --wait-for-client script.py`): indirizzo esplicito, nessun processo avviato e nessuna porta aperta da adOmnia. Limiti noti: niente attach remoto implicito né subprocess (`subProcess: false`) in questo flusso.

**Editor (basedpyright).** Language server gestito da adOmnia: versione pinnata `1.40.2`, installazione esplicita dalla notice dell'editor con un solo comando visibile (`python -m pip install --no-cache-dir --target <tools>/basedpyright --report <tools>/basedpyright/install-report.json basedpyright==1.40.2`), isolata nella cartella strumenti — mai nel progetto né negli ambienti utente, funzionante offline dopo l'installazione. **Artefatti verificati:** pip riporta URL, versione e SHA-256 di ogni file scaricato, dipendenze comprese; adOmnia rifiuta di usare la cartella se il report manca o non corrisponde al manifest che ha salvato alla prima verifica (versione diversa, artefatto sostituito, cartella modificata) e chiede di reinstallare. Un'installazione fatta con una versione precedente di adOmnia non è verificabile: la notice propone la reinstallazione. Il server parte con `--stdio` (PYTHONPATH sulla cartella strumenti), riceve l'interprete scelto come `python.pythonPath` e rispetta `pyrightconfig.json`/`[tool.pyright]` del progetto; diagnostica, completion, hover, definition/references, rename e signature help usano i provider LSP comuni. **Un server per unità:** basedpyright tiene un solo interprete per processo, quindi in un workspace con due unità e due venv adOmnia avvia un server per unità — ognuno con la radice, l'interprete e gli import della propria — invece di un unico server multi-root che userebbe l'ambiente di una sola. I documenti vanno al server dell'unità che li contiene; stato e log sono aggregati e il log distingue le unità; Stop e Restart valgono per tutte. Gli altri linguaggi restano un server per progetto. **Formattazione:** basedpyright non formatta; **Python → Install Ruff…** installa Ruff (versione pinnata 0.13.2, comando visibile e conferma) nell'interprete scelto, poi Reformat Code e il format-on-save usano `python -m ruff format --stdin-filename <file> -` sul buffer, nella cartella del file, così `pyproject.toml`/`ruff.toml` del progetto valgono. Un solo percorso per l'azione manuale e il salvataggio; senza Ruff la formattazione non parte e l'errore dice cosa installare.

**Wrapper immancabile: route verso il resto di adOmnia.** Un progetto Python non è isolato dal resto del prodotto: gli endpoint HTTP di FastAPI, Flask e Django (`@app.get("/items/{id}")`, `@router.route(..., methods=[...])`, `path("items/<int:pk>/", view)`) vengono riconosciuti staticamente — nessuna esecuzione, nessun import — e finiscono nel Developer Context come le route Go e Spring, con la posizione del simbolo: dalla vista Architecture si aprono nell'API client già compilati, e i runtime span possono essere collegati alla route che li ha serviti; gli endpoint `@app.websocket("/ws")` diventano entità WebSocket, così il pannello WebSocket si apre già puntato. Da `pyproject.toml` e `requirements*.txt` Project Services ricava i servizi esterni usati (PostgreSQL/psycopg, MySQL/PyMySQL, MongoDB/pymongo, Redis, Kafka, RabbitMQ, OpenTelemetry, Prometheus) e apre Database Studio, Broker Studio e Docker Lab con quel servizio già scelto. Security Center analizza anche i manifest Python: ecosistema PyPI, con le versioni risolte da `poetry.lock`/`uv.lock` quando ci sono. **Nell'editor** `requirements*.txt` e `pyproject.toml` hanno la stessa integrazione di `go.mod` e `pom.xml`: lens *Scan vulnerabilities*, marker sulle dipendenze fissate con `==`, versione corretta come lens e quick fix a un click (una dipendenza con `>=` non viene mai confrontata con tutte le versioni). Il dialog **Module dependencies** ha la scheda **Python**: vincolo dichiarato, versione risolta dal lockfile, marker `dev`, file:riga e l'advisory peggiore del manifest aperto; è in sola lettura — aggiungere o aggiornare un pacchetto passa dal manifest o dal dialogo dell'ambiente. Dopo aver avviato un servizio, la console Run offre **API docs** accanto a *Open in browser*: consegna l'URL locale all'API Docs, che lo precompila in *From URL* (FastAPI serve `/openapi.json`, Spring Boot `/v3/api-docs`) e lascia al click il fetch.

**Sicurezza e limiti dichiarati.** Tutti i processi (run, test, debug, probe dell'interprete, installazioni, Ruff) passano dal layer trust/process e partono solo su azione esplicita con progetto autorizzato; la scoperta è statica. Non sono nel perimetro: Jupyter/notebook, debugger remoto/attach, Conda lifecycle, installazione automatica di Python. Il runtime Python dei plugin resta rimosso. Collaudi desktop PY-M* aperti in `mds/MANUAL-CHECK.md`; il piano e lo stato per blocco (PY-0…PY-9) restano in `mds/MULTILANGUAGE-IDE.md` §9.5.

**Ambiente del progetto (2026-10-21).** Il dialogo dell'interprete riconosce `uv.lock`, `poetry.lock`, `[tool.poetry]`, `[project]`/`requirements*.txt` e `.python-version` (solo nomi e manifest, nessun processo) e mostra il gestore e la versione dichiarata. Due azioni separate, entrambe confermate con il comando esatto: **Create environment…** esegue `<python> -m venv .venv` (mai sopra un ambiente esistente, mai con un interprete che vive già nell'ambiente) e **Install dependencies…** usa il pip dell'ambiente (`-r requirements.txt` oppure `-e .`). Nessun `uv run`, `uv sync` o `poetry install` implicito e nessun download di Python: un lockfile è un'informazione, non un'autorizzazione. Lo stesso pannello accetta un percorso di interprete arbitrario ("Use this path").

### Rust - supporto (2026-10-22)

Code Studio registra l'adapter Rust con run, test, debug ed editor assistito, come gli altri linguaggi. La scansione delle unità (`Cargo.toml` con `[package]` o `[workspace]`) è statica: il TOML è parsato senza eseguire `build.rs` né `cargo`, `target/`/`.cargo/`/`.rustup/` sono escluse. Un crate con `[package]` è un'unità `cargo-package`, un workspace virtuale (senza `[package]`) è `cargo-workspace`; un package che è anche radice del workspace resta un'unità sola, nessuna unità per `.rs`.

**Toolchain.** La scelta è automatica — scelta salvata → `rust-toolchain.toml`/`rust-toolchain` del progetto → `cargo` nel PATH — o esplicita per configurazione (campo "Cargo", opzionale: le configurazioni restano portabili via Git). Il probe `rustc -vV` (solo progetto autorizzato) riporta versione e host triple (MSVC vs GNU). La scelta si salva in `.adomnia/rust.local.json` (locale, non condiviso), anche per unità. Nessuna installazione automatica di rustup/toolchain.

**Run e test.** Run su bin/example (`cargo run --bin <b> -- <args>`), build, check, clippy e bench con features, profilo e `--target`; i test strutturati usano `cargo test` con l'albero crate → modulo → test, il run singolo per nome esatto (`-- --exact`), panic alla riga giusta e l'errore di compilazione distinto da un test fallito. Proposte Detected per ogni bin/example, `cargo build` e `cargo check`.

**Debug (CodeLLDB).** Il binario viene compilato con `cargo build --message-format=json` per ricavare il percorso reale dell'artefatto (mai `target/debug/<nome>` indovinato), poi CodeLLDB (adapter DAP con LLDB) lo avvia; breakpoint, continue/step, thread, stack, variabili, watch ed evaluate sono i pannelli comuni, con il breakpoint sul panic (`rust_panic`). CodeLLDB va installato esplicitamente. **Attach a un processo locale:** *Rust → Attach to Rust Process…* apre l'elenco dei processi (filtro per nome, comando o PID) e collega CodeLLDB al PID scelto, senza build né toolchain; *Stop* stacca il debugger e il programma continua a girare. Serve un progetto autorizzato e un binario con informazioni di debug (profilo `dev`); su Linux l'attach può richiedere `kernel.yama.ptrace_scope=0`, e l'errore lo dice. Limiti dichiarati: nessun "async stack" (gli stack Tokio sono thread di worker), niente attach remoto.

**Editor (rust-analyzer).** Language server gestito da adOmnia: installazione esplicita con `rustup component add rust-analyzer` (allineato alla toolchain); quando rustup non c'è, adOmnia scarica la **release pinnata standalone** (`2026-10-26`, SHA-256 verificata) nella propria cartella strumenti e la usa da lì, con report/manifest come CodeLLDB. Un server per unità Cargo (il workspace è la radice). `procMacro`/`buildScripts` attivi, `check.command` = `check`. rust-analyzer esegue `build.rs` e proc-macro durante il caricamento: parte solo con progetto autorizzato, come ogni server.

**Wrapper immancabile: route verso il resto di adOmnia.** Un progetto Rust non è isolato: gli endpoint di axum (`.route("/users/:id", get(h).post(h2))`, `:param`/`{param}`), actix-web (`#[get]`/`#[post]`/`#[route(method=…)]`, `web::scope`/`web::resource`) e rocket (`#[get("/x/<id>")]`, `.mount`) vengono riconosciuti staticamente e finiscono nel Developer Context come le route Go/Spring/FastAPI; `#[utoipa::path]` alimenta l'OpenAPI. I database (sqlx `query!`/`query_as!`, diesel `table!{}`, sea-orm `table_name`) diventano tabelle e la `DATABASE_URL` di `.env`/`.cargo/config.toml`/stringhe di connessione una connessione proponibile; gRPC tonic (`include_proto!`, `#[tonic::async_trait] impl`), WebSocket/SSE, topic Kafka/RabbitMQ/NATS/Redis, variabili d'ambiente e moduli Cargo finiscono nei rispettivi pannelli, senza nessun pannello "Rust". Security Center analizza `Cargo.lock` come ecosistema crates.io (advisory RustSec/OSV). `Cargo.toml` ha la stessa integrazione di `go.mod`/`pom.xml`: dipendenze con la posizione della versione per lens di aggiornamento.

**Sicurezza e limiti dichiarati.** Tutti i processi (run, test, debug, probe, rust-analyzer, installazioni) passano dal layer trust/process e partono solo su azione esplicita con progetto autorizzato. Non sono nel perimetro: installazione automatica di rustup/toolchain, `no_std`/embedded/WASM, cross-compilation gestita, profiler Rust dedicato, attach remoto, `cargo vendor`/registry privati, `rust-script`/notebook. Collaudi desktop RS-M* aperti in `mds/MANUAL-CHECK.md`; il piano e lo stato per blocco (RS-0…RS-10) restano in `mds/MULTILANGUAGE-IDE.md` §9.6.

### Run configurations — nuova interfaccia (2026-10-21)

La finestra Run configurations ha ricerca delle configurazioni salvate, righe con tipo e linguaggio, gruppi per unità e indicazione delle modifiche non salvate. La creazione mette prima i linguaggi rilevati nel progetto, poi comandi/orchestrazione; gli altri adapter disponibili si espandono su richiesta. La ricerca filtra tipo e linguaggio. Una sola unità compatibile precompila la working directory; con più unità non viene indovinata.

Le proposte Detected nella finestra si aprono per revisione prima del salvataggio. Parametri del provider prima di directory/argomenti, schede compatte con conteggio ambiente/task e cambio tipo esplicito con conferma del reset. Cambiare configurazione, duplicare o chiudere protegge il draft modificato. Errori di caricamento mantengono la finestra aperta con Retry. Persistenza, trust e backend invariati. Verifica browser con fixture (chiaro/scuro, ricerca, directory e annullamento del discard) eseguita; backend Wails e collaudo desktop restano nel gate RC-UI.M1.

### Tastiera Vim/Emacs — correzione 2026-10-21

L'emulazione Vim ora mostra il modo attivo nell'editor: Navigation spiega `i` per inserire testo, Insert indica Esc per tornare alla navigazione. “Use standard editing” disattiva l'emulazione nelle preferenze; se il progetto impone Vim, il comando ripristina comunque l'editor corrente senza modificare il file di impostazioni del progetto. Nessun buffer viene sostituito. Gli eventi di cambio modalità sono letti dall'adapter monaco-vim, anziché da eventi DOM mai emessi. In Vim Navigation, Invio/spazio muovono il cursore: non sono tasti di inserimento. Per l'app già aperta: View → Vim Mode disattiva la preferenza globale, oppure `i` entra in Insert.

### Claude Code e milk — contesto, modelli e allegati (2026-10-21)

Claude Code e milk usano il preparatore di contesto condiviso: file corrente con buffer non salvato, selezione controllabile separatamente, regole progetto, indice filtrato e unità dei linguaggi. L'indice elenca percorsi, non finge di avere letto tutti i file. La policy AI del progetto e la redazione dei segreti restano applicate; ora anche il backend impedisce apertura di sessioni/modelli e prompt contrari alla policy.

Nella barra chat il selettore offre i modelli restituiti dall'agente, compresi gruppi e compatibilità ACP legacy: Opus/Sonnet compaiono solo se realmente annunciati dall'adapter. Il cambio modello Claude avviene nella sessione ACP senza riavvio del processo. Non vengono inventati modelli o disponibilità dell'account. Errori di caricamento mantengono la chat con Retry.

La graffetta allega file UTF-8 esterni e, soltanto quando l'agente annuncia il supporto immagini, PNG/JPEG/GIF/WebP. Limiti: sei file, testo fino a 48 KiB per file entro il budget complessivo del prompt, quattro immagini fino a 4 MiB ciascuna/8 MiB complessivi. PDF, archivi e altri binari non vengono trattati come testo; non c'è conversione automatica. Il testo è redatto prima dell'invio; immagini e allegati restano nel composer, non nei messaggi persistiti. Bozza e allegati sono conservati su errore; gli allegati vanno rimossi prima di eseguire comandi slash.

**milk:** versione locale rilevata 0.5.4; release stabile upstream verificata 0.7.0. Da 0.7 il selettore può scegliere tra agenti/modelli già configurati: aggiorna il campo `agent` del config globale milk, preserva gli altri campi e crea la copia `.bak`, poi apre una nuova chat per il progetto. Lo scope globale è dichiarato in UI. Nessuna migrazione di formato e nessun aggiornamento automatico del binario.

Le opzioni ACP effettive di routing e visibilità reasoning sono esposte quando annunciate; i piani di task/workflow ricevuti appaiono nella risposta. Gli eventi di configurazione aggiornano la cache anche fuori turno. Le nuove sessioni richiedono `_meta.milk.fresh=true`: il resume automatico introdotto da milk non deve far ricordare una chat che la UI presenta come nuova. Persistenza e replay completi non sono implementati da questo incremento.

**Immagini milk:** l'ingresso ACP di milk 0.7–0.9 consuma solo blocchi `text` e non annuncia `promptCapabilities.image`. adOmnia quindi usa il blocco immagine nativo quando l'agente lo annuncia (Claude Code), altrimenti scrive l'immagine in una cartella temporanea privata e apre il turno con un riferimento `@<percorso assoluto>`, la stessa convenzione che la TUI di milk usa verso l'agente CLI: un agente che sa leggere le immagini (Claude Code) le vede, un modello locale solo testo no. I file vengono rimossi a fine turno. Le slash command annunciate dall'agente (`available_commands_update`: `/workflow`, `/bg`, `/tasks`, `/usage`, `/memory`, `/escalate`, …) compaiono in una palette nell'input; i turni che milk avvia da solo quando finisce un background agent vengono mostrati come risposta marcata *background*. Non equivale alla parità completa con la CLI/TUI (allegati multipli nei workflow, panel, resume sessioni).

Fonti: [release milk 0.7.0](https://github.com/scoutme/milk/releases/tag/v0.7.0), [contratto ACP della release](https://github.com/scoutme/milk/blob/v0.7.0/docs/reference/acp-integration.md), [ingresso prompt della release](https://github.com/scoutme/milk/blob/v0.7.0/cmd/milk/acp_session.go). Prove automatiche e browser con fixture separate dal collaudo Wails/account, ancora aperto in AI-CHAT.M1–M4.

## Python

Python in Code Studio: script/module Run, structured pytest tests (optional coverage with pytest-cov), debugpy debugging with exception breakpoints and explicit local attach, Ruff formatting on request and basedpyright editing assistance, with per-unit interpreter discovery and selection; each unit runs its own language server, so two virtualenvs never share an interpreter. FastAPI/Flask/Django routes open in the API client, Project Services preselects Database and Broker Studio from the project manifests, and Security Center scans Python dependencies through the PyPI ecosystem, with CVE lenses and one-click fixes in `requirements*.txt`/`pyproject.toml`, a Python tab in Module dependencies, and an "API docs" handoff from the Run console to the API client's OpenAPI import. All tools are used from your local environments or installed explicitly with visible, pinned commands, and downloaded artifacts are verified against the SHA-256 reported at install time; nothing is installed silently. Notebooks and remote debugging remain planned. Desktop acceptance is pending. See [Code Studio](CODE-STUDIO.md).

## Run configurations

Run configurations provide project-aware creation, searchable saved entries and types, review of detected targets, and protection for unsaved edits.

## AI chat context and attachments

Claude Code and milk chat share filtered live project context and support explicit text and image attachments. Model selectors follow agent capabilities. milk's own slash commands are read from the agent (`/workflow`, `/bg`, `/tasks`, `/usage`, `/memory`, `/escalate`, `/primary`, …) and offered in a keyboard palette in the composer, so workflows, background agents and plans are usable without guessing syntax; background-agent follow-up turns appear as a marked assistant response instead of being dropped. Images use native ACP blocks when the agent advertises them, otherwise a private temporary `@<path>` reference deleted at the end of the turn — the same convention milk's TUI uses — so Claude Code can read them while a text-only local model cannot. Milk 0.7 exposes configured-agent selection, routing/reasoning controls and task plans; native provider acceptance remains pending.


## Function Explorer and Symbol Origin Lens

Call Hierarchy (`Ctrl+Alt+H`, or the editor context menu) now opens Function Explorer. With Code Vision enabled, the **callers · callees** lens opens it directly from a declaration.

Function Explorer is a docked tool window inside the workspace, next to the editor. Choose **Left** or **Right** in its header and drag the splitter to resize it; side and width are saved locally (`adomnia.codestudio.functionExplorer.dock`). **Esc** or the hide button closes it.

- **Calls** shows callers and callees side by side (stacked when the pane is narrow), with a source preview. Search filters loaded functions; it does not launch a workspace scan.
- **Visual Graph** uses the same LSP hierarchy and the shared graph renderer. Callers are above the current function, callees below. Depth is 1–3, bounded to 120 functions, 240 edges and 120 expansion requests. Recursive edges retain symbol identity.

A single click previews source, a double click or Enter opens it. **Alt+Left** returns to the previous editor position; explicit function jumps preserve nearby positions instead of merging them. Alt+Right goes forward. Preview reads synchronized unsaved text where available, without opening editor tabs or sending `didOpen`.

The origin lens shares Code Vision's preference and resource policy. It shows the actual Go module import path plus package directory (including nested modules), the declared Java package, or the TypeScript/JavaScript module path relative to the project. It is a virtual CodeLens, never source text. Click it to reveal the source in Project Explorer; right-click the lens to copy the origin. The editor context menu also offers **Copy Symbol Origin**. No OSGi bundle or Java module name is inferred without metadata.

This static call graph does not establish runtime execution, dynamic dispatch completeness, or exhaustive change impact. The profiler Call Graph and Semantic Workspace Graph retain their existing purposes.

### Verification for this change

- Automated: origin resolution, graph direction/recursion/budgets, nearby navigation jumps, existing Code Vision and command tests.
- Backend: preview reads synchronized buffers and disk without opening documents; invalid preview tokens are rejected.
- Browser fixture: popup, sidebar and visual graph rendered and inspected using illustrative call data.
- Pending native acceptance: real Go/Java/TypeScript language servers, lens placement/copy/reveal, actual double-click plus Alt+Left/Right, and dependency-source navigation. The real-gopls integration test is skipped when gopls is unavailable.


### Local TOML navigation

Code Studio recognizes `.toml`, `Cargo.lock`, `poetry.lock` and `uv.lock` as TOML in the editor and Git diff. Syntax highlighting handles tables, array tables, comments, strings (including multiline), booleans, dates and numbers. Structure, breadcrumbs and Monaco symbol navigation share a syntactic outline of tables and keys from the current buffer; no server or tool download is required. The outline reads at most 256,000 characters and Structure reports truncation. This is navigation rather than semantic validation. TOML formatting uses bundled Taplo 0.5.0 (MIT), loaded only on demand in a disposable worker. Reformat Code is undoable; Format on Save respects the existing preference and root EditorConfig indentation/final-newline settings. Comments, key order, multiline-string contents and CRLF are preserved. Invalid syntax and duplicate keys are rejected; cancellation, a changed buffer, timeouts and inputs above 2,000,000 characters produce no replacement. Save actions keep the original text on failure and never apply generic trailing-space trimming to TOML strings. The worker is terminated after each request; it has no filesystem/config discovery or remote-schema access. Project `.taplo.toml` settings are not consumed. Semantic diagnostics and completion remain unavailable. Native desktop acceptance remains open (ML-7.M5).


### Compact main menu

The IDE hamburger uses the existing compact ContextMenu. Submenus open beside their parent, to the right when space permits and on the opposite side at the window edge. Command routing, shortcuts, checked preferences, disabled reasons and recent projects are preserved. The inline expanding tree was removed.


### Static Hub

The main Hub has a static background: Silk/Threads are not rendered, and no decorative canvas, WebGL renderer or animation loop is mounted. Hub CSS animations, transitions and smooth scrolling are disabled. Navigation, recent files and the minute-aligned clock remain available.


### Run console output and execution details

All language runners share the same Run console presentation. Command and working directory appear once in the collapsed Execution details section; the synthetic sequence-zero header remains in the raw buffer for Copy console. Search opens matching execution metadata. Actual stdout/stderr, repeated program messages, ANSI colors and source links are preserved. Empty system spacer rows are omitted. Wrap controls line wrapping without changing copied output.

C/C++ build-and-run uses quiet recipes in adOmnia's generated Makefile: compiler/program invocations are not echoed a second time. Compiler diagnostics, program stdout/stderr and nonzero exit codes are unaffected. User-owned Makefiles and other tool output are not filtered by text heuristics. Existing console histories are preserved; the backend change applies to newly started runs in the updated application.

### Run log export and Inspector handoff

The Run console download button exports the entire retained run buffer as JSON or readable TXT, regardless of search, Logs only, or the visible tail. JSON includes execution metadata, original chunks (sequence, stream, ANSI), and clean events. TXT includes the complete clean console, including execution system messages. This is a snapshot of retained logs, not an unlimited recording of output already discarded by the console buffer.

Open in Log Inspector sends a clean JSONL snapshot through the entity handoff router and adds a file source to the existing investigation after hydration. Events retain run ID, stream, and sequence; per-line timestamps are not fabricated. Native save-dialog acceptance and detached-window handoff still require desktop smoke testing.

### Run toolbar pickers

Run selection and panel placement share a compact 28 px picker, visible focus, a selected checkmark, and the existing keyboard-accessible context menu. Run menu entries show command/status beneath the run label; placement uses bottom/left/right panel icons. Browser fixture verified selection, keyboard opening, Escape and focus return; native desktop rendering remains a separate acceptance check.

### Comment colors (Better Comments)

Comments get a color by kind, in every language: `TODO` / `HACK` / `XXX` orange on a soft orange background, `!` / `ALERT` / `FIXME` / `BUG` / `WARNING` red, `?` / `QUESTION` blue, `*` / `IMPORTANT` green on a soft green background, `NOTE` / `INFO` teal, and commented-out code written with four slashes (`//// oldCall()`) struck through in grey. Plain comments keep the theme color. The tag is the first word after the comment marker. Line comments (`//`, `#` for YAML/shell/Python/properties, `--` for SQL/Lua), block comments (`/* … */`, each line of a Javadoc block, its ` * ` continuation included) and markup comments (`<!-- … -->` in HTML, XML, JSP, Markdown) are recognised; markers inside strings, `///` doc comments and `//go:` directives are not. Colors have dark and light variants (CSS variables `--comment-*` in `codeStudioEditor.css`). Scanning is debounced by 300 ms and skipped above 20,000 lines.

### Rainbow brackets and HTML/XML tags

Code Studio enables Monaco bracket-pair colors and nesting guides in every theme, including Go and Java. The active bracket guide is highlighted. HTML/XML tag names share a color by nesting depth; attributes retain normal syntax highlighting. HTML void elements and raw-text elements, XML namespaces, comments, processing instructions and CDATA are handled by the local tag decorator. Tag scanning is debounced by 150 ms and skipped above 1,000,000 UTF-16 code units. This is a built-in editor feature inspired by Rainbow Brackets, not installation of the JetBrains plugin or parity with all its features.

Verification (2026-11-07): 8 focused tests passed; TypeScript, production frontend build and startup bundle check passed. Native desktop visual acceptance remains pending:

- [ ] Open nested Go/Java brackets and HTML/XML tags in light, dark and anthracite themes; verify matching pair colors and active guides.
- [ ] Edit nesting, switch tabs and split editors; check colors refresh without stale decorations.
- [ ] Check Java generics separately: bracket support follows Monaco's language configuration.

### Agent-controlled IDE and selective AI review

The built-in MCP server now connects to an open desktop Code Studio project through an authenticated loopback bridge: editor navigation, tests and their output, existing debug adapters, recent execution logs, saved SQL connections and read-only database queries. External agents can bracket a turn with `ide_review_begin` / `ide_review_end` to publish its diff alongside the existing ACP turn tracking.

The review supports decisions on individual changed lines, selected ranges and function ranges supplied by the language server, as well as files and hunks. Partial decisions compare both the displayed baseline and current disk text, and reject stale versions. New/deleted text files support partial review; renamed and non-text files retain whole-file handling. Review remains in memory across turns, with the existing app-exit lifetime.

Configuration, tool parameters, limits and remaining native acceptance: [AGENT-IDE-CONTROL.md](AGENT-IDE-CONTROL.md).

### Live Preview Design Mode

React dev-server previews with the preview bridge enabled now expose **Design Mode** in the toolbar and preview menu. It loads a visual selection overlay, source-aware style/text editing and a layers panel on demand, reuses the Code Studio file/buffer path, and provides undo/redo plus explicit saving controls. Static and unbridged previews keep the action disabled with a reason. Usage, source mapping, vendored-module license and build steps: [DESIGN-MODE.md](DESIGN-MODE.md). Native iframe/source-editing acceptance remains separate from parser tests and builds.
