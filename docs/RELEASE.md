# Release Process

adOmnia releases are driven by Git tags and GitHub Actions. The automatic tag path is `.github/workflows/build.yml`; `.github/workflows/release.yml` is an alternative manual dispatch and should not run concurrently for the same tag. Both must publish three updater ZIPs, a signed manifest and checksums.

See [v1.0.0 release notes](releases/v1.0.0.md). Published at the user’s explicit request with native acceptance gates still open.

The v1 frontend scope and reactivation gates are tracked in `mds/V1-RELEASE-SCOPE-TODO.md` (local planning note; the published status is [ISSUES.md](ISSUES.md)). Preparing that scope does not publish v1.0.0 or close its native acceptance gates.

## v1.0.45 — SSH Studio, routes to a breakpoint, Fake Run

[Release notes](releases/v1.0.45.md). SSH Studio with terminals, files, tunnels, monitor and import on one shared connection; Routes tool window and guided first launch; explanation card, Fake Run and Verify for real; small debug card and readable variables; agent chats that resume, ask questions and take messages while they answer; Blood and Rust tools; dependency scan over MCP and a verification report for pull requests; persistent error notices. Covered by automated tests; macOS and Linux desktop acceptance remains manual.

## v1.0.44 — New Code Studio menu, plugins in Code Studio, WSL launcher

[Release notes](releases/v1.0.44.md). One searchable Code Studio main menu with pinned and recent commands and language pages built from the open projects; plugin status items, skins and web views; `adomnia` in WSL returns the prompt at once; Open with adOmnia in File Explorer; `install.ps1` keeps the user `Path` expandable; vulnerable test and tooling dependencies updated. Covered by automated tests and Remote SSH fixtures; macOS and Linux desktop acceptance remains manual.

## v1.0.43 — The adomnia command in every terminal, WSL toolchains, DuckDB builds

[Release notes](releases/v1.0.43.md). `adomnia` in cmd, PowerShell, Git Bash and WSL, with every CLI command and `adomnia <folder>`; WSL projects build, run and test inside their distribution; DuckDB engine only with the `duckdb` build tag; Quick Open and OSGi fixes. Covered by automated tests; the Windows installer, the DuckDB screens and macOS/Linux desktop acceptance remain manual.

## v1.0.42 — Java rename, Blood libraries and a calmer Hub

[Release notes](releases/v1.0.42.md). Java class rename with its file, conflicts refused and safe right after an edit; Blood packages and standard library in External Libraries with Ctrl+click; request names in sync across tree, tabs and detached windows; calmer Hub with artwork that works on every theme. Covered by automated tests, by the real JDT LS and Blood toolchains and by a run of the desktop app on Windows; macOS and Linux desktop acceptance remains manual.

## v1.0.41 — Agent Workspace, MCP setup and new protocol clients

[Release notes](releases/v1.0.41.md). Agent Workspace with up to eight agents per project, guided MCP setup, AI Studio, GraphQL, Socket.IO and Kafka schema registry clients, k6 load tests, OpenAPI sync and headless CLI, Database Studio query tabs, live Git activity, faster Code Studio on large projects, read-only view for files over 16 MB, Glass theme. Covered by automated tests; macOS and Linux desktop acceptance remains manual.

## v1.0.40 — Remote SSH, security audit and CMake projects

[Release notes](releases/v1.0.40.md). Remote SSH workspaces for Go, Java, Python, Rust and TypeScript, about 200 security audit findings fixed, CMake-aware C/C++, team workspace export, Wails 3.2.0. Covered by automated tests and by Remote SSH fixtures against real servers; macOS and Linux desktop acceptance remains manual.

## v1.0.39 — Camel route diagrams and database fixes

[Release notes](releases/v1.0.39.md). Camel route diagrams and topology map, Database Studio administration view, MongoDB read-only listing no longer asks for confirmation, handler navigation keeps the active project, updater/process/mock fixes, Scorecard workflow.

## v1.0.38 — Kafka Studio and safer connection switching

[Release notes](releases/v1.0.38.md). Topic filtering, partition status, database connection fixes and desktop packaging.

## v1.0.37 — Four new database engines, SSH tunnels and Safe Mode, every result set

[Release notes](releases/v1.0.37.md). Database Studio adds SQL Server, Oracle, Cassandra and Elasticsearch and a fuller SQLite; SSH tunnels and TLS certificate files; read-only and Safe Mode enforced by the backend with a local operation log; every result set of a batch, dialect-safe formatting and schema/function completion; table data editing with change sets, server filters and data search; import/export CSV, JSON, SQL and Excel; one service model and an App/Stack RAM split; Performance Lab scripts, µs latency and export menu; Code Studio search, keymap, Docs and toast fixes; Diagram Studio opening and drop fixes; MCP protocol hardening; How-To guides in every section; API Workspace response header and header presets; fewer panics; large files split by domain; README positioning. Covered by Go and frontend tests; the new engines against real servers, SSH tunnels to a remote host and macOS/Linux acceptance remain manual.

## v1.0.36 — MIT and Sigstore, free AI providers, clearer load tests, Database Studio details

[Release notes](releases/v1.0.36.md). MIT license again and Sigstore-signed checksums; Performance Lab and Kafka producer load tests with plan summaries and results first; opt-in Go CPU sampling; Database Studio driver picker and details pane; per-unit services in the Hub; Java routes with constants; `app_import_workspace`; dependency updates and a shorter README. Covered by automated tests and wider Go integration coverage; Go CPU sampling on a real service, Kafka sizes on a secured cluster, free providers end to end and macOS/Linux acceptance remain manual.

## v1.0.35 — Official MCP server, Kafka and load tests from an agent, one sidebar

[Release notes](releases/v1.0.35.md). Settings → Agents and docs/MCP.md, an `.mcpb` bundle in the MCP Registry; Kafka TLS with PEM files and Broker Studio connections prepared and saved by an agent; load tests followed live in the Performance Lab; one sidebar for every screen; dropped certificates decoded and collections dragged to the Desktop; caller/callee, `.properties` and `build.ps1` fixes. Covered by automated tests; an external agent against a real TLS cluster, live load tests from an agent, Desktop drag-out on every platform and macOS/Linux acceptance remain manual.

## v1.0.34 — Apache Camel and Quarkus in Code Studio, Go on WSL, new Hub

[Release notes](releases/v1.0.34.md). Camel routes, catalog, navigation, topology and the Exchange in the debugger; the Quarkus dev bar; WSL projects open (#354) and use the distribution's gopls (#356); Go module rename; a redesigned Hub; a Performance Lab tab per API with load presets, Header Manager and setUp script; debugger, agent status, Maven tree and language-server startup fixes; Go 1.27.5 security fixes. Covered by automated tests; the in-app Camel/Quarkus checks (CAMEL-M1…M10), a full WSL gopls run with cgo and macOS/Linux acceptance remain manual.

## v1.0.33 — One load testing engine, reproducible runs, MongoDB tools

[Release notes](releases/v1.0.33.md). Requests, flows, gRPC and `adomnia stress` share one Go engine with scenario files, seed, history, comparison, live thresholds and reports; MongoDB explorer and Code Studio additions; the window fits scaled screens. Covered by automated tests and CI on all three platforms; the in-app load testing checks (LT-M1…LT-M8) and macOS/Linux acceptance remain manual.

## v1.0.32 — Agent IDE control, selective AI review and visual editing

[Release notes](releases/v1.0.32.md). MCP control of Code Studio, review by line/function/file, React Live Preview Design Mode, editable legend colors and four architectural/sequence examples. Version metadata is prepared; publication still requires the release tag and successful artifact workflows. Native visual editing, live database-driver enforcement and macOS/Linux acceptance remain manual.

## v1.0.31 — Diagram Studio linked to the code, readable WebSocket messages

[Release notes](releases/v1.0.31.md). Generate a diagram from the Code Studio project, open a node's source in a split, refresh it from code; pages, icons, sequence diagrams, draw.io, Markdown and presets drawn with technology icons; readable WebSocket messages; the Hub mini game off by default. Covered by automated tests and by a run of the desktop app on Windows (generation, split, callers and callees, reverse navigation, legend, presets); two projects with same-named symbols, a detached Code Studio and macOS/Linux remain manual.

## v1.0.30 — Java decompiler, JUnit Plug-in Tests, WebSocket through the proxy, Hub mini game

[Release notes](releases/v1.0.30.md). Covered by automated tests; native acceptance in the desktop app (decompiler, plug-in tests, Tomcat reloads, the mini game) remains manual.

## v1.0.29 — Java enterprise legacy, comment colors

[Release notes](releases/v1.0.29.md). Ant, servlets, Tomcat, WildFly, JAX-WS, JPA, JSP, EAR and Eclipse WTP projects are covered by automated tests; native acceptance in the desktop app remains manual.

## v1.0.28 — gRPC and WebSocket modules, Smart Split Workspace, Java libraries

[Release notes](releases/v1.0.28.md). gRPC calls against real servers are covered by automated tests; native acceptance of the new modules on every platform remains manual.

## v1.0.27 — External Libraries and faster colors

[Release notes](releases/v1.0.27.md). Native acceptance on macOS and Linux remains manual.

## v1.0.26 — Anthracite theme, Installer and Database fixes

[Release notes](releases/v1.0.26.md). Bulk install of every language server and native acceptance on macOS and Linux remain manual.

## v1.0.25 — OSGi Control Center, Equinox runtime, Flow Intelligence, MCP tools and ripgrep search

[Release notes](releases/v1.0.25.md). Open large Java 6 / Tycho workspaces without migrating them, diagnose why a bundle does not start, run it in the real Equinox, follow its flows and let an agent read and (opt-in) write the workspace with the same engine. Find in Files now runs on bundled ripgrep with streamed results and a virtualized list. Native acceptance of the new panels remains manual.

## v1.0.24 — Windows installer and install-aware updates

[Release notes](releases/v1.0.24.md). Windows installer verified on a physical Windows 11 machine on 4 November 2026 (clean install, in-place upgrade, uninstall, in-app update); portable build and the macOS/Linux installers remain unverified.

## v1.0.23 — Code Studio tasks and startup

[Release notes](releases/v1.0.23.md). Native desktop and multi-platform acceptance remain separate from automated verification.

## v1.0.7 — CPU/RAM recordings and Go memory controls

[Release notes](releases/v1.0.7.md), [measurements and charts](performance/resources-2026-10-19.md). Native monitor acceptance remains RES-1.M1–M3 in `mds/MANUAL-CHECK.md`.

## v1.0.13 — Python in Code Studio, shared agent policy and memory budgets

[Release notes](releases/v1.0.13.md). Native acceptance of the new Run UI and the `PY-M*` items is manual (`mds/MANUAL-CHECK.md`).

## v1.0.12 — v1.0.11 published

[Release notes](releases/v1.0.12.md). Same code as v1.0.11, whose tag build failed on a transient `sum.golang.org` error before the GitHub Release step.

## v1.0.11 — Header, safe document saves and additional languages

[Release notes](releases/v1.0.11.md). Native visual and interactive acceptance remains explicit.

## v1.0.10 — One Installer, a real MCP server and a Java studio that holds up on big projects

[Release notes](releases/v1.0.10.md). Native acceptance of the Installer and of per-service Low-Resource is manual (INST-1 in `mds/MANUAL-CHECK.md`).

## v1.0.9 — MCP guide, Nothing-style studios and a working load test

[Release notes](releases/v1.0.9.md). Native acceptance of the visual changes (Database Studio rail, load test, Hub pixel logo) is manual.

## v1.0.8 — Workspace loading and Code Studio responsiveness

[Release notes](releases/v1.0.8.md), [loading optimization checkpoint](PERFORMANCE.md). Native acceptance of the loading work and the native timing comparison remain open.

## Unreleased (develop)

[Notes of 2026-10-16](releases/unreleased-2026-10-16.md): toolbar and Run window of Code Studio, gopls warm-up, TODO export, milk fix for Claude Code on Windows.

## v1.0.2 — correzioni IDE e connessioni database

[Release notes](releases/v1.0.2.md), [migrazione database](DATABASE-CONNECTIONS.md) e [roadmap dei fix successivi](ROADMAP-FIXES.md). I gate manuali ancora aperti restano espliciti.

## v0.10.0-beta.2 — stabilization toward v1

See [beta notes](releases/v0.10.0-beta.2.md) and the [active queue](ISSUES.md).

## v0.10.0-beta.1 — stabilization toward v1

See [beta notes](releases/v0.10.0-beta.1.md) and the [active queue](ISSUES.md).
Create tags only for reviewed release batches. Use `v0.10.0-beta.N`, then `v1.0.0-rc.N`, then `v1.0.0`.
Published tag names are never reused. Earlier notes below remain historical records; their remote tags and releases were retired on 2026-10-10.

## v0.9.78 release notes: Redis, browser-style tabs and a still logo

See [the full v0.9.78 notes](releases/v0.9.78.md): Redis in Database Studio,
browser-style request tabs, a static palette-aware Hub wordmark, a simpler
status bar with Dark/White/Custom, and Live Collaboration progress.

## v0.9.77 release notes: Glyph icons and API typography

See [the full v0.9.77 notes](releases/v0.9.77.md): customizable Hub modules, palette-aware Glyph icons, Geist API typography, and themed editor surfaces.

## v0.9.76 release notes: your colors, a smarter Tris

See [the full v0.9.76 notes](releases/v0.9.76.md): primary and base colors
with saved profiles, base color from the Dark/White right-click menu kept
per mode, a perfect Tris AI and an arcade trimmed to Snake, Tris and Pong.

## v0.9.75 release notes: the Hub fits on one page

See [the full v0.9.75 notes](releases/v0.9.75.md): a lighter Today column
with Start something new moved up, so the whole Hub fits without scrolling.

## v0.9.74 release notes: choose your game

See [the full v0.9.74 notes](releases/v0.9.74.md): an explicit six-game
Arcade menu, Dot Bubble and Glyph Racer, coherent theme accents, improved
collisions and an arcade engine loaded on demand.

## v0.9.73 release notes: an arcade in the Hub

See [the full v0.9.73 notes](releases/v0.9.73.md): Snake, Tris, Pong and
Asteroids on one dot-matrix renderer behind the FOLD wordmark, chosen at
random, and arrow keys that no longer leak to the app while playing.

## v0.9.72 release notes: FOLD, a wordmark and a game of Snake

See [the full v0.9.72 notes](releases/v0.9.72.md): FOLD in the Hub with the
adOmnia wordmark in the accent color, a dot-matrix Snake behind it, dot-matrix
time and date, and a brand that follows the palette.

## v0.9.71 release notes: a Hub that knows your day

See [the full v0.9.71 notes](releases/v0.9.71.md): a Nothing-inspired Today
column with a live dot-matrix clock and a daily request/error counter, an
executable icon that matches the app, and resizable Database Studio columns.

## v0.9.70 release notes: Live Collaboration and a new identity

See [the full v0.9.70 notes](releases/v0.9.70.md): secure LAN sharing of
collections, requests and environments, a new theme-aware icon, a quieter
interface and a thinner Go binding layer.

## v0.9.69 release notes: coherent design and personal palettes

See [the full v0.9.69 notes](releases/v0.9.69.md) for the editorial Hub, shared
Dark/White visual system, locally saved custom accent and IDE extension integration.

Recovery latency checks retain the 500 ms budget at the 95th percentile, with
repeated recovery loads validating every buffer and content hash. Maximum snapshot
latency stays in the test logs to expose isolated runner filesystem spikes.
`main` is the default branch; `develop` remains the development branch.

## v0.9.68 release notes: chat understands the open file

See [the full v0.9.68 notes](releases/v0.9.68.md): milk and Copilot receive the
current editor buffer and a filtered project index, including from detached
windows, with visible attachment choices and project AI rules respected.

## v0.9.67 release notes: modular workspace and stable Git Sync navigation

See [the full v0.9.67 notes](releases/v0.9.67.md): modular Code Studio tools detach
into native windows and automatically free space in the main IDE. Git Sync opens safely from
the sidebar when there is no active request or collection, including a closed
active tab. This fixes the reported `request` exception.

## v0.9.66 release notes: flexible tools, remote execution and extensions

See [the full v0.9.66 notes](releases/v0.9.66.md): movable, maximizable and
native detached Code Studio tool views; Kafka producer/consumer roles; WSL/SSH/container
execution; pod debug/profile/trace; WASI, signed plugins and developer hot reload;
and package-manager templates with explicit publication requirements.

## v0.9.64 release notes: AI that knows your workspace

See [the full v0.9.64 notes](releases/v0.9.64.md): 18 AI actions in the Code Studio
editor build prompts from the real workspace (problems, references, Git diff,
failing tests, coverage, architecture analysis). milk settings add agents for
API keys already in your environment, without writing the key to disk.

## v0.9.63 release notes: a milk chat you can read

The [milk](https://github.com/scoutme/milk) chat is redesigned for reading:
Geist prose with real Markdown, aligned slash-command output, a chip for the
agent that answered, foldable reasoning and tool calls. Project tree folders
always show their icon.

## v0.9.62 release notes: install and update milk from Code Studio

See [the full v0.9.62 notes](releases/v0.9.62.md): *milk settings* installs or
updates [milk](https://github.com/scoutme/milk) from its official releases with
SHA-256 verification, and an old milk is reported as too old instead of failing.

## v0.9.61 release notes: milk in Code Studio and a fuller Kubernetes Studio

See [the full v0.9.61 notes](releases/v0.9.61.md): [milk](https://github.com/scoutme/milk)
as an AI chat beside the editor (cheap/deep agent routing over ACP, always the
milk you installed, so its updates arrive by updating milk), and Kubernetes
Studio with deployments, services, config maps, secret metadata, exec, file copy
and port forward.

## v0.9.60 release notes: P0 and P1 closed, the project understood from the code

See [the full v0.9.60 notes](releases/v0.9.60.md): Architecture and Interface
Explorer, data access and REST routes from the types, documentation generation,
context propagation across packages with a drawn graph, Error Handling
Intelligence, statistical benchmark comparisons, Fuzzing Studio, the API
Workspace window with its collections, and native Linux sessions.

## v0.9.59 release notes: every studio beside the code

See [the full v0.9.59 notes](releases/v0.9.59.md): open any module in its own
window from the rail (right-click or Shift+click) or from the new Studios
launcher in Code Studio, links from the code reach the window where the module
lives, and module windows save before closing and never overwrite each other.

## v0.9.58 release notes: modules in their own windows, Security Studio and live profiles

See [the full v0.9.58 notes](releases/v0.9.58.md): any module (API workspace,
Database, Broker, Mock and more) opens in its own window next to the code,
Code Studio gets a Security panel with govulncheck reachability and an offline
code scan, Start/Stop Workspace for the whole local environment, profiles from
a running service with a call graph and line cost in the editor, colour-coded
comment tags and a cleaner one-screen Hub.

## v0.9.57 release notes: the IDE Platform, SonarQube and one-click profiles

See [the full v0.9.57 notes](releases/v0.9.57.md): Code Studio runs on a
language-neutral IDE core with Go as its first adapter, the UI learns languages
from the backend (icons for Java, Kotlin, PHP, Ruby, .NET, C/C++ and more),
optional SonarQube analysis with baseline and AI fixes, one-click CPU/memory
profiles and execution traces, redesigned performance charts and AI-ready
performance reports.

## v0.9.56 release notes: Performance Studio, Go trace and the end of the foundations

See [the full v0.9.56 notes](releases/v0.9.56.md): pprof profiles and execution
traces read inside Code Studio, the debugger shows where goroutines were created
and the real pending defers, Move Symbol to Package with a build check before
the preview, total coverage against the base branch, a commit dialog with real
per-file diffs, protection against pushing local go.mod replaces, image preview,
visible gopls activity and the shell picker beside the terminal tabs.

## v0.9.55 release notes: one network policy and private Go modules

See [the full v0.9.55 notes](releases/v0.9.55.md): an app-wide offline mode, one
corporate proxy and CA bundle for every connection, an in-memory network activity
log, private Go module credentials through the Git credential manager with a
registry test, and the Code Studio minimap removed.

## v0.9.54 release notes: Code Studio for teams and enterprise networks

See [the full v0.9.54 notes](releases/v0.9.54.md): Flaky Test Detector, patch and
per-function coverage, lint on changed files with a shared baseline, a smarter
commit dialog, disassembly and memory in the debugger, offline/air-gapped and
proxy-aware toolchains, per-project AI policy, faster Find in Files, plus Finder
folders, a grouped Structure panel and a full-height minimap.

## v0.9.53 release notes: cleaner window, one-screen Hub and Context Inspector

See [the full v0.9.53 notes](releases/v0.9.53.md): the system title bar is hidden
by default again, detached Code Studio windows share the app chrome, the Hub fits on
one screen, Code Studio adds a Context Propagation Inspector, and a gopls startup
error ("addView called before server initialized") is fixed.

## v0.9.52 release notes: readable logs, AI privacy and a visual go.mod editor

See [the full v0.9.52 notes](releases/v0.9.52.md): colour-coded Run console and
Log Inspector, `.adomnia/aiignore` and reversible secret redaction for Fix with AI,
partial apply in the change preview, a visual go.mod editor with version
downgrade, and per-workspace crash recovery.

## v0.9.51 release notes: faster Code Studio, Apple-light IDE and deeper runtime context

See [the full v0.9.51 notes](releases/v0.9.51.md): Code Studio adds one-click
Light/Dark controls and an Apple-inspired light skin, restores the Hub's light
a0 illustration, detects local Go toolchains instantly on restricted networks,
restores project terminals, adds dependency/runtime views, Change Signature,
conflict resolution and stronger crash recovery.

## v0.9.49 release notes: Live Development Session, terminal toolbox and no title bar

See [the full v0.9.49 notes](releases/v0.9.49.md): a Go service started from
Code Studio is shared by every tool (Debug Request, request ↔ code, what a
request caused), GitHub Copilot arrives in Code Studio (enterprise-aware ghost
text), the Code Studio terminal gains rename, split, clickable paths
and stack traces, search, clean copy, history and `go test` detection, the
panel header replaces the separate title bar (app titlebar by default), and
Code Studio adds Low-Resource Mode, diagnostics throttling and large-output
limits, plus runtime value inspectors and Benchmark Studio.

## v0.9.48 release notes: a cleaner gO rail and Project refresh controls

See [the full v0.9.48 notes](releases/v0.9.48.md): Code Studio's Project view
gets context-sensitive code actions, explicit Reload from Disk
and Refresh Folder / Project controls that protect dirty buffers. The compact
left rail now uses the transparent cyan gO mark, the README shows the current
Code Studio workspace, and the Brick Workshop skin has been removed completely.

## v0.9.42 release notes: Concurrency View, race comparison and an IDE-grade editor

See [the full v0.9.42 notes](releases/v0.9.42.md): the Concurrency View
completes the goroutine debugger (filters, stack grouping, relations, new
diagnostics, evidence badges, timeline, snapshot export), races are compared
across runs, and Code Studio gains editor core features, hierarchies, code
generation, vulnerability diagnostics, project tree decorations, go.work
management and Clone Repository.

## v0.9.41 release notes: a concurrency-first debugger

See [the full v0.9.41 notes](releases/v0.9.41.md): the Debug tool window is
rebuilt around goroutines, with states, blocked-on expressions, a
Concurrency view that flags deadlocks, blocked channels, mutex contention,
leaks and data races, navigable race detector reports, inline values while
paused and F6/F10/F5 debug keys.

## v0.9.40 release notes: a maximised editor, compose, key encryption and a new look

See [the full v0.9.40 notes](releases/v0.9.40.md): Maximize Editor and
fully closable panes, docker compose from the gutter, Send to API
Workspace, `.pem` keys opened and encrypted in Power Tools (standard
PKCS#8, verified with OpenSSL), and recent projects in the toolbar. Menus
and confirmation dialogs are redesigned, Jenkinsfiles and keys get their
own icons, the a0 launcher stays out of the way, and gopls runs lighter.

## v0.9.39 release notes: Code Studio runs Makefiles and Dockerfiles

See [the full v0.9.39 notes](releases/v0.9.39.md): the gutter ▶ runs
Makefile targets and builds or runs Dockerfiles with the real `make` and
`docker`. Stop really stops the container, and secret build args never
reach the command line. Every file type is now highlighted. Developer
Context turns the project's routes, services, datasources, contracts,
tables and topics into palette actions, and the Hub introduces the aO → gO
ecosystem.

## v0.9.38 release notes: Code Studio Fix with AI and real file icons

See [the full v0.9.38 notes](releases/v0.9.38.md): errors and warnings can
be fixed with the AI provider configured in adOmnia, always through a
reviewed preview, and every file list shows real technology icons.

## v0.9.37 release notes: Code Studio terminal, tests and debugger

See [the full v0.9.37 notes](releases/v0.9.37.md): Code Studio adds a real
terminal, a structured test runner with coverage, the Delve debugger,
gopls refactoring and navigation, Git in the editor linked to Git Studio,
Project Services, separate project windows and a custom IDE chrome.

## v0.9.36 release notes: Code Studio becomes a real Code Studio

See [the full v0.9.36 notes](releases/v0.9.36.md): Code Studio now opens, edits,
understands, lints, runs and tests real Go projects. It adds gopls completion,
navigation, previewed rename and code actions; golangci-lint or staticcheck
findings; gutter ▶ actions for `func main` and tests; split editor, pinned
tabs and a symbolic breadcrumb; and a full menu bar. Debugger,
terminal and test runner tree come in later phases.

## v0.9.35 release notes: Code Studio foundation

See [the full v0.9.35 notes](releases/v0.9.35.md): adOmnia gains the
local-first Code Studio architecture, safe project sessions, a compact `gO`
entry in the existing rail and the first integrated desktop shell. Execution,
editing, gopls, terminal and debugger controls remain intentionally absent
until their gated implementation phases are complete.

## v0.9.34 release notes: a0 knows the product and builds mocks

See [the full v0.9.34 notes](releases/v0.9.34.md): a0 gains a real product
capability map, can generate local Mock Server endpoints and open panels from
chat, and replies in the user's language with bounded conversation context.

The release also lands the leaner startup and the extraction of a0: Bug Hunt
into a separate local project. The fresh Hub's static JavaScript graph falls
from 823,684 to 572,407 uncompressed bytes; closed editors, the command
palette, import parsers and the unconfigured AI companion are deferred, with a
CI startup budget to keep them out of the entry graph. Game source, tests and
artwork are preserved outside adOmnia, and no workspace or settings migration
is required.

## v0.9.33 release notes: a0 can act on the workspace

See [the full v0.9.33 notes](releases/v0.9.33.md): explicit Agent actions,
validated root request creation, a deterministic greeting-API command and a
live DeepSeek verification of the complete structured-action response.

## v0.9.32 release notes: smarter AI setup and native DeepSeek

See [the full v0.9.32 notes](releases/v0.9.32.md): native DeepSeek support,
automatic provider credential discovery, a generic English a0 conversation and
a responsive master-detail AI Engine settings experience.

## v0.9.31 release notes: a living Hub, deliberate play, and focused workspaces

See [the full v0.9.31 notes](releases/v0.9.31.md): a full-body reactive a0
mascot in the Hub, verified-AI chat entry, Bug Hunt launched only by an explicit
request to a0, the new Terminal Green appearance, consolidated customization
settings and a connection-first Broker Studio.

## v0.9.21 release notes: Developer Desk route and visual refresh

See [the full v0.9.21 notes](releases/v0.9.21.md): vertical opening, physical modules, code packets, new enemy art and focus handling.

## v0.9.20 release notes: connected platforming and slide-jumps

See [the full v0.9.20 notes](releases/v0.9.20.md): tuned movement, slide-jump momentum, controllable rebounds, connected desk routes and the larger active Brute finale.

## v0.9.19 release notes: a developer-world campaign and controllable boss gravity

See [the full v0.9.19 notes](releases/v0.9.19.md): three distinct worlds, flying
enemies and specialized attacks, tutorial rule overrides, and a three-phase
Monolith with timed gravity, a safe zone and destructible modules.

## v0.9.18 release notes: a0 has a personality, a bigger Localhost, and three lives

See [the full v0.9.18 notes](releases/v0.9.18.md): reactive expressions, landing
and ledge poses, checkpoint celebrations and contextual quips; Localhost grown by
roughly 50% with seven extra enemies; and three hearts that now cover the entire
campaign, with Game Over at zero. Previous records stay in their original storage
keys, while audio and accessibility settings migrate to the new campaign profile.

## v0.9.17 release notes: a beatable final boss, built platforms, and a dependency sweep

See [the full v0.9.17 notes](releases/v0.9.17.md): the arena slab that made
the Legacy Monolith unbeatable is fixed and guarded by a test, Bug Hunt
platforms become real chassis instead of rectangles, the start menu explains
itself, and every direct dependency moves to its current release.

## v0.9.16 release notes: parallel WebSocket sends, and a boss that rewrites the rules

See [the full v0.9.16 notes](releases/v0.9.16.md): concurrent WebSocket bursts
with `---` and `{{$i}}`, a debug gun and reactive enemies in Bug Hunt, a Legacy
Monolith that throws SOAP envelopes and rewrites one rule per phase, and a
one-spin secret.

## v0.9.15 release notes: Bug Hunt gets a chase and a grapple

See [the full v0.9.15 notes](releases/v0.9.15.md): the DELETE wave that eats the
floor of Production, and the magnetic grapple that chains swings into launches,
dashes and bug hits.

## v0.9.14 release notes: Bug Hunt encounter chains and bonus rushes

See [the full v0.9.14 notes](releases/v0.9.14.md): dash refills on hits, optional aerial encounters, timed bonus collections, score ranks and a final boss escalation.

## v0.9.13 release notes: Bug Hunt becomes a campaign with developer powers

See [the full v0.9.13 notes](releases/v0.9.13.md). The hidden hub game grows to
three stages with a boss, double jump, dash and combos, plus four developer
power-ups: git revert, Breakpoint, sudo and Garbage Collector.

## v0.9.12 release notes: a MongoDB explorer and a hidden game

See [the full v0.9.12 notes](releases/v0.9.12.md). Database Studio gains a
Compass-style MongoDB explorer with documents, aggregations, schema, indexes and
validation; MongoDB auth now survives servers that disable SCRAM-SHA-1; and the
hub hides a small offline platformer, a0: Bug Hunt.

## v0.9.11 release notes: performance flows that explain the load

See [the full v0.9.11 notes](releases/v0.9.11.md). Flow Stress gains editable
stages, CSV data allocation, APDEX, clear workload/distribution/trend charts,
local run history and a portable `adomnia stress` CI runner with release-gate
exit codes.

## v0.9.10 release notes: AI-assisted flows and trustworthy diagnostics

See [the full v0.9.10 notes](releases/v0.9.10.md). This release completes the
Log Inspector P3 investigation workflow, turns natural-language API sequences
into executable flows with data handoffs and recovery branches, and upgrades
stress runs with scenario presets, release gates and actionable diagnostics.

## v0.9.9 release notes: flow stress tests and faster variables

See [the full v0.9.9 notes](releases/v0.9.9.md). Flows gain a concurrent stress
test with CSV/JSON/HTML exports and baseline comparison; `{{var}}` tokens get a
right-click menu to edit or copy them; flow-extracted variables are no longer
flagged unresolved.

## v0.9.8 release notes: complete local log investigations

See [the full v0.9.8 notes](releases/v0.9.8.md). This release completes the
daily Log Inspector workflow: managed and persistent sources, structured search,
custom layouts, redacted evidence, reproduction handoffs, live tails and a
disk-backed path for logs larger than RAM.

## v0.9.7 release notes: Log Inspector reliability pass

See [the full v0.9.7 notes](releases/v0.9.7.md). This is the public release for
the Log Inspector reliability pass: trace-only chains, recovered retry outcomes,
observed-window durations, `attributes.http.*` payloads, source provenance and
a Linux CI packaging fix.

## v0.9.6 release notes: Log Inspector reliability pass

Superseded by `v0.9.7` after the tag workflow failed on an external Ubuntu apt
mirror before release publication. See [the archived notes](releases/v0.9.6.md).

## v0.9.5 release notes: Log Inspector reliability pass

Superseded by `v0.9.6` after the tag workflow failed on an external Ubuntu apt
mirror before release publication. See [the archived notes](releases/v0.9.5.md).

## v0.9.4 release notes: multi-file Log Inspector

See [the full v0.9.4 notes](releases/v0.9.4.md) for cross-file correlation,
dedicated request/response payload inspection, source-file search and columns
that adapt to the fields actually present in the imported logs.

## v0.9.3 release notes: request-level Log Inspector analysis

See [the full v0.9.3 notes](releases/v0.9.3.md) for end-to-end request grouping,
deterministic timeout and HTTP classification, enterprise slog/zap fields,
sensitive-data findings and reliable overlapping import cancellation.

## v0.9.2 release notes: faster log search and nested JSON

See [the full v0.9.2 notes](releases/v0.9.2.md) for automatic field discovery
and remembered log shapes, payload-key search, regular expressions and
alternatives, the widened field aliases, recursive nested-JSON unwrapping and the
rebuilt Log Inspector empty state.

## v0.9.1 release notes: first-class Log Inspector

See [the full v0.9.1 notes](releases/v0.9.1.md) for the dedicated Power Tools
navigation and the complete local log investigation workflow.

## v0.9.0 release notes: Log Inspector

See [the full v0.9.0 notes](releases/v0.9.0.md) for supported formats,
investigation workflow, correlation, large-file behavior and verification.

## v0.8.3 release notes: reliable recording and fluid flow panels

See [the full v0.8.3 notes](releases/v0.8.3.md) for recording, response mappings,
canvas/panel controls, compatibility and verification details.

## v0.8.2 release notes: dependency refresh and sidebar follow

- Full dependency refresh across Go and the frontend, clearing every open
  Dependabot advisory. `wails/v3` and `@wailsio/runtime` moved together from
  `3.0.0-beta.7`/`3.0.0-beta.5` to `3.0.0-beta.16`, keeping the version lock the
  IPC layer depends on. gRPC, the MongoDB driver, Sarama, and amqp091-go were
  updated, along with transitive `golang.org/x/{crypto,net,text}` bumps.
- Frontend: `lucide-react` 1.38.0, `zustand` 5.0.15, `vitest` 4.1.11, and
  `rollup-plugin-visualizer` 7.1.1.
- The collection sidebar now follows the active tab: it expands the full
  collection/folder path of the selected request and scrolls the row into view,
  so a deeply nested request is no longer hidden. An active search is preserved.
- The active request row is easier to spot — accent-tinted surface, medium
  weight, and `aria-current="page"` for assistive technology.

Verified with `go build ./...`, `go vet ./...`, `go test ./...`,
`npm run build`, and `npm test` (69 files, 273 tests passing).

## v0.8.1 release notes: API Flow recording

- API Flow is a core workspace again and is available from the primary navigation.
- The REST/API Composer can record completed sends locally. `Record` captures each
  request in execution order; `Stop` opens a naming dialog and creates an editable,
  executable flow with Start, request nodes, and Stop.
- Recorded snapshots preserve request templates, request configuration, scripts,
  assertions, source request/environment metadata, and execution timing/status.
  Direct credential values are redacted; variable and Vault references remain
  replayable.
- Saved flows now use schema version 4. Existing flow data is migrated on load;
  exports can be imported again as Flow JSON or Mermaid.
- The Flow workspace supports an empty New Flow canvas, request/condition editing,
  response extraction, ordering recorded steps, replay from a selected node, and
  cancellation of a running replay.

## Release Outputs

The build workflow produces:

- `adomnia-<version>-windows-amd64-setup.exe` (installer, recommended)
- `adomnia-<version>-windows-amd64.exe` (portable)
- `adomnia-<version>-windows-amd64-update.zip`
- `adomnia-<version>-linux-amd64-gtk3-webkitgtk-4.1.tar.gz`
- `adomnia-<version>-linux-amd64-update.zip`
- `adomnia-<version>-macos-universal.dmg`
- `adomnia-<version>-macos-universal-update.zip`
- `install.sh`, `install.ps1`
- `update-manifest.json` (signed; the in-app updater reads it)
- `SHA256SUMS.txt`

`<version>` is the tag without its `v` (`v1.0.24` → `1.0.24`). The three
`*-update.zip` packages are the only payload of `update-manifest.json`: the
manifest is generated and signed in the release job, so a release that is
missing one of them is not published.

## Pre-Release Checklist

The reproducible desktop steps, with the current state of each, are in
[ACCEPTANCE-DESKTOP.md](ACCEPTANCE-DESKTOP.md). Automated checks do not close a row
there.

- [ ] `frontend/npm run build` passes.
- [ ] `go test ./...` passes.
- [ ] App launches on at least the primary development platform.
- [ ] Main workflows are smoke-tested: request send, environments, mock/proxy if changed.
- [ ] UI changes have screenshots or visual review.
- [ ] [CHANGELOG.md](../CHANGELOG.md) has the release notes.
- [ ] [README.md](../README.md) download instructions are still accurate.

## Create a Release

Update the desktop version in `build/config.yml`, both npm manifests and their
lockfiles, and `CHANGELOG.md`. Write the public release body in
`docs/releases/<tag>.md`; the tag build publishes that file as its release notes.
Older tags without a notes file retain generated GitHub notes.

Update changelog:

```bash
# Move [Unreleased] entries to the new version section.
git add CHANGELOG.md
git commit -m "chore: prepare release v0.1.0"
```

Create and push a tag:

```bash
git tag -a v0.1.0 -m "Release v0.1.0"
git push origin v0.1.0
```

GitHub Actions will:

1. Run checks.
2. Build Windows, Linux, and macOS artifacts.
3. Bundle artifacts and checksums.
4. Publish a GitHub Release for tags matching `v*`.

## CI Builds Without Release

Pushes to `main` or `develop` produce downloadable Actions artifacts but do not create a public Release.

Find them in:

**Actions -> Build Desktop Artifacts -> successful run -> Artifacts**

## Known Packaging Notes

- Windows artifacts are unsigned unless code signing is configured.
- macOS artifacts are unsigned/not notarized unless Apple signing credentials are configured.
- Linux packages are portable artifacts; `.deb` and `.rpm` are not produced. Snap and Flatpak manifests are maintained in `packaging/` (see `packaging/README.md`) and are not auto-published from CI.

## Package managers

On release publish, `.github/workflows/packaging.yml` renders the Scoop and
Homebrew manifests from the `packaging/` templates and pushes them to the
configured bucket/tap repos. Set the repository secrets `SCOOP_BUCKET_REPO`,
`HOMEBREW_TAP_REPO` and `PACKAGING_PAT` to enable auto-publish. Snap and Flatpak
are published by hand (`snapcraft upload`, Flathub review); see
[`packaging/README.md`](../packaging/README.md).
