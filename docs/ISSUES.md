# adOmnia - Open Issues & Missing Features
*Perspective: a developer who uses adOmnia daily as their primary API tool.*
*Release queue updated: 2026-10-15; historical audit below: 2026-06-13.*

This file contains only work that is still open. Completed items are archived in the "Recently Resolved" section below.

## Priority Guide

| Priority | Meaning |
|----------|---------|
| P0 - Blocker | Stops a core workflow. |
| P1 - High | Significant daily friction. |
| P2 - Medium | Quality gap with a workaround. |
| P3 - Polish | Product still feels unfinished. |

## Open Queue

The active stabilization queue is `mds/FIX.md`, with [post-1.0.2 release targets](ROADMAP-FIXES.md). DB-2 implementation is included in 1.0.2; the complete remote-driver desktop matrix and independent review remain open. The historical audit below does not supersede this queue.

> Most `mds/*` paths named on this page are local planning documents kept outside
> this repository. A few engineering notes **are** published under `mds/` (see
> [mds/README.md](../mds/README.md)); this page still does not link to unpublished
> planning files. Public status lives in this file, [ROADMAP-FIXES.md](ROADMAP-FIXES.md)
> and [RELEASE.md](RELEASE.md). The documentation hub is [README.md](README.md).

## Manual desktop checks recorded

The reproducible steps for every row live in
[ACCEPTANCE-DESKTOP.md](ACCEPTANCE-DESKTOP.md).

| Date | Platform | Version | What was checked | Result |
|---|---|---|---|---|
| 2026-11-04 | Windows 11 (physical machine) | 1.0.24 | Windows installer: clean per-user install with no administrator rights, in-place upgrade over an installed copy with existing workspaces/collections/settings, uninstall, in-app update applied from the app | Passed. WebView2 presence on the machine was not recorded. Portable build, macOS and Linux installers were not part of this check. |

## Recently Resolved (verified against code 2026-06-13)

| # | Title | Evidence |
|---|-------|----------|
| P2-09 | GraphQL schema/variables not persisted | `useGraphqlCacheStore` persists introspection; `BodyEditor.tsx` hydrates the cache on mount and re-uses the stored schema. |
| P2-11 | Keyboard shortcuts incomplete | `SettingsPanel.tsx shortcutsList` now documents 14 shortcuts (command palette, send, tab nav, url bar, search, sidebar, settings, rail switch, dev logs), up from 5. |
| P3-08 | Vault ↔ Environment bridge missing | `lib/vaultRefs.ts` resolves `vault:` references; wired into the send path (`sendRequest.ts`) and the environment editor (`EnvModal.tsx` detects/marks `vault:` refs). |
| N03 | Win95 JSON bracket depth colors collapsed | `internal/themes/extended.go` json-bracket-1/2/3 are distinct (`#000080`/`#8B0000`/`#006464`), not all `#000000`. |

## New This Cycle

### API workspace — backend without UI (P1, audited 2026-12-27)

AI Studio (connections, requests, agent mode, stress) is wired end to end; only
renaming an agent thread has no control. These capabilities work in Go but
nothing in `frontend/src` calls them:

| Capability | Backend entry point | Missing |
|---|---|---|
| Secret providers (`{{adomniaRef:...}}`) | `SecretsService` (registered, resolves on send) | Provider settings, credentials, trust, marker picker |
| MCP client requests | `MCPClient` (registered) | MCP request type, send and cancel |
| OpenAPI/AsyncAPI sync | `OASSync` (**not registered in `main.go`**; the CLI uses the package) | Registration, drift view, pinned snapshots |
| Cookie sync | `CookieSyncService` (**not registered in `main.go`**) | Registration, status event and file-manager hooks, sharing the cookie jar with requests, pairing prompt, domains |
| k6 run and export | `LoadTest.StartK6*`, `Export*`, `Validate*` | Engine choice and export in the load test drawer, runner configuration (`K6Coordinator.Configure`) |
| Socket.IO client | sidecar routes (`internal/socketio`) | Client panel |
| GraphQL over WebSocket | `graphql` field of the WebSocket connect request | Operation, variables and connection payload in the composer |
| Kafka Schema Registry | `schemaRegistry` and `schemaSubject` fields | Registry settings, subject and version in produce and browse |
| HTTP browser emulation | `browser*` fields of `ExecuteHTTP` | Request options, warnings and hidden headers in the response |

### Code Studio Remote SSH workspace — implemented (issue #420, 2026-12-24)

A folder that lives only on a Linux server (amd64 or arm64) opens in Code Studio from Windows over the system OpenSSH client: host key confirmed against `known_hosts`, a helper copied over SSH and checked against its digest, then editing, search, terminals, run/test, Git, gopls and Delve all running on the server, with no mount, sync or local fallback. Remote loopback ports can be forwarded and opened in the API Workspace. Covered by fixture tests against real sshd containers (amd64, arm64 under emulation) and a WSL2 VM, plus an in-app acceptance from a PC without Go, gopls, Delve or Git. Guides: [REMOTE-SSH.md](REMOTE-SSH.md), [REMOTE-SSH-REFERENCE.md](REMOTE-SSH-REFERENCE.md). Open: languages other than Go in a remote session (in progress, separate work), a real Raspberry Pi board, a real LAN/WAN and packet loss.

### Agent-controlled IDE and selective AI diff review (2026-11-15)

Implemented in the working tree: local authenticated MCP-to-desktop bridge for editor locations,
tests, installed debuggers, recent logs and saved SQL connections; external before/after agent
captures; line/range/function selections in the existing review, with baseline and disk conflict
checks. This entry records implementation work, not a published release.

Focused Go packages, 28 frontend tests, the full frontend TypeScript/production build, startup
bundle check and Go build pass. Browser fixture exercised single-line rejection with neighboring
edits preserved. Native desktop/MCP-client acceptance and disposable PostgreSQL/MySQL checks remain
open in [AGENT-IDE-CONTROL.md](AGENT-IDE-CONTROL.md#verification).


### Live Development Session — implemented, manual verification open

Backend, correlation and the Delve loop are covered end to end by `internal/codestudio/devsession_integration_test.go` (real Go service under real Delve; skipped without `dlv`). Details: [LIVE-SESSION.md](LIVE-SESSION.md).

- [ ] **P1 — Manual checks in the running app**: debug bar in every tool, Debug Request from a stopped service, Split Debug View, Ctrl+Tab, Alt+Shift+1…5, SQL capture with a real Postgres/MySQL, Kafka watch with a real broker, both themes and a small window.

### Java / JVM studio — real multimodule verification (2026-10-20)

Verified on `quarkus-super-heroes-main` (10-module Quarkus reactor, Java 25): full compile, tests with Docker Dev Services (75 executed; the 6 failures are the JVM locale only — Hibernate Validator messages in Italian against English expectations), and Eclipse JDT LS importing all 9 modules with the right toolchain. Fixed for projects this size: Run console line alignment (`\r` redraws and chunk-split lines), coalesced process output so the UI stays responsive during `mvn test`, Java toolchain read from the reactor modules, and JDT LS auto-start on Java projects. Manual checks in `mds/MANUAL-CHECK.md` (`JS-17.M1`–`M4`), plan in `mds/06-JAVA-SPRING-STUDIO.md` (JS-14, JS-17).

### Spring datasource → Database Studio (2026-10-22) — implemented, desktop check open

*Tools → Project Services* now reads `spring.datasource.*` from `application.properties`/`.yml` and their profiles and opens Database Studio with the known target (host, port, database, user, SSL mode). The profile and `file:line` are shown, placeholders stay unresolved and are named as missing, and unsupported vendors are listed with the reason. Passwords are never read or copied — only their presence — and the connection is created without credentials, sealed by the Vault once the user enters them. No connection or process starts on project open. Implementation and automated tests are in the plan (`JS-15`); the desktop check is `JS-15.M1`.

### Code Studio (IDE) — shipped through v0.9.39, manual verification open

Implemented and covered by automated tests on Windows and Linux: projects and trust, isolated sessions and restore, gopls intelligence and refactoring, linters, Fix with AI, build/run/tests/coverage, the Delve debugger, the PTY terminal, Go Tools, Git in the editor linked to Git Studio, adOmnia integrations, Code Studio workspaces and separate project windows. Details: [CODE-STUDIO.md](CODE-STUDIO.md). The work queue lives in `mds/todo-ide.md`.

Copilot ghost text and the per-project Ask chat are implemented. The chat streams answers, supports Stop/New Chat and filters file, selection and workspace-manifest context through the same secret and `.adomnia/aiignore` boundary. Automated coverage is present; the real-account UI check remains open.

Open:

- LSP incremental synchronization and superseded read cancellation are implemented
  and tested with local gopls v0.23.0; desktop editing/multi-window acceptance is
  pending (REF-2.M1 in `mds/MANUAL-CHECK.md`). Root-only process sharing was
  evaluated and not enabled because sessions own independent unsaved overlays.

- [ ] **P1 — Manual checks in the running app** (M1–M31 in `mds/todo-ide.md`): real-project flows on Windows, Task Manager clean-up, ConPTY in the window, debugger from the UI, themes, and the quality bar compared with the approved mocks.
- [ ] **P2 — Separate windows not declared yet**: implemented and tested automatically; to be declared in the release notes after the real-window check (M31).
- [ ] **P1 — Docker Build & Run by hand** (v0.9.39): with Docker Desktop running, Build image, Build & Run and Stop on a real Dockerfile (container removed, `docker ps` clean). The automated test skips without a daemon; Make is already covered end to end.
- [ ] **P3 — macOS runtime not verified**: the package cross-builds, but nothing has run on macOS.

Residual limits (by design, stated in the product):

- Push, pull, merge, conflicts, branches, stash and pull requests are in the IDE Git tool window; rebase and drag-and-drop cherry-pick stay hidden in V1; other version control systems are not supported.
- Plugins get read-only events (contract v1) and no commands.
- The API Client CodeLens resolves route prefixes only within the same file.
- Remote debugging needs identical source paths for breakpoints.
- Refactorings are limited to the code actions gopls offers.
- Fix with AI needs an AI provider enabled and verified in Settings, and sends the affected code only when the user clicks.

### Blood and Rust tools - implemented, manual checks open (2027-01-02)

Blood install and version choice, completion, Find Usages, lint with previewed fixes and the effect switch; Cargo dependencies and documentation, Clippy fixes with a preview, Expand Macro, usages by kind and *View → Theme*. Details: [CODE-STUDIO.md](CODE-STUDIO.md#editor-only-languages). Automated tests cover them, with a fake command in place of `blood`. Nothing was run against a real Blood compiler, and the new screens were not tried in the desktop app.

- [ ] **P1 - Blood on a real PC.** In a trusted project:
  - Install: remove Blood, open a `.blood` file, use *Install…*, check that the server starts by itself.
  - Versions: *Blood → Select Blood Version…*, install a second version, set it for the project, check the manifest and the language server.
  - Completion: a bare name, a member after a dot, a `std` name.
  - Usages: Alt+F7 on a function, a type and a local variable; cancel a long search; try code that does not compile.
  - Lint: *Blood → Lint Project*, then *Fix Lint Problems…*; check the preview, apply, and check Local History.
  - Missing tool: with `blood` off the PATH and not installed, check the message of ▶, lint and usages.
  - Effect: turn *Blood → Blood Effect While Running* off and on during a run.
- [ ] **P1 - Rust in the desktop app.**
  - Add, remove and update a dependency; make one fail and check that `Cargo.toml` comes back.
  - *Build Documentation…* and *Open in Browser*.
  - *Fix Clippy Problems…* on a workspace and on one of its members: check the command, the preview and its notes, apply, and check Problems and Local History.
  - *Expand Macro* on a declarative and a procedural macro, also in Low-Resource Mode.
  - Find Usages on a field: declaration, reads and writes.
  - Low-Resource Mode on and off: rust-analyzer restarts, and saving runs no `build.rs`.
- [ ] **P2 - Theme in native windows.** *View → Theme* with a detached window open, and the terminal following it.


### Developer Context P0+P1 — implemented (branch `feat/devcontext`, 2026-09-29)

- [x] Entity router (`frontend/src/lib/entities/`), panel handoff, notice bar
- [x] Project context backend (`internal/devcontext`): go.mod, compose, .env (masked), OAS/proto/WSDL, Go routes, getenv/SQL/topics
- [x] Palette groups Project + Symbols, Tab actions
- [ ] Manual smoke in `wails3 task dev` on a real Go project (see plan Task 13 Step 5)
- Next: P2 gO code lenses + env resolver.

### Log Inspector — shipped (v0.9.0, promoted to a rail destination in v0.9.1)

Local-first log investigation studio: paste / drop / open OpenShift and application
logs (single JSON, JSON array, JSONL/NDJSON, plain and mixed text, CRI-O prefixes,
ANSI, Java exceptions, Go panics, escaped nested JSON). Format is detected from the
content, never from the extension; a malformed line is marked `RAW` without stopping
the import. Virtualized event list, field-query language (`level:error pod:pay-*
-service:noisy`), facets, time range, correlation-ID/trace-ID chronological
reconstruction with deltas, sensitive-field masking, and JSON/JSONL/text export.
Parsing runs in a Web Worker with progressive batches, cancellation and a configurable
50k–500k retention ceiling. Files: `lib/loginspector/*`, `components/loginspector/*`.
Verification: 73 dedicated tests, 354 frontend tests across 72 files, TypeScript and
production frontend build, `go build`/`go vet`/`go test ./...`.

Pending:

| Priority | Item |
|---|---|
| — | ~~`oc logs` execution~~ — done: `internal/logstream` tails local files and runs `kubectl`/`oc`/`docker logs -f` through the sidecar, with explicit context/namespace/pod/container, bounded buffer, stop/resume without duplicates, and CLI availability reported up front. |
| P2 | Live tailing — the parser is already incremental (`createLogParser`), it needs a stream-fed entry point. |
| P2 | No tests cover the worker `parse`/`progress`/`cancel` protocol; the pure parser and the main-thread fallback are covered. |
| P3 | `raw` keeps a per-event copy of the source line, the dominant memory cost at 100k events; an offset into the original text would remove it. |
| P3 | `.gz` / `.zip` inputs must be extracted manually before import. |

### Flows — scoped variables and stress test (2026-09-11)

Fixed: a `{{var}}` pasted into a step body was flagged unresolved (red) although the
runner resolved it, because request editors only looked at the active environment.
Editors inside a flow step now also see variables extracted by other steps and the last
run's values (`lib/flowScopeVars.ts`).

New: flow **Stress test** dock (`lib/flowStress.ts`, `lib/flowStressStats.ts`,
`lib/flowStressExport.ts`, `components/flows/FlowStressPanel.tsx`). Up to 200 local
virtual users, iterations/duration or editable stages, CSV/JSON/JUnit/HTML exports,
APDEX, active-user/distribution/trend charts, persisted history and baseline
comparison. Portable plans run headlessly through `adomnia stress` with CI exit
codes and dataset/environment injection.

Desktop verification (production executable driven over CDP): Mock Commerce demo,
10 VU × 30 s with 2 s ramp-up — 3385 requests, 112.8 req/s, 0 errors, 843 iterations,
live KPIs and per-step table; baseline Δ p95 and throughput change; light and dark
themes; right-click Edit / Copy value / Copy reference on body and URL variables.

Exported plans (2026-10-24). Fixed: a `.stress.json` written by the Flow Builder
decoded to empty nodes in the headless runner (the Go structs had no JSON tags and
the package decodes case-sensitively), so `adomnia stress` and MCP `stress_run` ran
zero requests while still returning a result; extractions and conditions were
ignored for the same reason and the `extract` node was refused. Plans now decode
what the UI writes, an unrunnable plan is rejected instead of reporting zero
requests, failures carry `errorGroups` and count as frustrated in APDEX. Verified
end-to-end on a real saved flow ("Mock Commerce API flow", 4 requests + condition +
both end nodes): `2 VU × 10 iterations` → 40 requests, 0 errors, p95 1 ms, APDEX
1.000, gate passed, with the condition taking the `true` branch (40 requests prove
the receipt step ran).

| Priority | Item |
|---|---|
| P3 | Export files were not opened from the native save dialog during the desktop pass; builders are covered by unit tests. |
| P3 | Scoped variables ignore graph order: a step also sees variables produced by later steps. |
| P3 | Multi-machine distributed load still needs an authenticated worker protocol; the desktop and headless engines intentionally remain local generators. |

### Flows — recording and demo usability (2026-09-08)

Fixed `unknown storage bucket "flows"` on recording/save. Recordings infer exact,
unambiguous JSON response-to-request mappings, including bearer tokens and typed JSON
bodies, and retain mappings through save/load. Runtime transport errors appear in the
timeline; Stop on failure prevents later linear steps from running. The canvas now has
contrasting arrows, branch-preserving arrangement, pan/zoom/fit controls and adjustable
panels. Saved graph positions are retained when the flow is reopened.

September 9 usability update: compact flow switcher and node rows, cursor-anchored
zoom, frame-scheduled free dragging (Shift snaps), and independent panel visibility.
Inspector, timeline, Mermaid import and AI panels share float/dock, resize, maximize
and close controls. Closing the inspector preserves selection; execution highlights
do not reopen closed panels. The focus toggle temporarily hides panels.
Desktop verification also covered panel close/reopen, floating drag, corner resize
and workspace maximization in the production executable.

Verification: 30 targeted frontend tests, TypeScript and production frontend build,
`go build ./...` and `go test ./...`. Desktop checks completed: four-API mock demo,
REC login → order with the inferred `user.id` mapping, save/open, and successful replay
(HTTP 200/201). The development CLI was run from `build/` because `root_path: ..`
in `build/config.yml` resolves against its working directory.

### PDF Editor — shipped (branch `feat/pdf-editor`)
View + edit PDFs (free text, highlight, shapes, ink, AcroForm fill, visible signature),
re-editable project persistence (bbolt `pdfprojects`), flattened export. Pending: manual
`wails3 task dev` smoke of the full open→annotate→export→reopen loop. Spec:
`docs/superpowers/specs/2026-06-13-pdf-editor-design.md`.

### API Docs / Swagger viewer — shipped (branch `feat/pdf-editor`)
Dedicated read-only OpenAPI 3 / Swagger 2.0 reference (rail: API Core → Design),
token-native (no external Swagger-UI/Redoc framework). Sources: generate from a
collection, fetch from URL via the Go request engine, or paste/open a JSON/YAML file.
Grouped by tag with params, request/response schemas (recursive `$ref` resolution),
examples, and an operation filter. v1 is read-only ("Try it" deferred). Files:
`lib/apidocs/parseSpec.ts`, `components/apidocs/*`. Pending: manual `wails3 task dev` smoke.


### Resource diagnostics — 2026-10-19

Implemented: live persistent backend GC limit, selectable gopls limit with project restart, timed CPU/RSS recording, per-process charts and parent/owner provenance, JSON/CSV/MD/HTML export. The reported 50% CPU spike did not reproduce in the 32-second baseline; no root cause is claimed. Evidence and limits: [report](performance/resources-2026-10-19.md). Native acceptance remains RES-1.M1–M3 in mds/MANUAL-CHECK.md.

### Python Code Studio - 2026-10-21

Python is now a first-class Code Studio language: static unit detection with TOML parsing, per-unit interpreter resolution and selection (`.adomnia/python.local.json`), script/module Run, structured pytest in the Test tree (adOmnia pytest plugin with real node IDs) with optional coverage, debugpy debugging (script/module/pytest, exception breakpoints, explicit local attach, shared debug panels), Ruff formatting as an explicit optional tool, and basedpyright editing assistance (pinned, explicitly installed, one language server per unit so two units with different virtualenvs never share an interpreter). HTTP routes from FastAPI, Flask and Django reach the Developer Context and open in the API client like Go and Spring routes, Project Services preselects Database Studio/Broker Studio/Docker Lab from `pyproject.toml`/`requirements*.txt`, and Security Center scans Python manifests through a new PyPI ecosystem adapter (poetry/uv lockfiles give the resolved versions), with editor lenses/markers/quick fixes on pinned requirements, a Python tab in Module dependencies and an API Docs handoff of the detected local server URL. Downloaded tool artifacts are verified: pip reports the SHA-256 of every artifact and adOmnia refuses a tools folder that does not match the manifest it recorded. Automated checks pass, including real pytest and real debugpy integration runs against a local Python 3.11 with pytest 9.1.1/debugpy 1.8.22. Open: native desktop acceptance (PY-M* in `mds/MANUAL-CHECK.md`), the macOS/Linux matrix, manual editor checks on unsaved buffers/UTF-16/stub files, an async pytest case, and startup/idle/RAM measurements (see `mds/MULTILANGUAGE-IDE.md` §9.5). Rust is no longer pending an adapter: `internal/languages/rust` is delivered, see below.

### Desktop install, update and rollback - Linux verified (2026-11-03)

Tested on a real Linux desktop session (Ubuntu 24.04, GTK 3 / WebKitGTK 4.1, X11 via Xvfb, normal user, no sudo) with the published release files, driving the UI with real clicks:

- **Install:** the v1.0.23 tarball `install.sh` puts the binary in `~/.local/bin`, the hicolor icons and the `.desktop` entry; the app starts and shows the home screen.
- **Update:** *Settings → About* finds v1.0.24 (the mistyped v0.1.24 marked "Latest" is ignored), downloads it, verifies the signature, and *Save & restart* replaces the binary and starts v1.0.24, which confirms its startup in about 5 s (`apply.log`). About shows 1.0.24, commit `d38250a`.
- **Rollback:** with the display frozen right after the new version starts (it cannot open its window), the helper waits the 90 s confirm window, restores v1.0.23 byte for byte and starts it again.
- **Fixed after the test:** the per-file `.sha256` named `dist/<file>` so `sha256sum -c` failed next to the download; the Settings footer still said "All rights reserved" after the GPL change.
- **Still open:** uninstall check, Windows installer on a physical machine (install, update, rollback, uninstall from *Apps*), macOS DMG install and update. The update cache keeps the helper copy and the verified package (about 290 MB) until the first start after 24 hours. The Linux tarball has no top-level folder, so it extracts into the current directory.

### Rust Code Studio - supported (2026-11-01)

Rust is supported like the other Code Studio languages. Static Cargo detection (packages, virtual workspaces, `target/` excluded, `build.rs` and proc-macros never executed), per-project toolchain from `rust-toolchain.toml`/`RUSTUP_TOOLCHAIN`/saved choice/PATH with explicit `rustup` install actions and no implicit download, `bin`/`example`/`bench`/`build`/`check`/`clippy` runs with features, profile and target, build diagnostics in Problems with clickable `file:line:col` and an explanation when the MSVC linker is missing, `cargo test` as a structured Test tree (integration tests, doctest, panic locations, rerun failed, debug of a test, coverage with `cargo-llvm-cov`), rust-analyzer per Cargo unit with semantic tokens, inlay hints, Code Vision and `rustfmt` on save, a Rust Environment view with "Clean analyzer cache", CodeLLDB debug (pinned, SHA-256 verified, real DAP test) with a `rust_panic` breakpoint, dependency tree from `Cargo.lock` and a crates.io/OSV adapter in the Security Center. The detectors bring axum/actix/rocket routes, `utoipa` contracts, sqlx/diesel/sea-orm databases, tonic gRPC, WebSocket/SSE, broker topics, env vars and Cargo modules to API Workspace, Mock, Database and Live Session. Automated tests pass, including real cargo, rustup, rust-analyzer and CodeLLDB runs (`ADOMNIA_TEST_CARGO`). Attach to a running local process (*Rust → Attach to Rust Process…*, CodeLLDB by PID, Stop detaches) is delivered with a real attach test (2026-11-03). Open: the desktop checks RS-M1…RS-M10 in `mds/MANUAL-CHECK.md` plus the in-app check of the attach, RAM measurements with three language servers (RS-9.5) — see `mds/MULTILANGUAGE-IDE.md` §9.6.

### Run configuration interface — 2026-10-21

Implemented project-aware creation, saved/type search, unit grouping, explicit review of detected entries, unambiguous unit cwd defaults, compact parameter sections and draft-discard protection. Focused frontend tests and build pass; browser fixture inspected in light/dark. Real Wails save/detection/native acceptance remains open as RC-UI.M1 in `mds/MANUAL-CHECK.md`.

### Editor keyboard mode — 2026-10-21

Reproduced the reported Enter/Space cursor-only behavior with real Monaco + monaco-vim in Normal mode. The mode indicator had been hidden; mode-change tracking incorrectly listened for DOM events instead of adapter events. Restored a visible mode hint and standard-editing recovery action; fixed adapter subscription/disposal. Regression test failed before fix and passes after it. Browser fixture verifies i → insert and recovery → ordinary letters/spaces/newlines. Actual user session configuration not inspected; native Wails acceptance remains EDIT-MODE.M1.

### AI-CHAT — Claude/milk parity and milk 0.7 adaptation (2026-10-21)

Implemented shared live-project context with independent selection and language-unit metadata; advertised session model selectors (modern/legacy ACP); explicit external UTF-8 files and capability-gated image payloads with backend MIME/size validation. Failed sends retain drafts/attachments. Milk 0.7 configured-primary selector changes its global config with backup and starts a new project chat; reasoning/routing options and task plans use their actual v2 shapes. Fresh-session metadata prevents invisible automatic conversation adoption. Project AI policy is enforced before session controls or prompts. Tests cover transport/state/policy/config isolation; native provider acceptance remains AI-CHAT.M1–M4.

Installed milk remains 0.5.4; upstream stable 0.7.0 was inspected, not installed automatically. **2026-10-22:** images are no longer rejected — when the agent does not advertise native ACP image blocks (milk 0.7–0.9), adOmnia writes the image to a private temp folder and prefixes the turn with `@<absolute path>`, milk's own CLI convention, deleting the file when the turn ends. `available_commands_update` is consumed into a composer palette for the agent's real commands (`/workflow`, `/bg`, `/tasks`, `/usage`, `/memory`, `/escalate`, …), and background-agent follow-up turns (started by milk with no prompt) are shown as an assistant turn marked *background*. Arbitrary model changes inside a live milk ACP session, complete history replay, interactive workflow boards and team workflow boards are not implemented. See `mds/MULTILANGUAGE-IDE.md` AI-CHAT and AG.
