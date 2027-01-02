# Changelog

All notable changes to adOmnia are documented here.

This project follows a pragmatic release log format inspired by Keep a Changelog. Versions are created from Git tags such as `v0.1.0`; GitHub Actions builds the Windows, Linux, and macOS artifacts automatically.

## [Unreleased]

## [1.0.45] — 2027-01-02

### Added

- **SSH Studio.** Terminals, files and tunnels of a server on one shared connection, so you sign in once. Upload, download, resume and edit files over SFTP; open local, remote and SOCKS5 tunnels. Agent, keys, certificates, passwords, one-time codes, `ProxyJump` and `ProxyCommand` are supported. Hosts have tags and colors, terminals can sit side by side, a monitor shows the load of Linux servers, and API requests can start from the server. Guide: `docs/SSH-STUDIO.md`.
- **SSH Studio keeps your habits.** Import hosts from PuTTY and MobaXterm, save commands and run them in one or all the terminals side by side, and keep the password of a host encrypted on this computer, if you want. *Files* can open where the terminal is, and a host can be opened as a Code Studio project.
- **All the forwarded ports in one place.** *Ports of all the servers* lists the tunnels of every host and the ports of remote projects. Each tunnel shows its traffic and last error.
- **Terminal only, for bastions and appliances.** SSH Studio asks such a host for terminals and nothing else.
- **From the first launch to a breakpoint in under two minutes.** Until you open something, the Hub offers one action, **Open a folder**, plus **Try the demo project** (a small Go orders API created in `~/adOmnia-demo`). The project opens in Code Studio with its route map on screen.
- **Routes tool window in Code Studio.** Every HTTP route of the project, in one list. Click a Go route and adOmnia puts a breakpoint on the handler, starts the service under Delve, sends the request and stops there. Send and Go to handler work for every detected framework. Open it from the tool stripe or **View → Routes**.
- **Explanation card in Code Studio.** A card beside the function at the caret shows its callers and calls, its Git history and, when you press **Explain**, what it does and why. Moving the caret sends nothing. Turn it off with *View → Explanation Card*.
- **Fake Run in Code Studio.** See what a function would do with your inputs, step by step, without running it: call stack, variables, return value and what the AI had to assume. Describe the call in words or type the values. Nothing is sent before you press Prepare or Run, excluded files stay out and secrets are redacted. Open it from the explanation card or *Code → Fake Run: Simulate Function*.
- **Verify for real.** Compare the simulation with what really happens, after a confirmation each time: a temporary test for a Go function, a real request for an HTTP handler. The result says Matches, Different or Cannot compare, with the two values side by side.
- **Debug a route without leaving the code.** Clicking a route now follows the request in a small card over Code Studio: where it is paused, the body, the response, Continue and Stop. **Open the full request** shows it beside the code. The first click no longer gets lost.
- **The agent chat keeps your place.** Opening the chat of a project resumes the conversation where it stopped — the thread shows what the agent remembers, across app restarts. **New chat** starts clean, and the History dropdown picks any saved conversation, resumes it or deletes it. Task runs stay clean: they never inherit a chat.
- **Agents can ask you questions.** When Claude Code, milk or another agent that supports it needs a choice, the question appears in the chat as a form: pick an answer, type your own or skip it. Claude Code could not ask before. Agent tasks go on without waiting.
- **Add to an answer while Claude Code is writing it.** Type a message and press Enter: it joins the running turn instead of waiting for the end. Commands and attachments still wait.
- **Agents can check dependencies.** The new MCP tool `project_scan_dependencies` checks go.mod, pom.xml, Gradle, Cargo.toml and Python manifests against public advisories and returns a Markdown report with the fixed versions. It starts no process; only package names and versions leave the machine.
- **A verification report for the pull request.** `adomnia run --reporter markdown`, `collection_run` with `report: true` over MCP (add `project` to list vulnerable dependencies too) and **Copy for PR** in the response bar all produce a short Markdown report: requests, status, times, failed checks, and a closing "Verified with adOmnia" line. Query strings are left out.
- **Verify what your agent wrote, step by step.** `docs/MCP.md` has a five-step guide for Claude Code, setup for GitHub Copilot (VS Code and CLI) and OpenCode, and ready-to-paste verification prompts.
- **Code completion for Blood.** Keywords, variables, the names of your package and its dependencies, and the standard library, with signatures and documentation. After a dot you get the members of a namespace, a type or a value whose type is written. Ten live templates (`fn`, `test`, `struct`, `match`, `main`…) write the rest.
- **Find Usages for Blood.** Alt+F7 lists where a function, a type or a constant is used in your project, as the Blood compiler sees it, and where a variable is used in its function. If the code does not compile, you see the compiler's message. A long search can be cancelled, in every language.
- **Install Blood from Code Studio, and choose its version.** When the Blood compiler is missing, adOmnia offers to install it: you see the exact command, the official installer is checked before it runs, and the language server starts by itself. *Blood → Select Blood Version…* lists the installed versions, adds another one and sets the one your project uses.
- **Lint Blood projects.** *Blood → Lint Project* lists the findings of `blood lint` in Problems. *Fix Lint Problems…* shows every change first and writes only when you confirm.
- **Turn the blood effect on or off.** *Blood → Blood Effect While Running*, also during a run. The choice is remembered.
- **Manage Cargo dependencies from the Rust menu.** Add, remove and update dependencies, and build and open the documentation. Each change shows its command first, and a failed or stopped add or remove puts your files back. Known limit: if adOmnia is killed while `cargo add` or `cargo remove` runs, `Cargo.toml` can keep a partial edit.
- **Fix Clippy problems with a preview.** *Rust → Fix Clippy Problems…* shows the command, runs Clippy and lists its safe fixes. Your source files change only when you confirm, and the lint runs again after.
- **Expand Macro for Rust.** Right-click a macro to read what it expands to, in a read-only tab.
- **Rust usages by kind.** Find Usages marks the declaration, reads and writes, where rust-analyzer tells them apart.
- **Change the look from Code Studio.** *View → Theme* switches between Dark, Anthracite and White, in every adOmnia window. The terminal now follows the app unless you chose a terminal theme.
- **SOAP, WS-Security and mTLS without the pain.** A new guide, `docs/ENTERPRISE.md`: from a WSDL to a signed call in 3 minutes, client certificates from PEM, JKS and PKCS#12, an honest comparison with SoapUI, Postman and Bruno, and the current limits.
- **Install with Scoop.** `scoop bucket add adomnia https://github.com/Andrea-Cavallo/scoop-bucket` then `scoop install adomnia`; the bucket follows every stable release on its own. WinGet updates are now opened by the release build.

### Improved

- **Your agent writes the code. adOmnia proves it works.** The new slogan leads the first Hub, the README and the website.
- **Errors no longer move your editor.** In Code Studio and the agent windows, errors appear as notices at the bottom right. They stay until you close them, offer their actions next to the message, and the same error shows once.
- **Permission prompts speak the agent's language.** Tool authorization prompts now offer the agent's own options — Allow once, Always allow, Deny, Always deny — and answer with the exact option, so an "always" choice is really remembered. Agents that offer no options still get the plain Allow/Deny pair.
- **Toasts from the agent itself.** A turn-unrelated notification from milk (ADR-0048) surfaces as a studio toast with its suggested command, instead of being dropped on the floor.
- **Keep typing while the agent answers.** Sending to milk (or any ACP agent chat) no longer drops the focus from the composer: it stays active while the agent answers, so the next message can be typed during the reply, and a failed turn gives the message back to the input.
- **The Copilot composer stays usable while Copilot answers.** It keeps the focus, so you can write the next message.
- **Variables that are easier to read.** Short package names, coloured fields and values, and no repeated type in the debugger's Variables pane.
- **"Don't show again" on the explanation card.** It hides the cards until adOmnia is opened again.
- **The debugger finds the port of a service that does not log it.** adOmnia looks at the sockets of the debugged process, and only of that one. It works with Go (Delve), and with other debuggers only when they report the process they start.
- **Enter confirms what you have just asked for.** In Code Studio, the confirmations to install Blood or switch its version, to install most other tools, and to add or update Cargo dependencies and build their documentation, start on the confirm button. All the others, trusting a folder included, still start on Cancel.
- **An all-black Windows installer.** Every page of `setup.exe` is black like the app: dark title bar, buttons, fields and progress bar, the adOmnia logo on the side panel and in the header, whatever the Windows theme. The license page is gone (MIT needs no click-through; the welcome page names it).
- **DuckDB has its logo** in Database Studio.

### Fixed

- **Database SSH tunnels no longer hang or refuse known servers.** A server that accepts the connection and then stays silent now fails within the timeout, and a server saved in `known_hosts` with one key type is recognised when it offers others too. Tunnels also gain the SSH agent, `ProxyJump` and `ProxyCommand`.
- **Low-Resource Mode now holds for Rust.** rust-analyzer could start with procedural macros and build scripts still on. Now the mode pauses them, and check on save, at every start. Check and Clippy still run on demand.
- **Navigation commands work in Blood and Rust files.** Find Usages, Declaration and similar menu commands no longer stay on "Waiting for the language server".
- **The explanation card respects the exclusions of the project.** A file excluded by `.adomnia/aiignore` or by the AI policy is no longer sent when you ask for an explanation, also when it is named by its full path. If the policy cannot be read, nothing is sent.
- **Output limits are enforced.** A linter or secret provider tool that prints too much is now held to its output limit.
- **Fixes in Code Studio.** An install that ends at once no longer stays running, change previews show the file name of a long path, selects in dialogs have their arrow, Settings switches are readable on White, and the Blood standard library is found in official Linux and macOS installs.
- **A detached agent chat no longer gives your message back.** The text you had just sent returned to the composer.
- **Docs opens from its button in every layout** of Code Studio.
- **`.adomnia/aiignore` excludes whole folders for Copilot.** A line such as `dir/` now covers everything inside, at any depth. A file that exists but cannot be read blocks the request instead of being skipped.
- **Structure, splits and inline diagnostics.** Structure no longer stays empty when several features read the same file, closing the active split makes the remaining editor active, and inline diagnostics show their text again.
- **AI errors name the right provider.** DeepSeek, Hugging Face, Ollama and OpenAI-compatible endpoints no longer report their errors as OpenAI.
- **Docker runs.** A Docker run request no longer changes while its build can still read it.
- **Dependencies updated.** Go, frontend and GitHub Actions packages, including `pgx`, the AWS SDK and Vite.

### Known limits

- milk does not use the shared MCP servers yet. It receives the list but reads only its own configuration. The milk settings now say so, with the commands to add a server there.

Full notes: [docs/releases/v1.0.45.md](docs/releases/v1.0.45.md).

## [1.0.44] — 2027-01-01

- **A new main menu in Code Studio.** The ☰ button opens one floating menu with search, pinned and recent commands, categories and a page per language. It replaces the cascading submenus, and everything works from the keyboard.
- **Menus follow your project.** The languages of the open projects come first, and a `pom.xml` or Gradle build promotes its build group, titled Maven or Gradle.
- **Plugins reach Code Studio.** Plugins add status bar items, skins and web views. An installable example is in `examples/plugins/hello-adomnia`.
- **`adomnia` in WSL returns the prompt at once.** The window is detached from the terminal and stays open when the terminal closes. Headless commands still print their output and exit code. Thanks to @scoutme.
- **Open with adOmnia in File Explorer (Windows).** Right-click any file or folder, or pick adOmnia in the **Open with** list of source and text files.
- **Fixes.** `/model` in the Pi chat opens the local model picker, Stop no longer leaves a "cancelled by user" banner, Blood function names are red in `.blood` files, `install.ps1` keeps the user `Path` expandable, and vulnerable test and tooling dependencies are updated.

Full notes: [docs/releases/v1.0.44.md](docs/releases/v1.0.44.md).

## [1.0.43] — 2027-01-01

- **`adomnia` command in every Windows terminal.** The installer and `install.ps1` add `adomnia` to your user `Path`, so it works in cmd, PowerShell, Git Bash and WSL. It runs every CLI command: `run`, `lint`, `stress`, `mcp`, `openapi`, `version` and `help`.
- **`adomnia <folder>` and `adomnia <file>` open in Code Studio.** `adomnia .` opens the current folder, and a file opens in its project. If the app is already open, its window switches to it.
- **The command for portable copies, WSL and servers.** `install-cli` adds `adomnia` for the portable executable, `install-wsl-cli` for WSL without the Windows `Path`, and Remote SSH servers get `run`, `lint`, `stress`, `openapi` and `mcp`.
- **WSL projects use the tools of their distribution.** Build, run, test and `go get` on a project opened from `\\wsl.localhost` now run inside that distribution, with the `PATH` of your login shell.
- **DuckDB in Database Studio, for builds from source.** Local files and `:memory:`, read-only mode, plans, create and backup. The downloads do not include it: build with the `duckdb` tag.
- **Fixes.** Quick Open drops results of a project that was closed or changed, stopping an OSGi runtime no longer races with the explorer, and `E'...'` escapes are read correctly when SQL statements are checked.

Full notes: [docs/releases/v1.0.43.md](docs/releases/v1.0.43.md).

## [1.0.42] — 2026-12-30

- **Java rename in Code Studio.** Renaming a public class also renames its file and every reference. The dialog starts from the current name, and a name already used in the same scope or package is refused before anything changes.
- **Blood libraries in Code Studio.** External Libraries lists the packages of your project and the standard library. Ctrl+click opens dependencies, the standard library and the reference of `derive`.
- **Request names stay in sync.** Renaming a request from the tree or from its tab updates the tree, every open tab and detached windows. Unsaved edits stay unsaved.
- **Calmer Hub.** A cleaner page with new module artwork that reads well on White, Anthracite and Dark, a compact sidebar, and the headline translated in Italian, Chinese, Japanese and Russian.
- **Safer Java rename.** A rename right after an edit waits until the language server has read it, so the preview is never computed on old text.

Full notes: [docs/releases/v1.0.42.md](docs/releases/v1.0.42.md).

## [1.0.41] — 2026-12-29

- **Agent Workspace.** Run up to eight coding agents on one project, each with its own terminal, folder, model and permissions. Sessions keep their agents, history, open requests and environment, and you follow every tool call an agent makes.
- **Guided MCP setup.** Settings → Agents finds the MCP clients on your computer and connects the ones you choose. Agent CLIs that allow it are connected to `adomnia mcp` for that session only.
- **AI Studio.** Saved requests and connections, an agent mode that asks before acting, and a stress runner.
- **New protocol clients.** GraphQL over HTTP and WebSocket, Socket.IO, and Kafka with a schema registry.
- **Load tests with k6**, OpenAPI sync, a headless CLI with a GitHub Action report, and secret providers backed by the Vault.
- **Database Studio query tabs** and **live Git activity** with overlap warnings.
- **Faster Code Studio on large projects.** The project tree draws only the rows you see, folders already read are not read again, and Go to File covers 100,000 files (it stopped at 20,000) and is ready before you open it.
- **Go to File answers as you type.** On a local project the result shows in about 14 ms instead of 139: the fixed wait after each key is gone. Over SSH it stays, because every search is a round trip.
- **Files of about 1 MB open faster.** A text file shows in about 140 ms instead of 520, a large generated Go file in 350 instead of 460. Copilot masked the secrets of every opened or edited file even when it was off; it now masks only the text it sends.
- **Better context.Context markers in Go files.** They no longer miss problems after an `if` block, and no longer slow down on files with many one-line functions.
- **Large files open read-only.** A UTF-8 text over 16 MB (a log, a dump) opens in a view that reads only the rows on screen, with Go to line, locally and over SSH. It cannot be edited or searched there.
- **Remote SSH saves no longer block the terminal.** Large files travel in compressed parts and are not sent back after a save. A folder that cannot be read is no longer requested in a loop. Disconnecting frees the forwarded ports before it returns.
- **Glass theme.** Midnight blue with translucent panels in Code Studio.
- **Blood.** ▶ next to `fn main` runs that entry, and the toolchain is found where its installer puts it.
- **Git activity stays on your project.** Only the repositories of the open project are followed, not neighbouring clones.
- **Right language for mixed projects.** The unit in the folder you open gives the project its language, before those in subfolders, and you can run or debug it from the project root's menu.
- **Simpler menus.** The Hub no longer has the Team Workspace section, so there is no screen to export or import a team workspace. Log Inspector and Live Collaboration (lab features on) open from the command palette.

Full notes: [docs/releases/v1.0.41.md](docs/releases/v1.0.41.md).

## [1.0.40] — 2026-12-26

- **Remote SSH workspaces.** From Windows, open a folder that lives only on a Linux server (amd64 or arm64) and work on it in Code Studio as if it were local. Editor, search, terminals, Git, build, run, tests and debug run on the server, for Go, Java, Python, Rust and TypeScript/JavaScript. Nothing is mounted, synced or copied. A remote port opens in the API Workspace, so a request can stop on a breakpoint on the server.
- **Security audit.** About 200 findings of an internal audit are fixed, one of them critical: trust checks before any tool starts, stricter limits for AI agents and MCP, no secrets in exports, logs and AI context, confined file paths, authenticated local channels and size limits on untrusted input.
- **C and C++ with CMake.** The editor reads the real CMake configuration, so valid projects no longer show false errors. ▶ builds the CMake target with its libraries, and projects are labelled C or C++.
- **Team workspace and Play for every language.** Export a workspace for your team without credentials, start any unit from the project tree, and install Rust with a guided setup.
- **Database Studio.** Valkey and KiviDB in the Redis selector, a query toolbar that adapts to narrow panes, and a foreign key mapping fix.
- **Wails 3.2.0** and updated dependencies.

Full notes: [docs/releases/v1.0.40.md](docs/releases/v1.0.40.md).

### Remote SSH in detail

- **Connect**: aliases from `~/.ssh/config` or host, user and port, through the system OpenSSH client (keys, agent, ProxyJump, passphrases and passwords). A new host shows its SHA-256 fingerprint and needs your confirmation; a changed key is blocked and `known_hosts` is left untouched.
- **Trust**: trusting the host and trusting the folder are separate. Until the folder is trusted you can browse and read only.
- **Reconnect** restores the open buffers and never re-runs, re-saves, commits or pushes anything by itself. A save cut by the network is checked against the server before anything is sent again.
- **Privacy**: no copy of the server's files on this computer, no telemetry, AI features off for remote folders.
- **Speed**: a warm connect costs two SSH handshakes; listing and the first search result take tens of milliseconds on a LAN.
- **"Why do you install a binary on my server?"** Because gopls, Delve, Git, search and builds have to run next to the code. The helper is a headless build of the Code Studio backend, and three things keep it under control:
  - **Digest verification**: it is embedded in the adOmnia executable with a SHA-256 manifest, checked before any byte is sent and again on the server before it becomes executable. The directory name ends with the first 12 characters of the digest, so `sha256sum ~/.adomnia-server/*/adomnia-remote` lets you check it.
  - **Method allowlist**: the helper answers a fixed list of named operations and refuses anything else, and the desktop refuses it before it reaches the wire. No terminal, tool, language server, debugger or Git before the folder is trusted.
  - **Removal**: everything lives in `~/.adomnia-server`; **Remove inactive helpers** deletes old versions and `rm -rf ~/.adomnia-server` removes all of it. No sudo, no service, no listening port: the helper speaks only over your SSH session and stops with it.
  - More answers of this kind (root, ports, daemons, keys, code leaving the server): *Questions you may be asked* in [docs/REMOTE-SSH.md](docs/REMOTE-SSH.md).
- **Not yet**: macOS and Linux desktop clients, 32-bit ARM, Windows servers.

## [1.0.39] — 2026-12-22

- **Camel route diagrams and topology map.** In Code Studio's Camel Routes explorer a route opens as a diagram read from the sources (choice, filter, split, doTry, multicast), with a simulated message you can play step by step. The Topology and Overview tabs show the whole project as one producer → consumer map.
- **Database Studio** adds an administration view and a schema cache. Selecting a MongoDB collection no longer asks to confirm a write: listing indexes, collections and databases is read-only.
- **Fixes.** Opening a request's handler keeps the active Code Studio project and offers the other matching projects in a chooser. The updater keeps its backup when the installed app cannot be checked. Stopping a run tolerates child processes that already exited. The mock server no longer panics on array schemas with negative bounds.
- **Security posture.** The OpenSSF Scorecard runs in its own workflow and fails loudly if publishing is rejected, so the README badge stays current.

### Camel diagrams in detail

- **Camel route diagrams**: in the Camel Routes explorer a route opens as a diagram, read from the sources with no build or running app. The step list is still available under *Steps*, and the choice is remembered.
  - **Blocks**: `choice` opens into its branches, labeled with the condition, and shows the implicit *otherwise* when it is missing. `filter` has *match* and *no match* paths. `split`/`loop` loop over their body with a back edge, then *after split*. `doTry` draws `doCatch` as a red dashed error branch, with `doFinally` joining both paths. `multicast` fans out to every destination.
  - **Cards**: each card shows the EIP and component (`TO · KAFKA`), the argument and the source line. Cards are colored by what they talk to: HTTP/REST blue, Kafka/JMS/AMQP violet, SQL/Redis/Mongo green, file/FTP/S3 amber, timer red. `choice` and `doTry` cards summarize their branches (*3 branches*, *1 catch + finally*).
  - **Play**: edges flow continuously in the route's direction. **Play** sends a simulated message along the route: the crossed path lights up, the rest fades, and the camera follows it. Clicking a branch label sends the next message down that branch. There are also step, reset and 0.5×/1×/2× speed controls, and motion respects *reduce motion*.
  - **Navigation**: clicking a step opens its line, and the chip under a `to direct:…` opens the called route. The diagram also has zoom, a minimap on long routes and a top-to-bottom (default) or left-to-right layout. A route too long to read whole opens on its first steps.
- **Camel topology map**: the *Topology* and *Overview* tabs replace the columns of cards with one map of the project.
  - **Map**: route cards, and endpoint and REST DSL pills colored by component, laid out producer → consumer, with a legend and animated edges. Edges carry `×N` when the same link is repeated.
  - **Shared endpoints**: an endpoint used by several routes, such as a Kafka topic, carries a *shared* badge, as a reminder that the link depends on broker and environment.
  - **Overview** shows the whole project. Clicking a route focuses it.
  - **Topology** flies to the selected route and lights its neighbourhood: what it calls, who calls it, and the routes across the same topic or `direct` endpoint. The rest fades. Switching route moves the camera without a new layout. *Open … flow*, or a second click on the route, opens its diagram.
- Under the hood: the route graph (`lib/code-studio/camelFlowGraph.ts`) and the topology focus (`camelTopologyFocus`) are pure and tested. Both diagrams reuse Diagram Studio's ELK engine and add no new dependency. They load only when opened, so app startup is unchanged.
- **Camel diagrams — still missing**:
  - **Real traffic**: messages from the running app (Camel backlog tracer over JMX, where the route debugger already connects), with per-step timings and a latency waterfall. The simulation only follows the source today.
  - **Desktop check**: the diagrams have not yet been tried inside the app on a real Camel project; they were verified in a preview with sample routes. A manual check in `mds/MANUAL-CHECK.md` and a section in `docs/CODE-STUDIO.md` are still to write.
  - **Search**: the explorer search does not filter the Overview map, which always shows the whole project.
  - **Large projects**: there is no clustering by module, and a project with hundreds of routes waits for the layout (*Laying out N nodes…*).
  - **Dynamic endpoints**: `toD`, `recipientList` and `dynamicRouter` destinations are drawn as one *dynamic* step, since the target is only known at runtime.
  - **Simulated message contents**: the simulated message has no body or headers, so `choice` conditions are not evaluated; the user picks the branch.

## [1.0.38] — 2026-12-21

- **Kafka Studio** now filters user and internal topics, shows partition health and keeps the selected broker, topic and TLS/SASL settings visible. Selecting another topic loads its own partitions. Inspect and Publish open directly from the explorer.
- **Database Studio** preserves the saved connection when you choose a different database engine.
- **Distribution** adds a WinGet manifest, a Homebrew cask and an x86-64 Flatpak bundle to stable release downloads. The release workflow also generates build provenance.

## [1.0.37] — 2026-12-20

- Documentation: add a `docs/README.md` hub, a Performance Lab how-to, refreshed user guides, and link/metadata fixes so install, versions, and localized READMEs match the current product.
- **Database Studio: edit table data in the grid** (PostgreSQL, MySQL, SQLite, SQL Server, Oracle). Results of a single-table `SELECT` that include the primary key can be edited in place: double-click a cell or press **F2**, change cells, add and delete rows, review the pending change set with **Preview SQL**, then **Save** it in one transaction with bound parameters. A row changed or deleted by someone else since it was loaded cancels the save instead of overwriting it. Read-only connections refuse it and Safe Mode asks first. The bar above the grid also offers server-side filters (AND/OR, typed comparisons, contains, between, in, NULL, multi-column sort, server paging), a **Structure** dialog that writes the ALTER/CREATE INDEX/constraint statement into a console tab, and **Search data in tables** in Open Anything (bounded by table count, rows per table and the query timeout, cancellable).

- **Database Studio: import and export.** Export a table or a whole query result to CSV, JSON, SQL or Excel (XLSX) with column selection, delimiter, encoding and date format, written atomically and streamed with progress and cancel. Import CSV or JSON with field mapping, type conversion and a duplicate strategy (insert, skip or update by key), in batches where one failing row does not stop the rest, with a summary at the end. SQL dumps and scripts run per dialect, optionally in one transaction. Read-only and Safe Mode are enforced in Go.

Fixes and improvements from the v1.0.37 QA pass (adomnia-logistics workspace, Go + Java + Python):

- **One service model everywhere**: a service is named after the module folder its run starts from (`shipment-legacy :8081`, `tracking-service :8082`, `ops-analytics :8000`) instead of the workspace root, in Code Studio, API Workspace, Performance Lab and Runtime snapshots. Java/Maven `spring-boot:run` runs count as services, the Hub reads the same live sessions as the top bar, and the status bar item that counted language servers is now called `LSP` instead of `Servers`.
- **Status bar RAM split into App and Stack**: `App` is adOmnia + WebView2, `Stack` is your services and language servers; the tooltip lists each process. It used to add the whole process tree into one figure (2.7 GB shown for ~700 MB of app).
- **Performance Lab scripts**: pre-request and post-response scripts are editable in the Lab on the Lab's copy of the request, run once with the same pipeline as Send, and can be saved back to the request. Agents can set them with the new MCP tool `collection_set_request_scripts` (only the phases passed are changed).
- **Performance Lab latency precision**: on Windows Go's clock advances with the system timer tick (~0.5 ms), so fast local calls were measured as 0 or 0.5 ms (Min 0.0 ms, p75–p95 all 1.0 ms). HTTP latency is now timed with the high-resolution performance counter; the Lab shows µs below 1 ms and two decimals below 10 ms, and the latency histogram splits sub-millisecond runs into bins down to 10 µs.
- **Performance Lab Go CPU profiling**: the Lab checks `/debug/pprof/` on the target service silently and offers *Profile CPU (Go pprof)* only when it answers, instead of a 404 error on top of every run against a service without pprof. The run conditions show the real build version instead of `adOmnia dev`.
- **Diagram Studio**: opening it picks the last diagram of the active Code Studio project (or one drawn by hand), never a diagram of another repository; without one it generates the architecture, and handler relations are lifted to their service so edges go service → topic / table / route. Manual diagrams no longer show the previous workspace's entity badge, Rounded shapes show their real corner radius, and new blank diagrams open at 100%.
- **MCP server (`adomnia mcp`)**: a UTF-8 BOM at the start of a message is ignored (Windows shells add it), only `initialize` and `ping` are accepted before a successful `initialize` (`-32002` otherwise, `-32602` for malformed params), and stdin read errors exit with code 1 (EOF exits 0).
- **Code Studio search**: `Ctrl+F` in the editor finds in the current file again; `Ctrl+Shift+F` is Search project, whose matches are sorted by line inside each file.
- **Code Studio keymap**: `Ctrl+Shift+O` follows the selected keymap (GoLand default: Go to Symbol in Editor; VS Code preset: File Structure) instead of always running Optimize Imports, which keeps `Ctrl+Alt+O`. In a mixed project the *Go tools* menu is hidden while the active file is Python, Java or another language.
- **Code Studio semantic highlighting**: tokens from a response computed on older text are clamped to the current line lengths, so typing no longer logs `end character > model.getLineLength`.
- **Code Studio Docs panel**: Javadoc above annotations (`@Component`, `@Order(1)`) or Python decorators is found, and inline tags `{@code}`, `{@literal}` and `{@link}` render as code or labels instead of raw text.
- **Code Studio UI**: notices such as *Organize imports: no changes needed* are floating toasts that close by themselves instead of a full-width bar pushing the editor down; Run console log levels are coloured and wrapped lines aligned; the bottom pane toggle reopens Run and an empty API split closes; the run selector shows the configuration name instead of an opaque hash.
- **Database Studio**: while a connection is disconnected the Schema Explorer marks the tree as a cached schema (*Cached schema · offline*) with a Connect button, instead of showing stale counts as if live.
- **Help**: a *Help* button in the sidebar and `Shift+?` open a How-To guide for the section in view (Hub, Code Studio, Performance Lab, Diagram Studio, API Workspace, Database Studio, Broker Studio, Docker Lab): purpose, step-by-step flow, main shortcuts and tips, translated in Italian, Chinese, Japanese and Russian.
- **Navigation**: one click on a studio in the sidebar opens it; the running-services pills in the Code Studio workspace bar are clickable, with logs, routes and restart for each service.
- **Performance Lab layout**: the target URL is editable in the Lab (read-only badge when the request comes from API Core), Warmup/Think/Timeout move into *Advanced options*, and the results bar stays visible with *Use as baseline* and an *Export* menu (JSON, HTML, Markdown, JUnit XML, CSV). Hub and WebSocket composer no longer clip.
- **Code Studio polish**: Runtime snapshots, breadcrumb, editor tabs, hover, project tree and console spacing and alignment.
- **Diagram Studio canvas**: shapes dropped from the palette land centred under the cursor (and on the grid when snapping is on), double-click no longer zooms, dot or line grid follows the setting, fit view leaves more margin.
- **Command palette and Settings**: `Ctrl+K` keeps the first result selected and the *Debug this request* hint fits the active file's language; Settings → About has the new positioning and the https://www.adomnia-dev.com link; the ripgrep version label no longer repeats its name.

- Quality: golangci-lint `modernize` fixes in Database Studio.
- Reliability: sidecar, collaboration, plugin host calls, built-in themes and load-test presets return errors or safe fallbacks instead of panicking.
- Packaging: MCP registry and Homebrew descriptions now present adOmnia as a local-first Go/Wails Multi-IDE with a built-in MCP server.
- Database Studio: one engine registry (`internal/database/engine.go`) with per-engine capabilities at `/database/engines`, so NoSQL engines are never offered SQL features (EXPLAIN, transactions, schemas). Connection tests and queries share one code path and confirmation errors have their own type.
- Database Studio: per-connection pool size (1-32) and connect timeout (1-60 s) for SQL, MongoDB, Redis and Elasticsearch; a **Stop** button cancels the running query through its context; timeouts and cancellations have their own messages.
- Database Studio: results keep their values. Integers past 2^53 and NaN/Infinity arrive as strings, timestamps keep nanoseconds, binary columns are `\x…` hex (BLOB/BYTEA used to be shown as text), duplicate column names get `_2`, `_3`…, and each SQL result carries its column types (native type, nullability, precision, scale). Table names with quotes are escaped instead of truncated.
- **SQL Server** (go-mssqldb, BSD-3): SQL Server or Windows integrated authentication (empty user), TLS modes, T-SQL batches split on `GO` and run on one session, identity columns, `UNIQUEIDENTIFIER` shown as GUIDs, exact `DECIMAL`/`MONEY`, `DATETIME2` with 100 ns precision, schema-qualified tables and views in the explorer, row cap applied while reading (no query rewrite).
- **Elasticsearch** 7.x–9.x through the REST API (no SDK): Basic auth or API key, HTTPS, `{"method","path","body"}` console commands, index list in the explorer, search hits, aggregations and `_bulk` items as rows. Deletes, `_bulk`, `*_by_query` and mapping/settings changes ask for confirmation; partial bulk failures, version conflicts and mapping limits are explained. Requests cannot leave the configured cluster.
- **SQLite**: open read-only (`mode=ro` + `query_only`), create `.db`/`.sqlite`/`.sqlite3` at a typed path, Browse, foreign keys enforced, 5 s busy timeout for concurrent access (the file's journal mode, WAL included, is left as is), consistent **Backup** with `VACUUM INTO` while the database is in use; a mistyped path no longer creates an empty file.
- The console asks for confirmation when the backend flags a statement the editor did not (T-SQL, Elasticsearch) and resends it.
- **Oracle Database** (go-ora, MIT, pure Go: no Instant Client): service name or SID (`sid=…` in Options), TLS modes. Scripts follow SQL*Plus rules (`;` ends SQL, a `/` line ends PL/SQL blocks, procedures, packages, triggers) and run in one transaction that rolls back on the first error; `COMMIT`/`ROLLBACK` in the script are honoured. `:name` binds take console variables (long text binds as CLOB). `NUMBER` keeps all 38 digits, `DATE`/`TIMESTAMP` keep fractional seconds and zones, `CLOB` and `BLOB` round-trip. Explain uses `EXPLAIN PLAN` + `DBMS_XPLAN`. ORA- messages reach the console, and agents (MCP) can query Oracle in a `SET TRANSACTION READ ONLY` transaction.
- **Apache Cassandra** (Apache gocql driver, Apache-2.0): several contact points, local datacenter, default consistency, password authentication, TLS. CQL console with `CONSISTENCY`/`SERIAL CONSISTENCY` lines like cqlsh, `:name` markers bound to console variables, results paged up to the row limit, `BEGIN … APPLY BATCH` as one statement, lightweight transactions (`[applied]`), TTL. `decimal`, `varint`, UUIDs, collections and user-defined types arrive without loss. Server messages (missing partition key parts, unavailable replicas) are shown; `TRUNCATE`/`DROP` ask for confirmation. The explorer lists the tables of the keyspace chosen in the Keyspace selector, with partition and clustering keys marked on the columns.
- Database Studio: TLS mode selector for SQL Server, Oracle and Cassandra connections; the error text of the server (ORA-, CQL) is shown instead of the generic message.
- Database Studio UI: connection logos for SQL Server, Oracle, Cassandra and Elasticsearch, a command palette with editable shortcuts, environment tags (Local, Test, Staging, Production) and favorites in the connections sidebar, reorderable query tabs, streamed results with a live status line (elapsed time, rows so far, script step), SQL layout formatting that leaves strings and comments untouched, and layout fixes in the explorer and right rail.
- Kafka: the *Read messages* button follows the Broker Studio theme.
- Database Studio security: **SSH tunnel** for every server engine (password, private key with passphrase, `~/.ssh/config` aliases; the server key must be in `known_hosts` or match a pinned SHA256 fingerprint); **TLS certificate files** (CA bundle, client certificate and key) for PostgreSQL, MySQL, MongoDB, Redis, Elasticsearch and Cassandra, CA for SQL Server; SSH password and passphrase sealed with the OS keychain like the database password.
- Database Studio permissions are enforced by the backend for the console, scripts, AI suggestions and Mongo document edits: **Read-only** now applies to every engine (PostgreSQL, MySQL and Oracle also run in server-side read-only transactions) and **Safe Mode** asks before every write, on by default for Production. The environment is saved with the connection so the backend knows it. Confirmations say when an operation cannot be undone.
- Local **operation log** (`database-audit.jsonl`, *Log* in the console toolbar): source, statement without string literals or comments (JSON engines keep only operation, command or path), write/irreversible flags, confirmation, outcome, rows and duration, for console, agent (MCP) queries and SQLite backups.
- API Workspace: the layout buttons (stack, side by side, detach) are gone from the response header, so status, JSON check, time and size sit at the right edge. Header presets are a list aligned with the header table (name and value columns, click to add) instead of a cloud of chips.
- Database Studio query editor: batches and procedures that return several result sets (SQL Server, Oracle) show every set, up to 21, in *Result 1 / 2 / …* tabs instead of only the first. SQL layout formatting leaves T-SQL `[bracket]` identifiers and Postgres dollar-quoted bodies (`$$ … $$`, `$fn$ … $fn$`) untouched. Completion suggests schemas and keyspaces (after `FROM`, `JOIN`, `USE`), the tables of a schema after `schema.`, and the built-in functions of each engine.
- Database Studio TLS: with certificate files set, the `require` mode now verifies the server certificate too; use a CA file for self-signed servers.
- Code Studio security scan fails when `.adomnia/security.json` is unreadable, writes that file atomically, masks secrets on rune boundaries, and flags unquoted credentials in config files.
- Detached request windows and the Swagger editor report a missing desktop runtime instead of panicking.
- **Database Studio: one-way sync** between two connections of the same engine, from a reviewed plan (new tables and columns, new, overwritten and deleted rows) applied only after confirmation, in batches or one transaction per table, with progress, cancel and per-row failures. Read-only targets are refused in Go.
- **Database Studio: backup and restore.** Native (SQLite, pg_dump, mysqldump, mongodump) or logical SQL backups with manifest, SHA-256 and engine checks, free-space check, gzip, owner-only files and retention; restore checks engine and version, shows what is overwritten and asks for the typed connection name; hourly to monthly schedules with catch-up and history. Guide: `docs/DATABASE-DATA-TRANSFER.md`.
- Hub: running services in the Current Project header, recent lists that fit 1440×900, a single selected rail section.
- mTLS: a wrong passphrase on a legacy encrypted PEM key always reports *wrong passphrase or damaged key* (about 1 attempt in 256 used to fail later with an ASN.1 error).
- Database Studio: editable result cells, the Mongo grid and sync plan rows are keyboard-accessible (`F2`/`Enter` to edit).
- Releases: tag builds sign `SHA256SUMS.txt` with Sigstore automatically.
- Settings → About lists `golang.org/x/text` among the third-party licenses.
- Internal: large Go and frontend files (Code Studio service and bindings, Kafka, Docker Lab, LSP and debug managers, plugins, browser, Kafka/Flows/Power Tools panels, MainArea) are split by domain without behavior changes; wider test coverage for MCP, workspace, request and Swagger windows.

## [1.0.36] — 2026-12-19

- adOmnia is released again under the **MIT License** (GPL-3.0-only is dropped). `LICENSE`, README, NOTICE, citation, package manifests, MCP bundle, Windows installer and file metadata, Homebrew and Scoop manifests and *Settings → About* all say MIT. elkjs is used under the EPL-2.0 branch of its dual license.
- Every release now carries `SHA256SUMS.txt.sigstore.json`, a Sigstore keyless signature of the checksums made by the release workflow (`.github/workflows/sign-release.yml`).
- Documented here, shipped in the v1.0.35 build: Settings → AI → Free providers (42 free tiers on the OpenAI-compatible endpoint), which never receives `OPENAI_API_KEY`; switching provider drops the stored key.
- Performance Lab: plan summary before launch, warm-up apart from measured requests, p95 beside throughput, read-only script editor, setup run once; opt-in Go CPU sampling during HTTP load tests.
- Kafka: producer load test with topic, count/duration, concurrency and ramp-up, results with percentiles and error samples; partition and record sizes.
- Database Studio: searchable driver picker, responsive schema explorer, details pane for SQL rows and MongoDB documents.
- Hub counts the running services of a multi-language project per unit; Markdown Reader; PDF Editor visible again; Java routes declared with constants reach the API Workspace; `app_import_workspace` MCP tool.
- Fixes for bbolt open state, deferred panel preloads, bare LSP commands and Windows log cleanup; dependency updates (vite, grpc, pgx, AWS SDK, @xyflow/react 13 and others).
- README: install and MCP setup first, new screenshots.

See [release notes](docs/releases/v1.0.36.md) for details and verification limits.

## [1.0.35] — 2026-12-18

- Official MCP server: Settings → Agents (MCP) with ready configurations for Claude Code, Claude Desktop, Cursor, VS Code and Codex; [docs/MCP.md](docs/MCP.md); an `.mcpb` bundle per release published to the MCP Registry as `io.github.Andrea-Cavallo/adomnia`.
- Kafka from an agent: TLS with CA and client PEM files (mTLS), `kafka_test_connection`, `kafka_create_topics`, and `broker_prepare` / `broker_save` that fill Broker Studio with the connection and a message format per topic, then save it as a profile (secrets through the Vault). *Topic format…* in Publish.
- `stress_run` runs in the open app, and its Performance Lab tab follows the test live; Stop ends it for the agent too.
- One sidebar for the whole app, opened and closed from the logo; environment matrix from the Hub and the API bar, with standard stages.
- Code Studio: the Camel logo beside every route opens its flow; readable route flows and topology on multi-module projects; one caller and callee map for every language.
- Dropped `.pem`/`.crt`/`.cer`/`.key`/`.csr` files open decoded in the Certificate Inspector; a collection dragged out of the window is exported to the Desktop without overwriting.
- Fixes: JDK and library methods in the caller/callee map ("hierarchy source is outside the permitted source roots"); whole-key colours in `.properties`; `build.ps1` without the Wails CLI (icon and "manifest is required"); diagram connector editing and undoable bends; proxy traffic recorded before the response.

See [release notes](docs/releases/v1.0.35.md) for details and verification limits.

## [1.0.34] — 2026-12-17

- Apache Camel in Code Studio: routes from Java, YAML, XML and REST DSL per Maven/Gradle module, static `direct`/`seda`/`vm` links, dynamic endpoints marked instead of guessed, `{{property}}` resolution and diagnostics; *Camel Routes…* with route flows and a project Topology.
- Versioned Camel Catalog (visible, confirmed download for the project's Camel version): component hover, endpoint option completion and offline URI validation; Ctrl+click from `direct:x` and `bean("x")`, a code lens with callers above every route. Camel REST endpoints and broker endpoints reach API Workspace, Mock, cURL, OpenAPI, Live Session and Broker Studio.
- Camel **Exchange** tab in the Java debugger: route, pattern, body with its type, headers, properties, variables and exception, read without consuming the body, secrets masked.
- Quarkus in Code Studio now completes profile prefixes, shows which configuration value wins and reads property metadata from locally resolved extension JARs. Module Dependencies previews Maven extension changes before applying them to the editor. The Java menu and run configurations include `package -Pnative`. Docker Lab lists labeled Dev Services containers in read-only mode. See the [Quarkus release notes](docs/releases/v1.0.34.md#quarkus) for prerequisites and examples.
- Quarkus dev bar above the Run console: dev-mode keys, Dev UI, Health, Swagger UI and the live `/q/openapi` imported into API Docs.
- Go projects stored in WSL: files under `\\wsl.localhost\...` open instead of failing with a UriError (#354), and gopls runs inside the distribution with the Linux toolchain and mapped file URIs (#356).
- Go: rename a module and update its imports, with a preview applied only if nothing changed.
- Redesigned Hub: rotating headline, described start actions with Messaging and Extensions, an overview of running services, environments, today's requests and the latest build, and version/branch/environment in the status bar.
- Fixes: files open while the language server is still starting, paused programs no longer shown as running, idle-stopped agents no longer shown as running, correct Maven dependency tree levels, draw.io HTML labels read with a streaming parser.
- Go 1.27.5 and golang.org/x/net v0.64.0 for GO-2026-7037, 7038, 7039, 7049, 7051 and 7052 (net/http, HTTP/2, mime/multipart, encoding/json/v2); DOMPurify 3.5.1; dependency updates.

See [release notes](docs/releases/v1.0.34.md) for details and verification limits.

## [1.0.33] — 2026-11-29

- One Go load testing engine for requests, flows, gRPC and `adomnia stress`: virtual users or fixed arrival rate, HDR percentiles, coordinated-omission correction, per-step results.
- Reproducible runs: `.adomnia/loadtests/*.loadtest.json` scenario files without resolved secrets, seed, run manifest with masked variables and generator saturation.
- Run history, comparison with a regression verdict, live p95/error thresholds that stop the run, reports in JSON, HTML, Markdown, JUnit and CSV (also from the CLI, exit 1 on a failed gate).
- MongoDB explorer history, completion, bulk actions, schema insights and query options; Code Studio live templates and workspace undo/redo.
- Main window fits small or scaled screens; Vice Sunset skin; welcome banner.
- Load tests from the collection tree (Load test, Prepare load tests) and from MCP agents (`loadtest_prepare`, `loadtest_list`, `stress_run` with the collection environment).
- Kafka: faster Publish (topic in the producer, JSON check and format, Ctrl+Enter), MCP tools to list, produce, read and load test, and Browse no longer hangs on multi-partition topics.
- gRPC stream completion fix, GO-2026-6278 (gorilla/websocket) and dependency updates.

See [release notes](docs/releases/v1.0.33.md) for details and verification limits.

## [1.0.32] — 2026-11-16

- Agent IDE control through MCP: source navigation, tests, installed debuggers, recent logs and bounded read-only SQL queries, with project authorization and AI-policy checks.
- Selective AI review by line, range, function and file, with stale-source and unsaved-buffer protection.
- Live Preview Design Mode for supported React projects, including text/style edits, layers, insertion, reordering, undo/redo and save.
- Editable legend colors on the Diagram Studio canvas, plus Hexagonal checkout and Resilient catalog presets in architectural and complex sequence variants.
- Go lint fixes in the agent-control bridge; visual-editor source and dependency license disclosures included.

See [release notes](docs/releases/v1.0.32.md) for details and verification limits.

## [1.0.31] — 2026-11-14

Diagram Studio becomes a living view of the code, WebSocket messages are readable and the Hub mini game is off by default.

### Diagram Studio

- **Generate from Workspace.** The strip above the canvas turns the project selected in Code Studio into a diagram: services, endpoints, handlers, functions, topics, tables, OSGi bundles, flows and subflows, read from the indexes the IDE already builds (Go Semantic Workspace Graph and Flow Intelligence for Java/XML/OSGi). Five views of the same graph: System Architecture, Service Flow, Function / Call Flow, Endpoint Flow, OSGi / Legacy Flow. The analysis is local, read-only and refused for a project whose tools are not authorized.
- **From a node to its code, and back.** Right-click a generated node → *Open in Code Studio (Split Right)*: the diagram stays on the left, selected and zoomed as it was, and the file opens on the right at the definition. In Code Studio, *Show in Diagram Studio* highlights the node of the symbol under the caret. A link never opens a same-named file of another project: a closed session is refused.
- **Expand, search, hand off.** *Show Callers / Show Callees* grow the diagram one hop at a time; *Search* jumps to a service, method, endpoint, topic, table or file; endpoints open in the API Workspace, tables in Database Studio, topics in Broker Studio.
- **Refresh from Code.** Re-reads the sources and merges them into the open diagram: positions, sizes, labels, styles, manual shapes and connectors are kept, a node whose entity disappeared is marked stale, and unsaved editor buffers mark the diagram as based on the last saved sources.
- **Evidence is visible.** Every generated connector says how it was found (declared, derived, inferred, observed): inferred relations are dashed amber, observed ones animate. The native JSON keeps the source references; PNG, SVG and draw.io exports are pictures.
- **More starting points, with real icons.** *Event-driven with Kafka* (outbox, topic, three consumers, a search projection and a dead-letter topic), *Streaming analytics* (Kafka, Flink, ClickHouse, object storage, Grafana), *Microservices on Kubernetes* (ingress, services, database, cache and the telemetry path) and *CQRS with a read model*, drawn with the technology icons of the library. Connector labels get the room they need, so they no longer cover the shapes.
- **Legends are written in place.** Double-click the title or a row to type, Enter to keep it; a selected legend offers *+ Add row*. The inspector still edits colors and dashes.
- **Fixes found using the desktop app.** The canvas no longer grows past the window (a generated diagram was framed off screen), the zoom controls are no longer hidden by the page tabs, the library and the inspector step aside in the split beside Code Studio, *Open in Code Studio* reaches the line on the first file of a session, *Show Callees* on an endpoint adds its handler, and the context menu stays inside the window.
- **Simpler selection toolbar.** The toolbar above a selection shows named buttons (Duplicate, Group, Lock, Delete) and one *Align* menu with plain-language entries, instead of a row of unlabeled icons; layer order stays in the right-click menu.
- **MCP.** New read-only `diagram_workspace_overview` and `diagram_find_entity` tools: an agent lists what is worth drawing and finds an entity by stable id, file and line.
- **Renamed and redrawn.** The rail group *Document Studio* is now **Diagram Studio**, with a nodes-and-connectors icon in the rail and in the Hub.
- **Pages, legends, sticky notes, images.** A diagram has several pages (tabs bottom left). New legend shape with editable color rows, four sticky-note colors, and pictures dropped on the canvas (PNG, JPEG, GIF, WebP, SVG) that resize, move and connect like shapes. Right-click a shape for quick fill colors.
- **Icon library.** An *Icons* tab with two sets: 3,472 technology logos (languages, databases, Kafka and messaging, cloud, containers, CI/CD, observability, AI…) and 783 AWS architecture icons; category menu, instant search by name, category or alias, recently used icons, drag or click to place.
- **UML sequence diagrams.** Lifelines with a connection point on every row (messages stay horizontal), activation bars, loop/alt/else/opt fragments, sync/async/reply messages; *Sequence diagram from text* draws a whole diagram from Mermaid-style text, with a registration-and-login example and the orchestrated Saga as a colored sequence (`rect` bands). Double-click a crooked connector to straighten it.
- **draw.io and SVG.** Export and import `.drawio` (every page, styles, containers, connection points, bends); exported SVGs carry the editable diagram, and draw.io SVGs import as diagrams.
- **From Markdown and over MCP.** *New → From Markdown* turns components, steps, links and Mermaid blocks into a colored, laid-out diagram; the same parser powers the new `diagram_from_markdown`, `diagram_create` and `diagram_shapes` MCP tools, which write a file Diagram Studio opens.
- **Diagram Studio.** A Lucidchart-style diagram editor on an infinite canvas (React Flow): a searchable library of basic, flowchart, architecture, integration (Go/Java services, REST, SOAP, Kafka, Camel routes, Saga steps, OSGi bundles), UML (classes, actors, use cases), container, swimlane and note shapes; resize, rotate, inline text editing and several connection points per side; straight, Bézier and orthogonal connectors routed around nodes, with draggable ends, editable bends, arrowheads, dashes, labels and glowing data-flow pulses; alignment guides, snap to grid, multi-selection, group/ungroup, align/distribute, layers, locking, context menus, undo/redo and keyboard shortcuts; ELK auto-layout; a worked orchestrated-Saga example colored by role. A connector released on a shape attaches to it, and released on the empty canvas it grows a new connected shape, in line with the one it started from. Diagrams autosave as versioned JSON in the local store and export to PNG, SVG or JSON. Guide: `docs/DIAGRAM-STUDIO.md`.

### API workspace

- **Readable WebSocket messages.** Each message shows up to three lines of its payload in a larger font. The inspector gets more room and shows JSON as a tree three levels open (search, collapse, raw), plain text at a readable size; *Expand* (or a double-click on a message) gives it the whole panel.

### Hub

- **The mini game is off by default.** Turn it on in Settings → Feature Surface → *Hub mini game*.

## [1.0.30] — 2026-11-09

### Code Studio

- **Java decompiler.** Vineflower, installed once from the Java menu with a visible command, decompiles a `.jar`/`.war` of the project (*Decompile (Java)* in the tree) into a read-only cache, and libraries without a sources jar open decompiled in External Libraries. It runs on a JDK 11+ even when the project targets Java 6 or 8.

- **Saved changes reach Tomcat.** For Eclipse WTP projects the Java language server compiles into the output folder the `.classpath` declares (e.g. `build/classes`), which Tomcat publishes: no Ant build needed between an edit and a reload.
- **JUnit Plug-in Tests.** In a PDE workspace with a target, test files run inside Equinox like PDE's JUnit Plug-in Test (headless test application, fragments loaded through their host); Eclipse's RemoteTestRunner reports fill the Test tree. Tycho `eclipse-test-plugin` modules run with `mvn verify`.

### API workspace

- **WebSocket connections follow the network settings.** The handshake now goes through adOmnia's proxy (or the system's `HTTPS_PROXY`) and trusts the corporate CA, like HTTP requests already did: behind a corporate proxy or firewall, `wss://` endpoints that worked in a browser or Postman failed with `unexpected EOF`. It also offers permessage-deflate like browsers do. A refused upgrade now shows the server's status and answer, and a dropped connection says where to look.

### Hub

- **Mini game.** A knight runs through an endless side-scrolling strip at the bottom of the Hub: arrows run, Space jumps, X slashes, C casts the lightning, Esc pauses. Every 20 seconds a boss (a flying skull or a ghost) warns before it dives and drops a chest when beaten; chests give an extra heart, a wide golden slash or a shield. Ghosts fade in and out, big slimes split, frogs crouch before they leap. Keys are read only while the game has focus, so it never takes one from the Hub. Effects by pixelfx (MIT).

### Fixes

- The WebSocket round-trip tests accept the echo before the outbound event (they failed the v1.0.29 tag build at random); the CI downloads of hadolint and actionlint survive GitHub's transient 504s (actionlint is built from the Go module proxy).

## [1.0.29] — 2026-11-08

Release notes: [docs/releases/v1.0.29.md](docs/releases/v1.0.29.md).

### Code Studio

- **Comment colors (Better Comments).** TODO orange with background, `!`/ALERT red, `?`/QUESTION blue, `*`/IMPORTANT green with background, NOTE teal, `////` commented-out code struck through; now also in block comments, Javadoc, SQL `--` and `<!-- -->`.
- **Ant projects.** A `build.xml` without Maven or Gradle is detected as an Ant unit; its public targets appear in Run (default target first, descriptions shown, `test`/`deploy` grouped as Test/Run), with the project JDK. First step of legacy Java EE support.
- **Servlets and web.xml.** Servlets mapped in `web.xml` or with `@WebServlet` become Developer Context routes (one per `doGet`/`doPost`/…), so API Workspace, Mock, cURL and OpenAPI see WAR applications like Spring ones; framework dispatchers are skipped.
- **Tomcat server.** A web module runs and debugs on a local Tomcat (7+) like an Eclipse WTP server: private `CATALINA_BASE`, the exploded WAR published in place (Maven `target/<war>`, Eclipse `WebContent` with `build/classes`), chosen port and context path, Debug with JPDA and the Java debugger attached.
- **JAX-WS and EJB.** `@WebService` endpoints become SOAP routes (URL from `sun-jaxws.xml`, CXF or `/<serviceName>`) with their operations; the WSDL opens the class that serves it and the route opens the WSDL in SOAP Studio. `@MessageDriven` destinations become JMS topic entities; session beans and `@EJB` join the Java bean index.
- **JPA, JSP and EAR.** `persistence.xml` JDBC URLs become datasources (Oracle and SQL Server included) and `@Entity` classes tables; JSP pages under the webapp are `GET` routes and open with HTML highlighting; an EAR's `application.xml` context roots prefix the routes of its web modules. *Connect* on a database datasource always opens Database Studio.
- **Eclipse WTP projects.** Kepler Dynamic Web/EJB projects get their WTP containers resolved for JDT LS (Tomcat `lib` for the servlet and JSP APIs, `WEB-INF/lib`, dependent modules) through a shadow workspace, so the editor stops reporting `javax.servlet` as missing; Tomcat publishes their web root and the dependent modules' classes. Ant projects propose their `main` classes, run and debugged with the language server's classpath.
- **Tests of Ant and Eclipse projects.** They fill the Test tree, run on the JUnit Console Launcher (JUnit 3/4/5) with the language server's classpath; the launcher is installed once, visibly, from the Java menu.
- **Tomcat without CATALINA_HOME.** The Tomcat of a project is found from a shared Tomcat run configuration, the server runtime of the Eclipse workspace or the PATH, for the servlet API in the editor and for Run.
- **WildFly server.** A web module runs and debugs on a local WildFly / JBoss EAP 7+: private server base directory, the exploded WAR served in place as an unmanaged deployment, chosen port, configuration and context path (from `jboss-web.xml`), Debug with the Java debugger attached.
- **Rainbow brackets and HTML/XML tags.** Bracket pairs are colored by depth in every theme, with the active pair's guide highlighted; HTML/XML tag names share a color by nesting depth.

### Dependencies and fixes

- `github/codeql-action` 4.39.2, `github.com/xdg-go/scram` 1.3.0, `oxlint` 1.92.0, `tailwindcss` and `@tailwindcss/postcss` 4.3.5 (one Tailwind version in the build again), `vite` 8.3.6, `@vitejs/plugin-react` 6.2.1, `vitest` 5.1.0.
- The HTML/XML tag colorizer no longer risks exponential backtracking on a hostile `<!DOCTYPE [...]>` (CodeQL).

## [1.0.28] — 2026-11-07

Release notes: [docs/releases/v1.0.28.md](docs/releases/v1.0.28.md).

### gRPC

- **gRPC is a module with the API workspace's layout.** Calls are collection items (*New gRPC call*) in their own collections and tab strip: a request bar with address, service/method picker and Invoke/Stream, sections for Message, Metadata, Auth, Schema, TLS, Settings, Mock and Load test, the standard Response panel for unary calls and a live Stream panel for server, client and bidi streams. Calls are saved, exported with the workspace and take `{{variables}}`. The old gRPC panel is gone; its saved connections move into the module.
- **No reflection needed.** A call can be described by `.proto` files on disk (with import paths) or a protoset; invoke, streams, load tests and the mock all use it.
- **gRPC mock server** built from the `.proto`: rules per method, templated replies (`{{request.field}}`), status codes, delays, streams, reflection on.
- **Pooled connections**, one per server and TLS files, reused across calls.
- **Linked to code.** A Go service or a `.proto` rpc in Code Studio opens a call; a call shows *Served by Handler()* and opens the Go method or, for Rust, the `async fn` of the tonic impl; the `.proto` lens shows the same handler for both.
- **Flows and scripts.** Saved gRPC calls are Flow steps (status, assertions, variables from the reply) and run pre/post scripts.

### WebSocket

- **WebSocket is a module with the REST layout.** A connection is a collection item (*New WebSocket*) in the WebSocket module's own collections and tabs: request bar with `WS`/`WSS` and Connect/Disconnect, sections for saved messages, Params, Headers, Auth, Settings, Script, Mock and Parallel, and a Messages panel with filters, search, pause, export and an inspector. The old panel's connection and templates move into a tab the first time you open WebSocket.

### API workspace

- **Smart Split Workspace.** One screen for API, code and data: the split keeps code and request side by side and adds a third pane (Database Studio, Broker Studio, Logs) beside them; *Back to response* and Alt+← return to the previous screen. The split header shows the shared focus: project, service, route, handler, request and run.
- **API ↔ code link.** A request opens the handler that serves it and the endpoint browser lists the endpoints of the open projects; Go and Spring request bodies are filled from the code.
- **One-Click Debug Scenario.** Save a Debug Request with its environment, test data, breakpoints and check queries, run it again in one click and see what changed since the last run: status, time, body shape, assertions, code path, SQL, topics, error logs and query rows.

### Code Studio

- **External Libraries for Maven, Gradle, Python and native projects**, like Go: the libraries the build resolves, transitive ones included, with their sources to browse read-only. Maven sources come from the `-sources.jar` (*Download sources* runs the exact Maven command); in a pom.xml, *View source* and Ctrl+click on a `<dependency>` open the library's code.
- **Java RCP/PDE.** JDT LS works on PDE workspaces through a shadow workspace once a target platform is chosen; Eclipse applications (`.product`, `.launch`) run and debug from the OSGi Control Center; `plugin.xml` extensions and extension points with diagnostics; a Dependency Explorer for classes and packages; uses-constraint conflicts, export and p2.
- **Active directory pin.** A breadcrumb above the Project tree names the folder of the active file, tints its path and scrolls to the file.
- **Indent rainbow** in Python and YAML files.

### MCP

- **Project build tools.** `project_build_plan` and `project_build` plan and run the build of every unit through the language adapters (project wrappers first), with status, exit code, duration and output; nothing is downloaded.

### Fixes

- Translations of the endpoint browser and the WebSocket empty state in Chinese, Japanese and Russian, and `github.com/ulikunitz/xz` in Settings > About licenses.
- The gRPC load test reads gRPC status names in either spelling (`NOT_FOUND`, `NotFound`).

## [1.0.27] — 2026-11-05

Release notes: [docs/releases/v1.0.27.md](docs/releases/v1.0.27.md).

### Hub

- **Laser in the Hub.** A beam of light falls next to the clock and opens on the first section, in the dark themes. It draws at 30 fps at most and stops while the Hub is hidden.

## [1.0.26] — 2026-11-05

Release notes: [docs/releases/v1.0.26.md](docs/releases/v1.0.26.md).

### Fixes

- **Installer: installing several tools no longer hangs.** The confirmation grew taller than the window (4,400 px with 24 tools), so its buttons were out of reach, and it opened behind the Installer window; every confirmation now stays on screen, on top of any window, and scrolls. *Install selected* shows a progress bar with the current tool and a count.
- **Database Studio no longer crashes at startup.** The placeholder connection got a new id on every render until the connections loaded, an endless render loop (React #301) when the panel was restored at startup.

### Anthracite theme

- **A real theme next to Dark and White in the Hub.** `builtin-anthracite` replaces the base color derived from a single hex: surfaces, code colors, brackets by depth (yellow, pink, cyan), terminal and JSON use a palette measured on the reference screenshot, in Code Studio and in every other module.

## [1.0.25] — 2026-11-05

Release notes: [docs/releases/v1.0.25.md](docs/releases/v1.0.25.md).

### Find in Files: ripgrep, streaming and a virtualized list

- **The engine is ripgrep.** *Find in Files* now runs `rg --json` (bundled in the Windows, Linux and macOS packages, `ADOMNIA_RG` overrides the path) and keeps the existing `SearchProject` contract, so Replace in Files, the tree menu and the MCP/IDE callers are unchanged. The Go engine stays as the fallback when the binary is missing: search never stops working.
- **Typing is the search.** 200 ms after the last keystroke the query runs; every change cancels the previous job (the backend kills `rg`), so a slow scan can never overwrite newer results.
- **Results stream in.** The new `StartProjectSearch` / `CancelProjectSearch` bindings emit `search.matches` batches while ripgrep scans, followed by `search.done` (counts, elapsed, engine) or `search.error`. The panel fills progressively instead of freezing on a spinner.
- **Only visible rows are rendered.** The result list is virtualized with a fixed row height: file headers and matches become a flat list and React draws the viewport plus eight rows of overscan, so 10,000 hits scroll smoothly.
- **Errors are distinguished from empty results.** Exit code 1 is a successful empty search; exit code 2 (invalid pattern/glob, unreadable root) is reported as an error with ripgrep's message. `.gitignore` is honoured outside a Git checkout too, and the same directories (`vendor`, `node_modules`, build output) stay excluded.
- **Measured** (12,000 files / 720,000 lines, warm cache, Windows): the Go engine needs ~25–97 ms and ~85–90 MB of allocations per search; ripgrep needs ~45 ms streaming (~80 ms with `--sort path` for the synchronous preview) and ~2.5 MB. `BenchmarkSearchEngines` keeps the comparison runnable.
- **Distribution and licenses:** `scripts/fetch-ripgrep.mjs` downloads the pinned 14.1.1 asset, verifies its published SHA-256, stages it under `build/rg/`, and the NSIS installer, the macOS app and the Linux tarball ship the binary with `LICENSE-MIT` and `UNLICENSE`; `NOTICE.md` records the dual MIT/Unlicense.
- **Installable from the Installer too.** *Code Studio → Installer → Go tools → ripgrep* shows whether the fast engine is in use and, on a build without a bundled binary, downloads the pinned release into the managed tools folder with the same SHA-256 verification (Windows, Linux and macOS).

### Flow Intelligence: runtime evidence in the Explorer

- **The running framework now backs the graph.** With Equinox started from the OSGi Control Center, *Runtime* in the Flow Explorer correlates the snapshot with the flow graph: ACTIVE bundles (marked in the flow list and in the trace), registered services with provider and the consumers the console reports, and how many edges the runtime proves. `flow_runtime` exposes the same evidence to agents; METHOD-level call paths deliberately keep their static confidence because observing them needs bytecode instrumentation.
- **Same engine, one cache.** `FlowRuntime` on the Code Studio service reuses the cached Flow index and the runtime snapshot; the MCP tool `flow_runtime` uses the MCP-owned runtime (`osgi_runtime_start`). No second graph, no duplicated analysis.
- **The index survives a restart.** Discovery is saved in the adOmnia data folder (never in the project) keyed by the fingerprint of the Java/XML sources and `.adomnia/flows.json`: a matching fingerprint loads immediately, any source change invalidates it. A synthetic 300-bundle workspace guards discovery time, the bounded trace and cyclic calls.
- **Tested:** a Go test builds a small flow graph and a synthetic runtime snapshot (ACTIVE/RESOLVED bundles, provider, consumer `com.acme.ui_1.0.0 [2]`) and checks active/unmatched lists, cleaned consumer names and the observed edge count; the MCP test asserts the clear error when no runtime is running. go test ./internal/flowintel ./internal/codestudio ./internal/adomniacli and tsc are green.
### Flow Explorer: the execution path in the IDE

- **A real panel, same engine as MCP.** *Java → Flow Explorer…* opens the Flow Intelligence graph: search over flows/subflows/methods with a bundle filter and a kind filter, and the execution path rendered by depth and grouped by OSGi bundle (Down / Up / Both, depth 1–8). Selecting a flow shows what it calls, who calls it, the impact of a change and the evidence behind every link.
- **Impact and evidence.** The Impact tab lists direct callers, the flows that can break, the bundles, the DS services and the external systems (SOAP/REST/DB/queue) on the way; Evidence shows each incoming/outgoing relation with its confidence (declared, derived, inferred) and the source snippet, with one click to the exact line.
- **Bindings on the same Go code as the MCP tools:** `FlowOverview`, `FlowSearch`, `FlowTrace`, `FlowFindPaths`, `FlowImpact`, `FlowExplain` on the Code Studio service; the index is cached per session and invalidated by a write or an explicit refresh. OSGi types/methods/flows now carry their bundle as an attribute, so the panel groups a trace without extra round trips.
- **Tested:** Go service test end to end (overview, search, trace from a flow, upstream impact, explanation with source, path finding, refresh sees a new file) on a trusted project; `tsc --noEmit`, the frontend build and `go test ./internal/codestudio` are green.
### Flow Intelligence: flows, execution paths and confidence, over MCP

- **The graph gains an execution layer.** `internal/flowintel` fills the existing Semantic Workspace Graph (no second engine) with flows, subflows, Java types/methods/calls, OSGi bundles, Activators, Declarative Services and external systems. Every edge carries its confidence: `declared` (config/XML/annotation), `derived` (target resolved in the workspace), `inferred` (name/import heuristic) or `observed` (runtime, reserved for live tracing).
- **Adapters, not one framework.** A declared `.adomnia/flows.json` (id, kind, method, subflows, flowsTo, calls, external), generic XML (`<flow>`, `<subflow ref>`, `<call flow>`), Java annotations (`@Flow`/`@Subflow`) and OSGi metadata are read together; a proprietary format means a new adapter.
- **Java without JDT everywhere.** A comment/string-aware reader extracts package, types, methods, annotations and calls with file and line. It never claims semantic precision: a call matched only by a unique method name is `inferred`, the same class or a known receiver type is `derived`.
- **Queries** over the cached index: `Trace` (downstream/upstream/both, depth-bounded), `FindPaths` (shortest routes with the weakest confidence), `Impact` (flows, bundles, services and externals that reach a node) and `Explain` (incoming/outgoing relations with the reason and the source snippet). Discovery is bounded (20k files, 1 MiB each, ignored build/VCS folders) and cached per workspace; a write invalidates it.
- **MCP:** `flow_discover`, `flow_trace`, `flow_find_paths`, `flow_impact`, `flow_explain`, read-only and rooted at the project folder; asking for a method by name resolves to the flow that runs it. The IDE panel and live tracing are the next phases.
- **Tested:** Go tests with a legacy-style fixture (declared, XML, Java annotations, OSGi bundle/Activator/DS, SOAP class) for discovery counts/adapters, trace confidence, upstream impact, path finding and explanation; MCP tests for the five tools, the flow-over-method resolution and the cache/refresh behaviour. `go test ./internal/flowintel ./internal/adomniacli` and `go build ./...` are green.

### MCP: the running framework and workspace visibility

- **The runtime is on the other end of the wire too.** `osgi_runtime_start` launches the compiled bundles in Equinox on the project JVM (project JDK, else the newest installed one Equinox 3.9 can run) with the console on an ephemeral loopback port, waits for the framework to settle and returns the same snapshot the IDE shows: ACTIVE bundles with the first activation time, framework start level, service registry, Equinox `diag` text, and the runtime diagnostics. `osgi_runtime_snapshot` refreshes it, `osgi_runtime_stop` stops the JVM and removes the overlay; the process belongs to the MCP server and is killed when it exits (including Ctrl+C on a terminal client). Starting/stopping needs `--write`, because it executes code; reading the snapshot does not.
- **An agent can see the workspace before asking questions.** `workspace_overview` returns languages and build markers (Go, Java, Rust, Node, Python, PHP, Ruby, C/C++, Docker, Eclipse, OSGi), file/folder counts, the most common extensions, the top-level entries, the project JVM and, for a PDE workspace, bundle/resolved/issue counts, Activators, target and runtime state. `workspace_find_files` locates files by path substring or glob (`*.java`, `plugins/*/META-INF/MANIFEST.MF`) with a bounded, ignore-aware walk. Both are read-only and keep big workspaces fast.
- **Verified:** Go tests for the two new tools and the runtime gating/status; a full stdio handshake against the built executable (`initialize`, `tools/list` → 41 tools, `osgi_workspace`, `workspace_overview`, `osgi_resolve` on a fixture workspace returning the expected counts). A live Claude Code run could not be executed because the account hit its weekly usage limit; the protocol is the standard stdio MCP, so any client that launches `adomnia.exe mcp <project> [--write]` sees the same tools.

### MCP: the OSGi workspace in read and write

- **`adomnia mcp` now speaks Code Studio.** The project folder passed to the server is also the default workspace, so an agent asks the same engine the IDE uses: `osgi_workspace`, `osgi_bundles` (state/Activator/start level, full-text query, source/state/issues filters, limit+offset paging for very large workspaces), `osgi_bundle` (manifest, wiring, diagnostics, Activator lines, services, impact, focused graph), `osgi_search`, `osgi_impact` (bundle or class), `osgi_diagnose`, `osgi_resolve` (any MANIFEST.MF or existing bundle against the active target), `osgi_target` (active target and comparison). The app does not need to be open: the folder, its `.adomnia/eclipse-target.json` and the target index are read directly.
- **Writes are opt-in and confined.** `--write` (or `ADOMNIA_MCP_WRITE=1`) enables `osgi_set_target`, `osgi_manifest_set` (header rewritten preserving order, line endings and the rest of the manifest, re-parsed before saving), `osgi_manifest_requirement` (append a clause, or add the missing range to an existing unversioned one: the usual fix for an unresolved import), `osgi_import_plugins`, `osgi_add_target_jars`, and `workspace_read_file` / `workspace_write_file` / `workspace_list_files`. File writes are atomic, limited to the workspace (traversal and symlink escapes refused), 4 MiB, and accept an expected SHA-256 so a concurrent edit is never overwritten. The explorer cache is invalidated after every write.
- **Tested:** new Go tests build a PDE workspace with a target, then drive the tools through the server and through the real stdio entry point: overview/filters/paging, bundle detail/impact/diagnostics, manifest resolution (resolved and version-conflict), target info, manifest and requirement edits, read/write, traversal refusal, stale-hash refusal, file listing and write opt-in. `go test ./internal/adomniacli ./internal/eclipsepde` is green.

### Declared languages: coverage from standard reports

- **lcov, Cobertura/Scoverage and Ruby SimpleCov are read after every declared test run**, when the project already writes a standard report (`coverage/lcov.info`, `lcov.info`, `coverage.xml`, `cobertura.xml`, `target/scoverage-report/scoverage.xml`, `coverage/.resultset.json`, …). The neutral `CoverageReport` (files, lines, covered/statements) reaches the existing Coverage view; the parser's test events are untouched.
- **No flag is forced**: a toolchain that needs project configuration to emit coverage (Dart VM JSON, `mix test --cover` text, luacov, Devel::Cover, hpc, Zig) still needs its own setup; when it writes lcov/Cobertura, the view works.
- **Verified:** lcov and Cobertura fixtures plus the parser wrapper in `internal/languages/declared/coverage_test.go`; declared and testing packages green.

### .NET: the unit's SDK is named, not guessed

- **`global.json` per unit.** C#/F# runs and debugs read the nearest `global.json` (bounded walk) and know the requested `sdk.version`/`rollForward`; commands execute in the unit directory, so the `dotnet` muxer already selects that SDK.
- **Actionable missing-tool error.** Without `dotnet` on PATH the error now says which SDK the project requests and which file asked for it, instead of a generic “install the .NET SDK”.
- **Verified:** unit detection + `global.json` fixture in `internal/languages/declared/dotnetsdk_test.go`; full declared package green.

### Live Preview: non-dev server scripts

- **Live Preview now attaches to scripts that are not called `dev`.** After the known names (`dev`, `start:dev`, `start`, `serve`, `develop`, `preview`), `pickDevScript` falls back to the first script whose command is a server (`vite preview`, `next start`, `serve -s dist`, `http-server`, `nodemon`, `node …`) and skips build/test/lint/tsc/format scripts.
- **`next start` is recognised as Next**, so the preview choice shows `run start:prod` (or the real script name) instead of only `run dev`.
- **Verified:** `TestInspectDevScriptAndTool` covers preview, start:prod, serve:prod and rejects `vite build`; full `go test ./internal/languages/web` green.

### TOML: local completion and live syntax diagnostics

- **Completion without a language server:** table headers already in the file plus the usual manifest tables (`package`, `workspace`, `project`, `tool`, `profile`…) and the keys declared in the current table; after `=` it suggests booleans, strings, arrays and inline tables.
- **Continuous syntax diagnostics:** the editor reuses the same `@taplo/lib` WASM engine as the formatter after a short debounce, marks the parse error at its line/column, and clears the marker when the document is valid again. No network, no schema fetch.
- **With `taplo` installed** the language server still adds its schema-aware completion and diagnostics; the local path is the fallback, not a replacement.
- **`.taplo.toml` formatting options are honoured.** The formatter reads `[formatting].indent_string` and `trailing_newline` from the project root through the new confined `GoIDE.ReadTextFile` (UTF-8, ≤256 KB, inside the project) and lets them override the editor defaults.
- **Verified:** `tomlIntelligence.test.ts`, `taploConfig.test.ts`, `tsc --noEmit`, `npm run build`; `go test ./internal/codestudio -run '^$'` compiles the new binding.

### Developer Context: datasources from C#, Rails and Laravel manifests

- **`appsettings*.json`** — ASP.NET Core `ConnectionStrings` become `datasource` entities (SQL Server, PostgreSQL, MySQL/MariaDB, MongoDB, SQLite heuristics; ADO.NET `Server=…;Database=…` and URL forms). Passwords are never read into an entity.
- **`config/database.yml`** — Rails environments (`postgresql`, `mysql2`, `sqlite3`, `sqlserver`, `mongodb`) with host/port/database/username; ERB placeholders are skipped rather than guessed.
- **Laravel `.env`** — `DB_CONNECTION`/`DB_HOST`/`DB_PORT`/`DB_DATABASE`/`DB_USERNAME` become one datasource instead of only loose env vars.
- **Kafka topics from configuration** — `appsettings.json` topic lists (only when the document mentions Kafka, to avoid generic `Topics` false positives) and `.env` `KAFKA_TOPIC`/`KAFKA_TOPICS` become `topic` entities with `broker: kafka`, `declFile`/`declLine`, so Kafka/Broker Studio see C#/Laravel topics like Go and Rust ones.
- **Verified:** `internal/devcontext/manifests_test.go` (connection string, Rails merge keys, Laravel group, no password attribute, JSON/env topics); full `go test ./internal/devcontext` green.

### Declared languages: real test trees for eight ecosystems

- **Dart, Ruby, Perl, Elixir, Lua, Scala, Zig and Haskell now report tests in the Code Studio tree.** Dart reads `dart test --reporter json` line by line, Ruby reads RSpec's `--format json`, Perl parses TAP from `prove --verbose`, Elixir parses `mix test --trace` (ExUnit), Lua parses busted's JUnit output on stdout, Scala reads the JUnit XML sbt writes in `target/test-reports`, Zig parses its runner lines, and Haskell reads Tasty's `--xml` report. Failures carry the source file and line where the format provides it.
- **CTest finds the configured build directory.** `ctest` no longer assumes `build/`: it looks for `build/`, `cmake-build-*`, `build-*` and `out/build/*` through `CTestTestfile.cmake`, and otherwise fails with “run `cmake -B build` first” instead of an opaque test error.
- **The test tree keeps a failure location reported on the result event**, not only on a following output line; this is what lets the new parsers open the failing line.
- **Rerun a single test.** The test detail has a *Rerun* action that asks the runner for one test instead of the whole suite: Go `-run`, Dart `-n ^name$`, RSpec `-e`, busted `--filter`, Elixir `path:line`, Scala `testOnly * -- -z`, Haskell Tasty `-p/…/`. Zig and Perl have no reliable single-test filter and answer with “rerunning a single test is not supported … yet” rather than silently running everything.
- **Verified:** parser tests for every format plus the CTest build-directory test (`internal/languages/declared/testparsers_test.go`); `go test ./internal/languages/declared ./internal/ide/testing` green. No real toolchain for those eight ecosystems is installed on this machine, so the commands themselves still need a run elsewhere; Scala shows a tree only when the project enables ScalaTest's JUnit reporter.

### Project Explorer: fast folders, lazy metadata, streaming and per-row rendering

- **A 50,000-file folder no longer costs a 50,000-entry read.** `ListDirectory` reads the folder in chunks (256 entries, then 1,024) and stops as soon as the explorer's visible limit is reached — the same "produce until the consumer says stop" the Yazi scanner uses. 50k files: **50.4 ms → 7.9 ms**, 11.2 MB → 0.8 MB per expansion; 10k: **11.2 ms → 2.9 ms**. A 100-file folder pays ~0.2 ms more for the chunking; 1k and above are faster.
- **Cheaper per entry.** One `filepath.Rel` per folder instead of one per entry, paths joined from the relative base, and case-insensitive sorting without allocating a lowercase copy per comparison (ASCII fast path, Unicode fallback).
- **Lazy metadata.** A listing no longer calls `entry.Info()`: the tree renders name, folder/file kind, ignore state and language, so `size` and `modifiedAt` are no longer read (a stat per entry on every expansion) nor serialized (`omitzero`). Folders that need metadata ask for it explicitly. Broken symlinks now appear in the tree instead of being silently dropped by a failed stat.
- **Streaming first page.** `StartDirectoryStream` returns the first 250 entries immediately and completes the sorted listing with a `directory.entries` event carrying the same stream id (called by name, with a transparent fallback to `ListDirectory` on runtimes that do not expose it). A chunk that overtakes its response is buffered by stream id; a newer scan makes old chunks irrelevant. The tree keeps its loading spinner until the stream finishes.
- **Per-row rendering and browser virtualization.** The marks map is rebuilt on every diagnostic/Git change, but each row now re-renders only when its own mark changed (value comparator on `vcs`/`problem`/`problems`/`testFailed`); off-screen rows use `content-visibility: auto` with an exact intrinsic height, so thousands of expanded rows stay cheap without a JS windowing layer.
- **No duplicate scans from the UI.** `loadDirectory` shares an in-flight request for the same session+folder, and a forced refresh (user Refresh, ignored-files toggle) invalidates an older answer so a slow scan can no longer overwrite a newer one.
- **Benchmarks:** `BenchmarkListDirectory` / `BenchmarkListDirectoryBaseline` in `internal/codestudio/documents_bench_test.go` cover 100 / 1k / 10k / 50k files and the nested-folder case, with the previous implementation kept as the baseline. New tests cover the stream (first page + event, small folders, chunk-before-response) and the mark comparator.

### OSGi: the target from a parent pom, and diagnostics that do not cry wolf

- **Tycho targets follow the parent chain.** `<repositories>` are commonly declared once in the parent pom (earth.sci keeps them in `parent-pom.xml`, next to the aggregator): *Target from pom.xml* now reads `<parent><relativePath>` (default `../pom.xml`, an empty `<relativePath/>` disables the local lookup), inherits and merges the properties (the child wins) and the repositories (deduplicated, the child's first), and keeps the modules of the opened aggregator. Earth.sci now yields its three p2 repositories (Luna, e4, Sapphire) and 39 required units instead of "this pom.xml declares no p2 repository".
- **A bundle for another platform is not an issue.** A workspace bundle whose `Eclipse-PlatformFilter` selects another OS/architecture is reported as *info* — "Bundle for another platform", no fix suggested — and no longer inflates the Issues card: a project that ships a fragment per platform (WorldWind, JOGL, GDAL) no longer shows ~20 red issues on every machine. A fragment whose host may still come from the target is no longer an error before a target is chosen. On earth.sci the Control Center goes from 23 issues to 0 (22 informational rows remain).
- **No more JDT LS on a PDE workspace.** Eclipse JDT LS cannot read a target platform, refuses Java below 1.8 and does not know the PDE natures, so opening a Tycho project filled Problems with ~640 false errors ("Compiling for Java version '1.6' is no longer supported", "Unknown referenced nature: org.eclipse.pde.PluginNature", unresolved `java.util.jar.Pack200`) while the project was fine. The Java adapter now declares the workspace unserviceable (`language.ServerBlocker`), the host reports the server as not used with that reason and never starts it: the editor keeps the local Java analysis, and *Build OSGi Bundles* compiles with the target's ECJ on the project JVM — which is also the only path that still compiles Java 1.6. Earth.sci now opens with zero Java problems instead of 641. The same policy covers a plain project that declares Java 1.6/1.7 in Maven (`maven.compiler.source/target/release`) or Gradle (`sourceCompatibility`): the server is not started there either, and the project is built with the JDK selected for it.
- **Clearer toolchain errors.** The build error no longer calls the (possibly absent) target "this target", and the launch error says "this Equinox generation" instead of assuming Kepler 3.9.
- **Verified:** new Go tests for a parent pom with `<relativePath>`, the default `../pom.xml`, the empty relativePath, the platform-filter severity and the pre-target fragment; `go test ./internal/eclipsepde ./internal/codestudio`, and a read-only run on the real earth.sci workspace. The desktop panel has not been re-clicked after the change: it needs a rebuild/restart.

### OSGi Control Center (R2): the runtime adapter — ACTIVE, services, activation order

- **The framework is asked, not guessed.** *Runtime → Start runtime* launches the compiled bundles in Equinox on the project JVM with the console on an ephemeral loopback port, then reads `ss`, `startlevel`, `services` and `diag` from the running framework. No instrumentation and no newer Java: it uses the console bundles a Kepler target already has.
- **Real states.** Bundles become **ACTIVE** only from the runtime snapshot; the explorer cards switch to *Bundles / Active / Resolved / Issues* and the navigator shows ACTIVE with the first activation time. Stopping the runtime (or the process exiting) removes the overlay instead of leaving stale green rows.
- **Startup profiler.** The console is polled while the framework settles; the first observation of ACTIVE per bundle is the activation order, with the slowest activations called out. Measured, not inferred.
- **Service Registry Explorer.** The registry is parsed from `services`: interface, service id, provider bundle (correlated from `service.bundleid`) and the *Used by* consumers the console lists.
- **Equinox diagnostics.** A workspace bundle that stays INSTALLED gets the framework's own `diag` text as evidence, in *Diagnose* and in the Runtime tab; a RESOLVED eager bundle that never activated is reported with the framework start level, while a lazy one is left alone.
- **Tested:** parsers against both console layouts (classic and bracketed `ss`), telnet/ANSI cleaning, the console client against a fake TCP framework (negotiation, banner, prompt, command echo), correlation of states/services/diagnostics, and the service capture path against a fake console; full `go test ./internal/eclipsepde ./internal/codestudio` is green. Not yet verified against a real Eclipse target on this machine.
- **Gap analysis against a real Eclipse.** A Kepler SR2 JEE installation was inspected as shipped (812 bundles, 19 exploded, 155 features, `bundles.info` + simpleconfigurator, p2 profile `epp.package.jee`, `artifacts.xml`, `eclipse.ini` product/launcher, `dropins`, `org.eclipse.update.configurator`; `org.eclipse.pde.build` is not in the JEE package). The Control Center reads the installation as a folder of bundles, which is enough for resolution, but **features, the p2 profile/IU state, `bundles.info`, product/launcher, dropins, `Require-Capability`, `uses:`, `Bundle-NativeCode`, plugin.xml and PDE export are still not modelled**; the full list with impact and the recommended order is in `adomnia-osgi-control-center.md` §10–§12 (the planning document next to this repository).

### OSGi Control Center (P0): explorer, focused graph, activator inspector, diagnostics, impact

- **One panel answers three questions: why it does not start, who uses it, what breaks.** The *OSGi Control Center* replaces the bundle list: summary cards (Bundles / Resolved / Lazy / Issues) are filters, the navigator shows state, Activator and declared start level for every bundle of the workspace and of the target, and selecting one opens the detail: diagnostics, wiring, Declarative Services, consumers, tests and the checks to run before shipping.
- **Instant search.** The backend indexes symbolic name, version, Activator, exported/imported packages, vendor and manifest text once per session; each keystroke searches that hot index (no manifest is re-read) and says which field matched. The index is dropped on Reindex, on a target change, on an import/remove and by Refresh.
- **Right-click import in the Project view.** An OSGi workspace gets an **OSGi** submenu on the project root and on any folder: *Import Plug-ins…* (the native multi-select dialog, progress bar and Cancel of the panel), *Control Center…*, *Build Bundles*, *Run in Equinox*. A Java workspace without bundles yet shows only *Import OSGi Plug-ins…*, because importing is how it becomes an OSGi workspace; a file never shows project-level actions.
- **Bundle Diagnostics, with causes instead of red rows.** Version conflicts are distinguished from missing bundles (`provider present, range not satisfied`, with the range and the versions found), BREE is checked against the project JVM, singleton duplicates and duplicate bundles are reported, orphan fragments and `Eclipse-PlatformFilter` are explained, and a failure two hops away is shown with its chain. `RESOLVED` is never a warning: a lazy bundle is *"ready, not yet active (lazy)"*, and an eager bundle that `osgi.bundles` does not start says so with the start level.
- **Activator Inspector.** `Bundle-Activator` is modelled with `Bundle-ActivationPolicy` and the Eclipse 3.x headers (`Eclipse-LazyStart`/`Eclipse-AutoStart`) still found in Kepler bundles; the panel opens `start(BundleContext)`/`stop(BundleContext)` at their line and sets breakpoints through the Java debugger. A class inside a `Bundle-ClassPath` jar is reported as such instead of guessed.
- **Dependency Impact Analyzer.** For a bundle (or a workspace class) it lists direct and transitive consumers with the exact requirement, the services they consume (from the DS descriptors), the affected test bundles (PDE `*.tests` fragments and JUnit users), and the checks to run. Incompatible ranges are flagged in the consumer itself.
- **Focused dependency graph.** Only the subgraph around the selected bundle (depth 1 or 2): requirements, the providers chosen by the resolver, the consumers, and the dangling edges. Bounded, so a workspace of 500+ bundles stays responsive; each edge carries the requirement text.
- **Target Platform Manager.** Compare the active target with another folder, Eclipse installation or `.target` (added / removed / version changed), and add loose JARs to a folder target after validation (each JAR must really be an OSGi bundle; a `.target` or an Eclipse installation is refused).
- **Verified:** new Go tests for activators (policy, lines, `src` convention), start-level parsing, diagnostics (version conflict, missing package, BREE, platform filter, lazy, singleton), explorer summary/search, impact (consumers, services, tests, class resolution), focused graph, target comparison, loose-JAR import and the service cache/invalidation; `go test ./internal/eclipsepde ./internal/codestudio`, `tsc` and the frontend build pass. The panel has not been clicked through in the desktop app yet.

### OSGi: the target comes from the pom, the manifest is checked, an import can be stopped

- **Target platform from `pom.xml`.** Tycho resolves its repositories against the requirements of the bundles, so a project that declares its target in Maven no longer needs a hand-written `.target`: *pom.xml* in the OSGi panel reads the p2 repositories of the build (`${properties}` included, Maven repositories skipped, unresolved properties named), seeds them with the `Require-Bundle` ids the workspace still needs and writes `.adomnia/tycho.target`, which then becomes the active target. The existing p2 download fetches only that closure instead of a whole Eclipse release. Package imports that no seeded bundle pulls are not seeded: they still appear in the report.
- **The manifest is checked while you type.** New markers for `.mf` / `MANIFEST.MF`: malformed lines, duplicate headers, lines longer than the 72 bytes the format wraps at, a header one letter away from a real one (`Bundle-SymbloicName` → `Bundle-SymbolicName`), an invalid `Bundle-Version`, and a bundle without `Bundle-ManifestVersion` (which Equinox then reports as a resolution failure far from the cause). A header nobody knows and no known header resembles stays quiet: custom headers are legal.
- **An import can be stopped, and undone.** Progress arrives as `osgi.import.progress` (folder, done/total, current file) with a Cancel button; a cancelled import keeps nothing it had not finished. Bundles under `plugins/` of the workspace show a Remove action with an inline confirmation; the Go side refuses any name with a separator or a path outside `plugins/`, so a mistaken click can never delete a project the user owns elsewhere.
- **Verified:** Go tests for the pom reader (properties, Maven repositories, seeds), the generated `.target` (read back by the same parser), cancellation and the remove guard; frontend tests for the manifest checks. The panel itself has not been opened in the desktop app yet.

### OSGi: the manifest, its emblem, and many plug-ins in one workspace

- **`.mf` files have their own emblem.** `MANIFEST.MF` and every `.mf` show the red/black MF ring in the tree and in the editor tab, before the generic/extension rules. The dark half of the mark follows the theme (`currentColor`) instead of staying black: a fixed black disappears on the Code Studio background.
- **The manifest is coloured, not plain text.** A dedicated Monaco language (`manifest`) highlights the header name, the `:` separator, `;attribute:=value`, operators, OSGi versions (`1.0.0.qualifier`), booleans, quoted values and `{{variables}}`; continuation lines, which start with a space, are read as part of the value. The editor language comes from the backend (`languageForPath`), so the tree, the commit diff and the search preview all agree.
- **Import plug-ins… in the OSGi panel.** One native multi-select dialog copies the chosen Eclipse plug-in projects into `plugins/<name>` of the open workspace, so several repositories become bundles of the same project and resolve each other instead of only against the target. The import never overwrites: an existing name, a folder without `.project` and a folder already inside the project are reported one line each. It skips `.git`/`.svn`/`.hg`, `bin/`, `target/` and `node_modules` (an imported plug-in must not become a nested repository, and those folders are regenerated), never follows links, and removes what it wrote if a copy fails. The panel then shows the merged bundle list and the target resolution without reopening.
- **Verified:** unit tests for the import (two repositories into one workspace, refusals, prefix trap `C:\work` vs `C:\workx`), the icon mapping (`.mf` yes, `manifest.json` and `.mft` no) and the language mapping in the backend. The emblem and the grammar are checked only by those mappings: the panel has not been opened in the desktop app yet.

### Send many requests at once, from the HTTP core

- **Batch executor in the HTTP core.** `ExecuteHTTPBatch` sends a batch concurrently: either unrelated requests, each with its own method, headers and body, or one base request expanded over a list of bodies. A bounded pool keeps at most the requested number in flight (default 4, maximum 64, 500 items per call), responses come back in input order with their index, one failing request never aborts the others, an optional deadline caps the whole call, plugin hooks (`onSend`, `onRequest`, `onResponse`) run on every item, and each body variant gets a deterministic id, so `CancelHTTP` can abort one copy. The executor shares the single-request path (`executeWithTransform`), so both obey the same TLS, hosts map, PSD2 and cookie rules.
- **Freed sockets, not just responses.** Each call builds its own transport (TLS, hosts map and PSD2 differ per request) and now closes its idle connections when it finishes, instead of leaving them to the garbage collector.
- **Hidden fan-out in the API workspace.** `Ctrl/Cmd + Shift + Enter` opens a small panel that repeats the active request N times with an in-flight limit, or with one body per copy (one JSON body per line, or a JSON array), and lists every status, duration and size; clicking a row shows that response in the Response panel and `Esc` cancels or closes. There is no button, menu entry or palette command for it. Preparation (vault, auth, cookies, TLS) runs once, so every copy shares the same credentials and differs only by its body; `sendRequest` now exposes that step as `prepareExecution`, so the two paths cannot drift.

### Legacy OSGi projects: the real reason, the right fragment, a target that indexes in a moment

- **Missing dependencies are named, not repeated.** When a bundle cannot resolve its `Require-Bundle`/`Import-Package` against the target, the build now leaves it out and says why (*"not compiled: its required dependencies are missing from the target"*), and the bundles above it are skipped with the dependency that blocks them. Before, they all compiled anyway and produced thousands of compiler errors that all said the same thing; *Build* with nothing compilable now fails with the first real missing dependency. The same skip reasons appear in Problems after a build.
- **Fragments follow the JVM, not the machine.** Compilation uses the fragment matching the host platform, and falls back to another platform's fragment when the target has none for this machine (a 32-bit Eclipse target compiled on a 64-bit host). At launch, a host whose fragments are all for another architecture is reported as a warning (*"the target has no fragment of it for win32/x86_64: use a JVM and a target with the same architecture"*) instead of failing later inside Equinox with *"The System Bundle could not be resolved"*.
- **The JVM architecture is read from the executable header** (PE, ELF, Mach-O), without running it: a 32-bit JVM on a 64-bit Windows is the case that matters.
- **Select JDK accepts an unzipped archive:** a folder whose JDK is one level down (the usual `<name>/bin/java` after extracting a zip) now works; a folder holding two JDKs is refused, because the choice is the user's.
- **The target platform indexes in parallel.** Reading the manifests of a target is I/O and antivirus bound, and it used to be serial: the first index of a real Eclipse install (1078 bundles) took **46 s on this machine** and looked like a freeze; it now takes **102 ms** (measured with the same folder, same process, warm cache excluded). The walk stays serial — it decides what is a bundle — while manifests are parsed by up to 8 workers and added in the original order, so the index and its problems are deterministic. Cached p2 bundles are read the same way.
- **Measured on a real project:** the Camunda Modeler 3.1 workspace (Tycho, 3 bundles) with a bare Eclipse SDK as target reports its 15 unresolved requirements (Graphiti, EMF Transaction, BPMN2…) in 36 ms after indexing — the target, not the resolver, is what is missing. Opt-in tests can repeat it on any machine: `ADOMNIA_TEST_KEPLER` (Eclipse folder) and `ADOMNIA_TEST_JDK6` (JDK 6 home).

### Git status and project analyses stop repeating work

- **The VCS bar no longer reads the history.** Every save used to pay for a full Git overview — `git log --all` (80 commits), all branches with their upstream and dates, remotes and stashes, about nine git processes — only to draw a branch and a dirty count. The status bar now reads the working tree, HEAD and the local branches: five processes, no history. The same change removes a second `git status --porcelain` that the Git panel's overview ran right after the first.
- **Repository reads are cached for a second.** The status refresh after a save, the Git panel opening and the changed-files lint read the same state, so they now share one read. Concurrent callers wait on a single build instead of spawning their own git. The cache is dropped by every git command that can write (commit, checkout, stage, stash, pull, push, worktree, bisect…) and by the project watcher on every batch of file changes, so a save shows up immediately; the one-second window only covers writers outside adOmnia, such as a terminal.
- **Remote branches are finally marked as remote.** The list was parsed from the short refname, where a remote branch is `origin/main` and has no `remotes/` prefix, so every branch looked local: the Git panel filed them all under *Local* and a checkout could be attempted on a branch that only exists on the remote. The parser now reads the full ref (`refs/heads/…` against `refs/remotes/…`) and drops the `origin/HEAD` alias.
- **Finding repositories no longer walks the project on every save.** The list changes only when a `.git` appears or disappears, so it is kept for a minute — two seconds while there is no repository at all, so a `git init` from the terminal reaches the VCS bar without restarting the session.
- **Architecture and documentation are computed once per change, not once per panel.** `AnalyzeArchitecture` runs `go list` and a full type check; Architecture Explorer, API Contract, Memory Model and the workspace graph all asked for it, so opening a second panel repeated seconds of work. The Docs panel re-parsed every package and `.proto` file on each open. Both results are now kept per session and reused while the files they read stay the same: the watcher generation is the fast path, a fingerprint of the files is the check, and a partial watcher falls back to the fingerprint. A `.proto` edit invalidates the documentation too. The values are dropped when the session closes.

### Performance measurement and acceptance records

- **Input-to-paint, completed for the baseline protocol:** the renderer window now reports **p99** and the renderer **long tasks** (count, total, worst) next to p50/p95/max, captured through `PerformanceObserver('longtask')` only while a scenario recording is active. `scripts/perf-scenario-report.mjs` aggregates them and keeps recordings made before these fields readable instead of turning them into zeros.
- **Opt-in regression gate:** `node scripts/perf-scenario-report.mjs <dir> --max-input-p95 50` exits non-zero when a scenario exceeds the budget **or has no measurement at all**, so the gate cannot pass on an empty recording. No workflow runs it: only the declared test machine produces comparable numbers.
- **Language capability matrix:** new [docs/LANGUAGE-CAPABILITY-MATRIX.md](docs/LANGUAGE-CAPABILITY-MATRIX.md) separates implemented capabilities from verification state, and is **generated from the language registry** — `TestCapabilityMatrixDocumentMatchesRegistry` fails when an adapter or the page drifts (regenerate with `ADOMNIA_UPDATE_MATRIX=1 go test ./internal/codestudio -run TestCapabilityMatrixDocumentMatchesRegistry`).
- **Desktop acceptance checklist:** new [docs/ACCEPTANCE-DESKTOP.md](docs/ACCEPTANCE-DESKTOP.md) with the reproducible steps for installer, WebView2 missing, portable build, update policies, rollback, crash recovery, macOS/Linux smoke and process cleanup, and the current state of each. Automated checks never close a row there.

### Release gates and documentation

- **One app version everywhere:** `node scripts/check-version-consistency.mjs` compares `build/config.yml`, both npm manifests and both lockfiles, and runs on every build. A partial version bump is refused before it can ship a binary that disagrees with its installer. The release tag guard now reuses the same declarations and refuses a tag when any source drifted.
- **Documentation links checked in CI:** `node scripts/check-doc-links.mjs` resolves every Markdown link against the files git actually tracks, so a link to a local planning note (`mds/*`), a removed page or a screenshot that moved fails the build instead of breaking for readers.
- **New [Troubleshooting](docs/TROUBLESHOOTING.md) page:** startup, build, update and Code Studio failures with the first check for each, linked from every README, SUPPORT and the getting-started guide. Translations now point at the screenshots that exist in `assets/screenshots`.
- **P2-06 (first slice):** tests for the bbolt database across a restart (every bucket survives, including the ones added by newer releases) and for the one-shot localStorage migration, which must never overwrite edits made in the desktop app.

### License

- adOmnia is now released under the **GNU General Public License v3.0** (GPL-3.0-only) instead of MIT. `LICENSE` holds the full text; README, NOTICE, citation, package manifests, the Windows installer and file metadata, the Homebrew and Scoop manifests and *Settings → About* say the same.
- Removed the unused react-bits `Threads` component: its "MIT + Commons Clause" license adds a restriction GPL-3.0 does not allow.

### Updates

- Optional **Install downloaded updates when I close adOmnia**, separate from automatic downloads; the save and running-task checks still apply. Postponing turns it off.
- Repeated checks and downloads are coalesced, and a verified download is reused after a restart (signature, version and hash are checked again).

### Typing stays fluid while the app works

- **Measured in the real app:** keypress-to-paint p95 is now under 25 ms while a program floods the Run console (it was 61 ms, with the main thread saturated), and about 20 ms during tests, debugging and a gopls reload. Method, numbers and limits: [input-latency-2026-11-04](docs/performance/input-latency-2026-11-04.md). `scripts/perf-typing/run.ps1` repeats the measurement on any build.
- **Run console:** with the 4 MB buffer full it no longer parses everything again at each update and redraws only new rows. The local server URL stays available after its line leaves the buffer. Console and debug output update at most about eight times per second.

### Several projects open without restarting their language servers

- The memory target is now a quarter of the RAM, between 1 and 16 GiB (it was an eighth, up to 3 GiB): five Go projects no longer hibernate each other on a machine with memory to spare.
- A project used in the last ten minutes keeps its language server, so going back and forth no longer reloads a workspace at each switch.
- When the machine itself has under 10% of its RAM available, inactive servers are released even below the target, after 30 seconds as before, until 15% is available again.
- `ADOMNIA_MEMORY_BUDGET_MIB` still sets the target by hand.

### OSGi bundles and target platform for legacy Eclipse PDE projects (Code Studio, first step)

- New **Java → OSGi Bundles & Target Platform…**: lists the bundles of the project (Eclipse projects with `META-INF/MANIFEST.MF`, also nested such as `plugins/<name>`). Choose a target platform (a folder of bundles, an Eclipse installation such as Kepler, or a `.target` file) and each bundle shows *Resolved*, *Warning* or *Unresolved*, with the missing dependency, the required range and the versions found in the target.
- The choice is saved in `.adomnia/eclipse-target.json`, relative when inside the project so it can be shared through Git. It reads manifests only, runs nothing, never writes Eclipse metadata, and needs a trusted project.
- More accurate diagnosis: workspace bundles satisfy each other, `system.bundle` maps to `org.eclipse.osgi`, packages of the JavaSE-1.6 profile count as provided by the JRE, and missing optional imports of a dependency are no longer reported on the bundles that use it.
- **p2 locations of a `.target`:** *Download p2 bundles…* resolves the `InstallableUnit` locations like PDE (planner with required software, or slicer with the exact feature contents; platform filters, `includeAllPlatforms`, `includeSource`), lists the repositories in the confirmation, and downloads the bundles into the machine cache through the network settings (proxy, company CA, offline mode), checking the repository SHA-256 or MD5. Progress shows in the panel and can be cancelled. Afterwards the target works offline; editing the `.target` asks for a new download. Composite repositories follow `p2.atomic.composite.loading`. Repositories that publish only `content.xml.xz` are not read yet.
- **Faster reopening:** the target index is cached per target and reused while no jar, manifest or `.target` changes (name, size and date are checked, no jar is opened). *Reindex* reads everything again.
- **Pickers:** separate *Folder…* and *.target…* buttons: native dialogs cannot offer files and folders at once.
- **Same answer as Eclipse Kepler:** a differential test runs the same bundles through Equinox 3.9.1 (the resolver PDE uses, in its development mode) and the Go resolver. It now agrees on 11 targeted scenarios and on a real Kepler SR2 target of 104 bundles (RCP, EMF, p2), for every bundle state and every package and bundle wire. Fixes found this way: `Bundle-RequiredExecutionEnvironment` is checked against the target environment when one is set, import attributes (`bundle-symbolic-name`, `bundle-version`, arbitrary attributes, `mandatory:=`) select the exporter, a fragment's exports are wired to its host, and JRE packages are wired to the framework even when a bundle such as `javax.xml` exports a newer version. Equinox at runtime (production mode) is stricter: a bundle whose dependency does not resolve, the losing singleton version and `uses` conflicts. The first two show as warnings; `uses` conflicts are not computed.
- **Verified by automated tests:** hand-written bundles, a fake p2 repository, and opt-in tests against download.eclipse.org and Equinox (`ADOMNIA_TEST_P2`, `ADOMNIA_TEST_EQUINOX`). The panel has not been opened in the desktop app yet.
- **Select JDK takes any folder:** *Choose folder…* accepts a JDK or JRE the search does not find. Java 6 has no `release` file, so its version is read from `rt.jar`, without running it. The dialog reads the level the bundles declare (`JavaSE-1.6`), suggests the closest JVM and marks the others *too old* or *too new*.
- **Build OSGi Bundles** (Java menu and panel): each bundle compiles with the Eclipse compiler of the target (`org.eclipse.jdt.core`) on the project JVM, dependencies first, at the level of its manifest and seeing only what it requires, platform fragments included (SWT keeps its classes there). Output goes to the Run console and to the same output folder Eclipse uses, resources are copied, errors of every bundle appear in Problems and in the editor. At the end, classes above the bundle level are reported. A JVM newer than Java 8 is refused with the reason.
- **Run OSGi Bundles in Equinox:** runs `java` directly, without Maven or an Eclipse launcher. It writes `config.ini` and `dev.properties` under `.adomnia/osgi/` (with its own `.gitignore`), with the workspace bundles and what they reach in the target, and the Equinox console when the target has it. Stop, Rerun and the input field of the Run console work as usual.
- **The editor no longer shows a green check it cannot justify:** the file widget says *Not checked* when the language server is not running, and always for Java files of an OSGi project, where JDT LS does not read the target platform. Errors from a build still show there.
- **How this was verified:** automated tests with a stand-in JVM cover the chain of bundles and the errors in Problems; the error parser reads output captured from a real Eclipse compiler; an opt-in test starts a real bundle in Equinox 3.9.0 with the generated configuration, on Java 17 with an explicit execution environment. **Not tried yet:** Kepler's own compiler, a real Java 6 JVM, the desktop app.
- **Still missing:**
  - Exporting bundles as JARs from `build.properties`.
  - Debugging on a real Java 6 JVM.
  - Live editor checks at Java 6 level: JDT LS works at 1.8 at best, so errors come from *Build OSGi Bundles*.
  - A jar nested in a packed target bundle is left out of the compile classpath (unpacked bundles work).
  - bnd workspaces, which generate their manifests at build time.

### Run console

- The input field for a running program is hidden until requested: open it from the Run toolbar, close it with Escape or its close button.

## [1.0.24] — 2026-11-02

Release notes: [docs/releases/v1.0.24.md](docs/releases/v1.0.24.md).

### Install and update

- Windows installer (`adomnia-<version>-windows-amd64-setup.exe`): per-user install with no admin rights, Start menu and optional desktop shortcut, entry in Installed apps, upgrade over an installed copy, uninstaller that keeps your data unless you ask, WebView2 check, silent `/S` mode.
- The updater knows how adOmnia was installed. An installed copy updates in place and keeps the version in Installed apps current. A copy in a read-only folder or managed by a package manager is never downloaded for; adOmnia links the release instead.
- Verified updates download in the background by default (switched on once for existing settings). Installing still waits for **Save & restart** or **Install on exit**.
- Releases are uploaded as drafts and published only once every download and the signed manifest are present. Windows binaries are Authenticode-signed when a certificate is configured.

## [1.0.23] — 2026-11-02

Release notes: [docs/releases/v1.0.23.md](docs/releases/v1.0.23.md).

### Startup

- Load Monaco, Code Studio tools and optional skin styles on demand. Restore project units outside the startup path; avoid background Quick Open scans and unnecessary language-server and Docker probes.
- Disable WebView2 background networking and component updates.

### Agent Tasks: isolated workspace, verifications and evidence (Code Studio)

- **Isolated workspace per task.** *Create workspace* makes a Git worktree (branch `adomnia/<task>`) from the commit, branch or tag you choose, under the app data folder. The agent, its verifications and the review work there; the project's working tree is never touched. The task shows repository, branch, starting commit, folder and pending changes; associations are reconciled with `git worktree list` at startup, and removal never forces past unsaved work.
- **Local changes are declared, not copied silently.** Before creating the workspace the panel counts the project's modified and untracked files. Starting from `HEAD` you can explicitly include the modified tracked files (untracked files are never copied); the task records how many were included.
- **Verifications run by adOmnia, recorded as evidence.** A task carries language tests (through the language registry) and HTTP requests (loopback only unless approved). Each run records outcome, command, environment without secrets, diff fingerprint, log and timings; a check that did not run is never reported as passed. Evidence exports as a local file.
- **Start the service from the workspace.** An HTTP verification can start one of the project's run configurations first (*Start before the request*): adOmnia runs it in the task workspace through a hidden temporary session, waits for the port, sends the request, stops every process and keeps the last 16 KiB of service output in the evidence. A service that exits or never answers is a failure with its output. Compound configurations and configurations with secrets are not supported yet.
- **Ask for correction with the selected evidence.** The new attempt receives only the evidence you select and is linked to the attempt it corrects; adOmnia re-runs the same verifications on the new content. Consecutive corrections are capped per task (default 3, 1–10); at the limit the decision goes back to the user.
- **Review next to the evidence.** The diff review shows the task's verifications beside the changed files. Nothing is committed, pushed or merged automatically.
- **Trust.** Creating a workspace, starting a task and running verifications require a project already trusted for tooling.
- **The correction loop stops by itself.** A correction is refused when a selected verification passed and then failed again twice, and the automatic re-run is skipped when a permission was denied or timed out during the correction; the timeline says why.
- **Compare and integrate.** *Compare* shows what the task changed, what the project branch received meanwhile, the files changed on both sides and how many verifications passed on that exact content. *Check* runs a dry `git apply --3way`; *Integrate* applies the workspace to the project's current branch with a 3-way merge, staged and never committed, conflicts left to the Git panel.
- **Open the workspace in Code Studio.** The task worktree opens as a project with the trust of the project it came from (never saved), so terminal, Run, Test, Debug and language servers work in it.
- **Review comments and side-by-side diff.** Click a line number (Shift+click for a range) to comment on the agent version or on the version before it, then *Ask for correction*: the agent receives file, side, lines, the commented text and the comment. Comments go *open → sent → re-review → resolved*. The review switches to a side-by-side diff, shows moved files as renames, links to task, attempt, agent and workspace, and blocks rejects over unsaved editor changes.
- **Plans with verified steps.** A task plan has steps with goal, expected files, dependencies and the verifications that complete them; each revision must be approved. A step is completed only when its verifications pass, or by an explicit confirmation when it has none (marked as such). A completed step can be committed on the task branch, never on the project branch; mixed changes of several steps are refused.
- **Evidence depends on content only.** The fingerprint is the patch from the starting commit (new files included), so committing the same content keeps evidence valid.
- **What a request touched.** HTTP and page verifications record the calls the mock server received meanwhile (or *not collected* when it is stopped), and the first stack trace (Go, Java, Python, Rust, Node) found in the started service's output.
- **Page verifications.** *Page (headless browser)* opens a loopback URL in a separate headless Chromium/Edge with a temporary profile and records a screenshot (kept in the app data, outside the project), the page title, uncaught errors, rejected promises, `console.error` and failed requests. Correction prompts say the screenshot was not sent.
- **Acceptance scenarios.** Requirements versioned in `.adomnia/acceptance/<id>.json` (see `docs/architecture/adr-0001-acceptance-scenarios.md`) with explicit links to routes and files and criteria with an optional check. *Add to task* turns the checks into linked verifications and puts the criteria in the agent prompts; scenarios whose linked files changed are flagged with *Re-run*.
- **Pull request draft.** *Draft from evidence* builds an editable title and description that states what adOmnia verified and what it did not. It is copied, never pushed.
- **Revoking trust stops the tasks.** Revoking a project's trust stops its running attempts, verifications in progress, the services they started and pending re-runs.
- **Task list.** Each task shows its workspace branch, verifications in progress and last activity.

### Agent tool permissions

- **Rules by category.** milk and Claude Code settings set Ask, Allow or Deny for Read, Write, Shell, Network and Other tool calls (classified by the ACP tool kind). A Deny also wins over *Approve every tool call without asking*. Prompts show the category, and decisions taken by a rule are published and recorded in the Agent Task timeline; milk now reports the outcome of every permission it resolves.

### Code Studio: faster project open

- The project opens before unit detection finishes (at most 100 ms of waiting); units arrive with `session.updated`, and the renderer keeps the newer session.
- Quick Open index built once per root under concurrent queries, updated in place by watcher batches and warmed in the background after the watcher is ready.
- `.gitignore` parsed once per root and reused; `target` (Cargo/Maven) and `obj` (.NET) folders are skipped by detection, watcher, Quick Open, search and the tree.
- New load metrics (`openProject`, `openProjectCpu`, `fileIndexBuild`, `quickOpen`) and `task bench:open` for 5k/50k/200k-file benchmarks ([measurements](docs/performance/project-open-2026-10-31.md)).
- A running test suite publishes only the changed tests every 250 ms (a 3000-test update drops from 1.47 MB to under 100 KB).

### Code Studio: editor and chrome

- Git blame button in the editor tabs (author, commit and date per line; disabled on unsaved files).
- Higher-contrast syntax and gutter colors for light and dark themes; header, tabs and project tree spacing aligned.
- Local LLM chat: a guide to choose where the model runs (Unsloth, Ollama, LM Studio or any OpenAI-compatible server).

### Code Studio: language server and WebView memory

- Hover detail is a setting: *Synopsis* (signature and first paragraph, now the default), *Full documentation* or *Signature only*. gopls defaults to the full doc comment, which on a package you have not loaded yet resolves documentation for the whole referenced set every time you look at a method.
- The WebView2 renderer starts with a 512 MiB V8 heap budget (`--js-flags=--max-old-space-size=512`), so a large workspace with many editor models triggers GC instead of growing without a ceiling. It is a soft JS-heap limit, not an RSS cap: measure it with the resource monitor.

### Resource monitor

- Recordings survive switching between Hub and Code Studio: one sampler per window, one sample per second even with no resource panel open, and a final sample at the end.
- Export schema version 2: CPU averages weighted by the measured interval, a fresh baseline at the start of a recording, visible gaps, window quality with explicit caveats, machine and build environment, process identities listed once. JSON size halves.
- Optional per-sample UI context (screen, workspace, active file, open/modified documents, running executions), never file content.

## [1.0.22] — 2026-10-30

Release notes: [docs/releases/v1.0.22.md](docs/releases/v1.0.22.md).

- **Local LLM chat with Ollama.** Start `ollama serve` and pull a model with progress from the local chat.
- **Pi agent and redesigned AI chat.** One shared chat header with a provider switcher and a tasks button; Pi joins the coding agents.
- **Security audit skill.** A Security Center tab runs Cloudflare's security-audit skill through the chosen coding agent.
- **Flows and network tools.** Delete canvas blocks from the context menu; native Windows TCP snapshots for process observers.
- **Certificates open decoded in Code Studio.** A `.pem`, `.crt`, `.cer` or `.key` file shows its certificates (subject, issuer, validity and days left, SANs, key usage, fingerprints) and its private keys (type, size, encrypted or not, never the key itself) without going through Power Tools; *Decrypt…* hands an encrypted key to the Power Tools encryptor for the password. The reading is the one Power Tools already used, now shared as `nettools.InspectPEM`.

## [1.0.21] — 2026-10-28

Release notes: [docs/releases/v1.0.21.md](docs/releases/v1.0.21.md).

- **Settings layout fix.** Keep navigation and content in explicit columns with independent scrolling, so selecting a section does not place its content below the menu.
- **gRPC Client and Storage Explorer.** Apply the shared Nothing-style typography, readable controls and responsive layouts.
- **Code Studio documentation.** Include the interaction diagrams in HTML and SVG.


## [1.0.20] — 2026-10-28

Release notes: [docs/releases/v1.0.20.md](docs/releases/v1.0.20.md).

- **Rust in Code Studio.** Open a Cargo crate or workspace and Code Studio detects every package without running `cargo` or `build.rs`; each unit picks its toolchain (`rust-toolchain.toml`, a saved choice or the PATH) from a *Select Rust Toolchain* dialog with explicit *Install component / toolchain* actions.
- **Run, build errors and stop.** Run a binary, example, bench, `build`, `check` or `clippy` with features, profile and target; a ▶ in the gutter sits on `fn main`. rustc errors land in the Problems panel and the console shows rustc's own text instead of cargo's JSON, with `file:line` links that resolve from the crate even in a workspace. Stopping a run ends cargo and the compiled binary.
- **Editing.** rust-analyzer is installed on request (`rustup component add rust-analyzer`), runs one server per Cargo unit only for trusted projects and builds into its own target folder, so it never fights your `cargo run` for the build lock. `rustfmt` formats on save and completion opens after `::`.
- **Tests.** `cargo test` fills the Test tree (crates, modules, integration tests, doctests, panic location); rerun one test, a module or only the failed ones with exact names, also in virtual workspaces; a ▶ appears on every `#[test]`.
- **Debugging.** Debug a binary or example with CodeLLDB (pinned v1.12.3, SHA-256 verified, installed from *Rust → Install CodeLLDB…*) with the same build options as Run and a *Rust panics* breakpoint.
- **A Rust service is a first-class service.** axum, actix and rocket routes, `utoipa` OpenAPI, sqlx/diesel/sea-orm and `.cargo/config.toml` `[env]` databases, tonic gRPC, WebSocket/SSE, Kafka/AMQP/NATS/Redis topics, environment variables and Cargo modules reach API Workspace, Mock, Database and Live Session; a running `cargo run` becomes a live session.
- **Dependencies.** `Cargo.toml` is parsed with inline versions, the `Cargo.lock` tree shows duplicate versions offline, and crates.io advisories show up in the Security Center.
- **Build diagnostics in the core.** Any language can now hand compiler output to the Problems panel (`CommandSpec.Diagnostics` / `ConsoleLine`); Rust is the first consumer.
- **Fixes found along the way.** rust-analyzer's lower-case drive letters no longer drop diagnostics on Windows; `.cargo/config.toml` is read by the project scan; axum `.nest()` prefixes no longer leak onto routes written after them; Live Session no longer ignores Rust runs.
- **Rust tells you what to do, instead of failing silently.** A build that cannot find the MSVC linker now explains it in the console (Visual Studio Build Tools with *Desktop development with C++*, reopen the app for the new PATH, or a `*-pc-windows-gnu` toolchain), covering both the `linker link.exe not found` error and `LNK1181` without the Windows SDK, once per run. `RUSTUP_TOOLCHAIN` is a real candidate in *Select Rust Toolchain*, a declared channel that is not installed shows the exact `rustup toolchain install …` command, and runs, tests, the debug build and the `rustc` probe set `RUSTUP_AUTO_INSTALL=0`, so rustup never downloads a toolchain on its own. `cargo test` now uses the same channel as the run.
- **Rust environment and analyzer cache.** *Rust → Rust Environment…* reads `CARGO_HOME`, `RUSTUP_HOME`, `CARGO_TARGET_DIR`, `RUSTFLAGS`, `[alias]`, `[env]` and `[target.*]` from the filesystem and shows the rust-analyzer target folder with its size; *Clean analyzer cache* stops the analyzer and deletes **only** that folder, never your `target/`, never a folder chosen with `CARGO_TARGET_DIR`.
- **Rust editing features are on.** Semantic tokens, inlay hints and Code Vision (callers/callees) are enabled for rust-analyzer, and `cargo` aliases from `.cargo/config.toml` are proposed in Run.
- **Python runs are live sessions too.** A `script`/`module` run (`uvicorn`, `manage.py runserver`) now becomes a Live Session with its port, local URL and traffic, like Go and Rust; before, no Python run ever reached the panel.
- **Detected entries beyond language adapters.** The Run bar proposes the processes of a `Procfile` (shell-free when it fits, `sh -c`/`cmd /c` when it needs `$PORT` or a pipe), one entry per `Makefile` rule and one per compose service, only when `make`/`docker` are installed and without new runners.
- **Build units are visible everywhere in Code Studio.** The project tree labels the folders that are build units with their language, workspace symbol search shows the language of every result (SDK files included), and the Problems panel groups diagnostics by unit with a language badge, a count and a filter on file, unit, message, source or severity; the AI fix targets follow what is visible while the Markdown export still contains everything.
- **Collaboration survives a restart and a crash.** Recovery is now persistent: an encrypted snapshot in the local bbolt store holds the session (host certificate and address, participants, roles, resume tickets), the replay window, the shared documents, the received-shares inbox and the guest's Yjs baseline. `Restore` runs at startup without opening a listener, a recovered host reopens with *Resume* on the same address and certificate, a guest resumes its identity and unsent text, and expired, revoked, corrupt or out-of-window recovery is reported instead of silently lost. Document checkpoints are coalesced (a write per window, flushed on close and on shutdown) so typing does not rewrite the whole Yjs history.
- **A sharper, denser layout for six panels.** Mock, Proxy, Settings, SOAP, SSE and Vault share a Nothing-inspired visual language — 3px corners, transparent groups with hairlines, smaller type for dense controls, a sidebar that reads like a list of tools and container queries that reflow the layout in a narrow split or a detached window. Behaviour and bindings are unchanged; each area keeps its own stylesheet.
- **The MCP Server Generator is gone from the UI.** The panel, its rail entry, the feature-registry and AI capability entries and the legacy Wails v2 binding are removed; the local server is unchanged and `adomnia mcp` still exposes collections as MCP tools from the CLI.
- **A demo animation in the README**, so the project page opens with the product instead of a paragraph.

### Tests and verification — 2026-10-28

Automated, on the tree of this entry:

- Go: `go build ./...`, `go vet ./...`, `go test ./... -count=1` — **98 packages, 0 failures, no skips**; `go test -race ./internal/collab` clean.
- Frontend: `npx tsc --noEmit`, `npx vitest run` (**475 files, 2,351 tests passed**), `npm run build`. Two further tests (`uiI18n` Chinese catalogue, `aiCompanion` capability map) were red in the working tree at that moment because of unrelated in-flight work (a new *Load Testing* feature label and the MCP panel removal), not because of the changes described above.
- Real tools (opt-in tests): cargo 1.99.1 (linker failure explained from the real message, cargo alias expanded, run/stop terminates the process tree, test binary for test debugging), rustup (`toolchain list`, missing channel), rust-analyzer 1.99.1 (diagnostics, definition, completion, rename, semantic tokens with data, inlay hints, document symbols, references), CodeLLDB v1.12.3 (DAP stop, variables, evaluate, step), js-debug v1.140.0 on Node 24, real pytest/debugpy runs, real `bbolt` write killed mid-snapshot.

In the running Windows app (WebView2 DevTools Protocol against a build of this commit, with a project holding a Cargo workspace):

- Project tree shows the Rust badge on `rust-sandbox`, `core` and `svc`; the unit summary reads "1 module · go.mod · 3 Rust projects".
- Problems groups two units separately (`rs-m1-core · rust-sandbox/core` with 2, `rs-m1-svc · rust-sandbox/svc` with 1, from both rustc and rust-analyzer); filtering by `core` hides the other unit and a filter with no match shows the empty state; workspace symbol search shows the language on every row.
- *Rust Environment…* lists the variables with their origin, the `rust-analyzer-target` folder and its size; after seeding 50 KB, *Clean analyzer cache* reported `48.8 KB`, then `empty`, and the folder was gone while the project `target/` was untouched.
- Code Vision is visible on a Rust buffer; Go inlay hints keep working. **Open:** with rust-analyzer running and a clean `.rs` file, no Rust inlay hint appeared in the editor (the provider is registered and the server announces them, so the suspect is the per-unit server feature state); tracked in `mds/MANUAL-CHECK.md` (RS-M3) rather than claimed as working.
- Bonus, checked by accident and working as designed: editing an open file outside the app shows "This file changed on disk. Your buffer was preserved." with *Reload* — no silent overwrite.

## [1.0.19] — 2026-10-28

Release notes: [docs/releases/v1.0.19.md](docs/releases/v1.0.19.md).

- **JavaScript/TypeScript debugging** in Code Studio with js-debug (pinned v1.140.0, SHA-256 verified, installed only on explicit confirmation), for project files and package-manager runs.
- **Function Explorer is a docked tool window** beside the editor: Left/Right position and a resizable splitter, both remembered (`adomnia.codestudio.functionExplorer.dock`), IDE-density layout, Calls and Visual Graph views. The Quick popup is removed. New symbol origin lens.
- **Find Usages** groups results by file with file icons, collapsible groups, a highlighted selection and the shared source preview.
- **Home Hub menu reaches every tool**: it reads the same categories as the navigation rail (`visibleRailCategories`), categories expand in place, the Home entry is removed.
- **Swagger Editor / API Docs resolve `$ref` responses** under `components.responses`, with description, content, examples and headers ([#228](https://github.com/Andrea-Cavallo/adOmnia/issues/228)); referenced parameters, request bodies, headers and path items too.
- **Static Citrine skin.** The Code Studio *Studios* menu lists every detachable adOmnia tool by category.
- **Removed: the MCP client panel.** The local `adomnia mcp` server is unchanged.
- **Developers:** Go module renamed to `github.com/Andrea-Cavallo/adOmnia`; standard MIT `LICENSE` with `NOTICE.md`; terminal and language server manager moved into `internal/ide`, Go tools into the Go adapter; Go 1.27 modernizers; Codecov upload; Code Studio interactions diagram in the technical reference.

## [1.0.18] — 2026-10-25

Release notes: [docs/releases/v1.0.18.md](docs/releases/v1.0.18.md).

- **Background projects no longer start Eclipse JDT LS.** Java projects restored in the Code Studio list each started a JDT LS at launch; with one Go project active and two Java projects in the list the process tree goes from 2,084 to 1,115 MiB. JDT LS now starts when a Java project becomes the active session or one of its files is opened.
- **`adomnia mcp` starts in ~40 ms with the app open.** The CLI waited the desktop app's 250 ms database lock and allocated an unused hidden console before dispatching: p50 278 ms → 39 ms with the app open, 42 ms with it closed. Data: [docs/performance/runtime-2026-10-25.md](docs/performance/runtime-2026-10-25.md).
- **Home Hub redesign.** Electric wordmark, dot-matrix clock, *Continue coding*, recent files and recent requests (reopen a captured response), rotating Hub and empty-response copy, text tones taken from the primary palette with an AA-checked muted accent.
- **Code Studio compact chrome.** Centred project/branch, open-files switcher, collapsible tool windows, status bar with LF ↔ CRLF and language mode, Git marker column, menu with reasons for disabled items; Anthracite appearance preset.
- **gopls budget stays 768 MiB**, with 512 MiB offered as a preset and its measured cost (completion ~4× slower).
- **Stress plans exported from Flow Builder actually run.** A `.stress.json` exported from the UI writes nodes and edges with its own field names, while the runner expected the Go struct's casing, so `stress_run` and `adomnia stress` silently executed **0 requests** and still returned a result (`iterations: 400`, RPS 0, only gate failures) — the tests missed it because they built plans from the struct instead of a real export. The same casing bug also swallowed **extractions and conditions** (variables arrived empty, conditions always took the default branch) and the `extract` node produced by a recorded step was refused outright. Plans now decode exactly what the UI writes, `extract` nodes apply their extractions, and a plan that cannot run is rejected instead of pretending: a node without id/type, a duplicate id, an unknown node type, an edge to a missing node, or a graph with no reachable request (`flow executed no request`).
- **Failed requests explain themselves.** A run that fails every request reported `statuses {"ERR": 20}` and nothing else. Results now carry `errorGroups` (message, count, steps), grouped by a fingerprint so ids and numbers do not create one group per request while the reported text stays the real message, shown by `--reporter json`, in the CLI summary (`error ×20: dial tcp … connection refused`) and in the `performance_report` Markdown. APDEX now counts every failure as *frustrated* and the desktop Flow Builder computes it the same way, so an unreachable target reports **APDEX 0.000** instead of a misleading `1.000`; latency percentiles skip only requests that never got an HTTP response, so a slow `500` stays visible, and a p95 gate with nothing measured fails instead of passing.
- **Measured performance in the README.** The new *Performance* section reports the numbers with their method: 432–477 ms to a visible window, 42 ms `adomnia mcp` cold start (39 ms with the app open), 5.6 s for gopls on a 1,281-file repository, 943 req/s sustained for 30 s with p95 2 ms, 0.02 % CPU at idle, no orphan processes on exit. Raw method and transcripts in [docs/performance/stress-2026-10-24.md](docs/performance/stress-2026-10-24.md).

## [1.0.16] — 2026-10-22

Release notes: [docs/releases/v1.0.16.md](docs/releases/v1.0.16.md).

- Same code as the re-published v1.0.15 (Claude Code opens again on Windows, agents without a key are flagged and refused, power switch on each AI Assistant tab). The first v1.0.15 build did not contain those three fixes; a new version number tells the two builds apart, so **update to 1.0.16** if you installed 1.0.15 earlier today.

## [1.0.15] — 2026-10-22

Release notes: [docs/releases/v1.0.15.md](docs/releases/v1.0.15.md).

- **milk agent changes take effect.** Choosing a primary/escalation agent (milk settings or the chat's *Primary agent* selector) restarts `milk serve --acp`. Verified against milk v0.7.1: its config reload does not reliably rebind the primary/escalation runners (the turn keeps going to the previous agent), and milk writes `~/.milk/config.json` back from its own in-memory view on its update check — which is what made a chosen agent "revert" by itself. After the restart the process and the file agree, so neither happens. A change that does not touch the roles no longer restarts anything.
- **Turn timeout.** milk settings gains *Turn timeout*: a turn that runs longer than the chosen number of minutes is cancelled and reported (*default 10, max 120*). The Stop button still interrupts immediately.
- **The routing chip names the real agent.** milk reports the agent that served the turn in `state_update._meta.milk/route`; the chip now shows that name instead of the generic *primary*/*escalation* label.
- **Xiaomi MiMo default model fixed** to `mimo-v2.6-flash` (the previous `mimo-v2-flash` is not a model id on `api.xiaomimimo.com`).
- **OpenCode is out of the AI Assistant hub** for now: tab, chat pane, settings dialog, Tools command and detached tool window are gone from the frontend, and the OpenCode ACP service is no longer registered in the backend. The launcher (`internal/opencode`) is untouched and can be wired back.
- **`node --test` in the Test tree.** A `test` script that runs `node --test` is now a test runner of its own (after Vitest and Jest): the tree shows each file, suite and test with pass/fail/skip, durations and a clickable failure location, and a file that cannot start (missing import) is reported as failed with its message. It needs no `node_modules`; a small reporter bundled with adOmnia is stored in the user cache, never in the project.
- **Nest and Next suggestions.** The Run bar recognises Nest (`nest start`, `@nestjs/*`), picks `start:dev` as its dev script and, for Next and Nest, also offers the production start (`start` / `start:prod`) without repeating a command that is already the dev script.
- **Spring datasources in Database Studio.** Project Services reads `spring.datasource.*` (properties, YAML and profiles) with the file and line it came from; the password is never copied, only its presence is known.
- **Code Vision and override markers for Java.** Usage counts and the latest git author above declarations, with override/implementation markers served by the language server.
- **Claude Code opens again on Windows.** The launcher no longer hands Node the npm `claude.cmd` shim (it cannot be spawned: `spawn EINVAL`, shown as *milk error -32603: Internal error* when opening a session). It uses the `claude.exe` bundled with the npm package, then a `claude.exe` on PATH, and an executable you set explicitly now wins over detection.
- **Agents without a key are flagged and refused.** milk's primary selector marks an agent whose key variable adOmnia does not see (*key missing*) and refuses it as primary; the milk settings warn when the primary or escalation agent cannot authenticate, and choosing a provider again repairs a stale key reference (for example Gemini reading `GEMINI_API_KEY` while the key is in `GOOGLE_GENERATIVE_AI_API_KEY`).
- **Switch Copilot, milk and Claude Code on or off from their tab.** Each tab of the AI Assistant has a power button; turning a provider off stops its process.

## [1.0.14] — 2026-10-22

Release notes: [docs/releases/v1.0.14.md](docs/releases/v1.0.14.md).

- **Copilot buffers are redacted before sync.** A shared Go redactor masks private keys, JWTs, cloud/GitHub/Stripe/Slack tokens, passwords in connection strings and sensitive assignments in every synchronized document, including unsaved buffers. The mask preserves byte length, UTF-16 width and line breaks, so completion positions stay valid. Chat messages get the same backend defence.
- **External agent boundaries are explicit.** The Code Studio guide documents that `.adomnia/aiignore` filters only the context adOmnia prepares; milk, Claude Code and OpenCode run their own tools and can read files themselves, and ACP exposes no per-file read restriction. The agent chat shows a notice when the project has an aiignore, and the project AI policy remains the hard stop.
- **Every AI entry point is tested.** Copilot documents/chat, milk, Claude Code and OpenCode have tests for prompt redaction and for the project policy (plus the disabled-start path).
- **Wails version guard in CI.** `scripts/check-wails-version.mjs` fails when `go.mod`, `docs/BUILD.md`, the README, AGENTS.md or a workflow name different Wails versions; the build workflow runs it on every change.
- **Vault documentation and threat model.** `docs/VAULT.md` collects age+scrypt, the in-memory identity, auto-lock (30 minutes by default, 1–120), the OS keychain/DPAPI local seal for database credentials, recovery and what the vault does not protect.
- **Native startup measurement.** `scripts/measure-startup.ps1` records first stable frame and process-tree memory with an isolated profile. First Windows measurement: 987 ms median to first frame and 175.4 MB peak tree on an empty Hub; macOS and Linux remain pending.
- **milk 0.8/0.9 ACP features in the chat.** Slash commands announced by the agent (`available_commands_update`) appear in a keyboard-driven palette in the composer: `/workflow`, `/bg`, `/tasks`, `/usage`, `/memory`, `/escalate`, `/primary` and the rest of milk's real ACP set.
- **Images reach milk.** Native ACP image blocks when the agent advertises them; otherwise the image is written to a private temporary folder and referenced with `@<absolute path>` (milk's own CLI convention), then deleted at the end of the turn. The composer states which mode is in use.
- **Background agents report back.** Turns milk starts by itself when a background job finishes are rendered as an assistant turn marked *background* instead of being dropped.
- `/skip-permissions`, `/think`, plans, routing chips, live tool output and permission prompts keep working through the same ACP client. Claude Code shares all of it.

## [1.0.13] — 2026-10-22

Release notes: [docs/releases/v1.0.13.md](docs/releases/v1.0.13.md).

- Python in Code Studio: run, pytest (with coverage), debugpy, basedpyright (one server per unit), Ruff, per-unit interpreters and explicit environment actions.
- Python across the product: FastAPI/Flask/Django routes become Developer Context entities, PyPI Security Intelligence and Python module dependencies.
- Shared agent policy, MCP gating, milk 0.7 support, byte budgets for large responses and logs, Code Studio rename.

## [1.0.12] — 2026-10-20

Release notes: [docs/releases/v1.0.12.md](docs/releases/v1.0.12.md).

- Publishes the v1.0.11 code: its release build failed on a transient network error, so v1.0.11 (and v1.0.10, never tagged) never reached GitHub Releases.
- Python in Code Studio: run, pytest test tree, debugpy debugging and basedpyright editing with an explicit, visible tool install.

## [1.0.11] — 2026-10-20

Release notes: [docs/releases/v1.0.11.md](docs/releases/v1.0.11.md).

- Compact theme-aware Code Studio header/tabs and active-document Save states.
- Preserve edits made during asynchronous saves and prevent duplicate writes.
- Chinese, Japanese and Russian UI/settings catalogs, loaded on demand.
- README animation and mock-server startup race fix.

## [1.0.10] — 2026-10-20

Release notes: [docs/releases/v1.0.10.md](docs/releases/v1.0.10.md).

### Added

- **Installer** (*Tools → Installer…*): every language server, linter, debugger and security tool in one dialog, with one confirmation of the exact commands.
- **Low-Resource Mode per service**: pause AI assistants, optional analyses, completion, navigation and/or hover documentation; the choice is persisted and re-applied live.
- **MCP server**: resources (`adomnia://collection/...`), prompts (`test_endpoint`, `run_collection_report`, `mock_dependency`), tools `collection_get_request` and `collection_list_environments`, tool annotations, protocol negotiation (2025-06-18, 2025-03-26, 2024-11-05), JSON-RPC error codes, and masking of secrets.
- **MCP client**: Streamable HTTP with `Mcp-Session-Id` and event streams, pagination, `resources/read`, resource templates, `ping`, rich tool results, crash reporting with the server's stderr.
- **Git**: failed pulls are explained with the right recovery (stash and retry, resolve conflicts, abort).
- **Terminal appearance** presets and a themed terminal; Nothing-style dialogs and toolbar selects in Code Studio.
- **Java**: multimodule toolchain detection, JDT LS that starts with the project, Maven goals from any `pom.xml` folder, terminal-grade Run console.

### Fixed

- Stopping a long Maven/Gradle run stops the whole process tree and keeps the tail of the output.
- Concurrent MCP calls over stdio could swap answers; a crashed stdio server was never reported.
- The editor stuttered while a language server imported a large project; its diagnostics are now batched.

## [1.0.9] — 2026-10-20

Release notes: [docs/releases/v1.0.9.md](docs/releases/v1.0.9.md).

### Added

- **Connect Claude to adOmnia over MCP.** The README documents `adomnia mcp [collection-folder]` (stdio, local only) with the Claude Code command, the JSON config for other clients and the seven tools. Verified end to end against a real mock server.
- **Load test: Parallel and Repeat-with-gap probes.** Fire N requests at the same instant, or send the same request N times with a fixed gap (for example twice, 200 ms apart), and read the result in a per-request waterfall (start offset, latency, status, error). The classic Load mode keeps percentiles and throughput. New backend parameter `staggerMs`, and every timeline point now carries `startMs` and `error`.
- **Database Studio: collapsible Connections.** The connection form folds into a 40 px rail (status dot and vertical name) and collapses by itself once the connection is established, giving the room to the explorer and the editor. The choice is remembered.
- **Hub pixel-art wordmark.** Customize → Hub logo switches between the classic and the pixel-art logo; both follow the palette and the choice is stored in `adomnia.hubLayout` (older layouts keep the classic logo).
- **Shared Nothing-style studio header** and refreshed Utils (power tools) and Log Inspector panels.

### Changed

- **Connections, Load test and Code Studio panels use the dot-matrix language** of Security Center: hairlines instead of boxes, Doto labels, a status dot instead of badges.
- **Low resources** moved inside Application resources in the status bar; it suspends AI assistants, Staticcheck/vulnerability analyses and expensive editor decorations while language servers stay available.
- The Utils panel no longer shows placeholder "recent runs".

### Fixed

- **Load test did nothing.** In request-count mode the run was stopped before the first request, so no request was ever sent. A warmup larger than the request count also discarded every request (an all-zero report), and sub-millisecond responses were dropped from the histogram (average 0.0 ms). All three are fixed and covered by tests.
- **Ctrl+B could hide the API collections for good.** The collapsed state was persisted and the shortcut worked from every rail; it is now session-only, resets on startup and only acts on the collections rail.

## [1.0.8] — 2026-10-19

Release notes: [docs/releases/v1.0.8.md](docs/releases/v1.0.8.md).

### Added

- **Tree-first workspace loading.** Workspace shards separate tree metadata (names, methods, urls, notes) from request contents: switching to an inactive workspace renders the tree before request bodies and headers are parsed, and inactive workspaces are prefetched on idle and on workspace-switcher hover. Saves, exports and sharing hydrate first, so a partial request can never be persisted or exported, and a workspace with pending contents is never serialized over its stored shard.
- **Code Studio load instrumentation.** `GetWorkspaceLoadPerformance()` reports restore, project detection, watcher start and language-server readiness (count, latest, max). The startup recorder keeps bounded samples of every session switch, not only the first restore. Measurements stay local and never enter the session event stream.

### Changed

- **Project detection shares one disk walk.** The Go, Java and web detectors collect units from a single directory scan with their own depth and unit limits; a failing detector no longer hides the others.
- **Session layouts persist per session** (`session-view:<id>`), so saving tabs or breakpoints no longer rewrites every session; the state snapshot keeps mirroring them for downgrade. Recent-project existence checks are cached (one per path every 15 seconds) and bounded, and availability changes no longer rewrite the state.
- **Workspace shards migrate compatibly.** Shards written by earlier versions keep loading and gain the tree projection on their next save; request bodies stay in the complete payload, so older builds read them unchanged. `collections/all` remains a complete version-2 snapshot for downgrade and is rebuilt outside the save transaction (flushed at shutdown).

### Fixed

- **gopls loads only the modules of open files.** Since 1.0.6 every project unit became a gopls workspace folder: in a project with many modules gopls created a view per module and loaded all of them at startup. It now receives the project root and finds each open file's module itself (six nested modules: 2 views instead of 6). Language servers are kept running while idle and slow starts are logged with their phases.
- **Watcher race on close.** A watcher start racing with project close could leave a live watcher for a closed session (visible on Linux CI); the start now re-checks the session before registering.

### Notes

- Native acceptance of the loading work (cold/warm startup, first switch to an inactive workspace, Studio restore and repeated switching, recovered buffers) and the native timing comparison on the same dataset remain open; no startup speedup is claimed without them. See the loading optimization checkpoint in [the performance notes](docs/PERFORMANCE.md) and the measured startup baselines there.

## [1.0.7] — 2026-10-19

Release notes: [docs/releases/v1.0.7.md](docs/releases/v1.0.7.md).

### Added

- **Live Go memory controls.** Change and persist the backend GOMEMLIMIT without restarting the application; save a gopls limit and restart the selected Go project with unsaved buffers retained. The backend uses a 512 MiB soft GC budget unless an explicit startup GOMEMLIMIT is set; gopls retains its existing default.
- **CPU/RAM recordings and process provenance.** Record 30/60/120-second scenarios, inspect aggregate or per-process charts, parent PIDs, WebView roles and registered Code Studio ownership. Export full history as JSON/CSV, Markdown or standalone HTML with charts, backend heap/GC counters and explicit missing/partial samples.
- **Measured resource report.** Repository gopls comparisons at 1 GiB/768/512 MiB, OS baseline, raw data and charts in `docs/performance/resources-2026-10-19.md`. The previously reported 50% CPU spike was not reproduced in that observation window.

### Notes

- GOMEMLIMIT is a soft GC budget, not an RSS or CPU cap; smaller limits may increase GC CPU. WebView and Java use separate memory.
- Native acceptance of the new monitor remains open as RES-1.M1–M3 in `mds/MANUAL-CHECK.md`.
- The temporary Halloween Hub edition from 1.0.6 remains enabled.

## [1.0.6] — 2026-10-19

Release notes: [docs/releases/v1.0.6.md](docs/releases/v1.0.6.md).

### Added

- **Strix agent menu.** In *Pentest (Strix)* the *Agent* menu lists Settings → AI plus one entry per provider whose key is found in your Environments (`ANTHROPIC_API_KEY · Prod`…); picking one asks for the model and the scan uses exactly that key.
- **Reachability says why it is "Not analyzed"**: Deep analysis off, tool failed, advisory outside the Go vulnerability database, nothing compiled yet… shown under each finding.
- **`secscan -deep`** for CI: authorizes govulncheck/mvn so the pipeline gets reachability too.
- **Raw HTML in Markdown previews.** README-style `<p align="center">`, `<img width>`, `<br>`, `<details>` and tables render instead of showing their tags; scripts, iframes and event handlers are dropped.

- **Pentest with Strix in the Security Center.** A new *Pentest (Strix)* tab runs [Strix](https://github.com/usestrix/strix), the open-source AI pentesting agents, on a private copy of your project (secrets such as `.env` and key files are left out, your files are never modified) inside Docker. The model comes from Settings → AI, or a custom LiteLLM id; every scan asks first, saying that the code goes to that provider, and is capped by a budget. Pick the project from the recently opened ones, browse for it, or paste a path; results show per finding and the whole assessment exports as Markdown.
- **Markdown export** for the dependency report too (*Export → Markdown report*).
- **Module Dependencies for `pom.xml` and Gradle**: dependencies, vulnerabilities (transitive ones included), available updates and one-click version edits in the editor.
- **Resources** button under *Module Dependencies* in Code Studio with an *Export as MD* report of processes, memory budget and recent samples.
- **golangci-lint built with an older Go** is now rebuilt on request (one confirmation with the exact command) and the lint reruns by itself.

### Fixed

- **Reachability analysis failures were silent.** A govulncheck built with an older Go than the project's printed its header and then failed; adOmnia read that as "nothing found" and left every finding "Not analyzed". The failure is now reported, with a *Rebuild govulncheck* button, and the rebuilt copy (in `GOBIN`/`GOPATH/bin`) wins over an older one earlier in `PATH`.
- **README-style HTML in Markdown previews** (`<p align="center">`, `<img>`) showed its tags as text; it now renders through a closed allowlist of tags.
- **Static-analysis cleanup** across the Go backend: unchecked errors, deprecated APIs (`ReverseProxy.Director`, `grpc.DialContext`, Kafka `DescribeConfig`, `parser.ParseDir`), a load-test duration check that never stopped the loop, godoc declarations printed with their body, and unused code.
- **Security Center Export menu** closed as soon as the pointer moved onto it; it now opens on click. Exports use the native *Save as* dialog.

### Changed

- **Security Center redesigned** in the quiet dot-matrix style of the rest of the app: hairlines instead of cards, big mono numbers, a dot per severity, switches as a dot and a word. The Strix tab and the project picker follow it.
- **Built with Go 1.27.2.** `go.mod` now declares `go 1.27.2`; CI, Dockerfiles and build docs follow. Contributors need Go 1.27.2+ (the Go toolchain downloads it automatically) and the `wails3` CLI `v3.0.0-beta.32`.
- **Dependencies updated.** Wails `v3.0.0-beta.32` with the matching `@wailsio/runtime`, plus the latest compatible Go modules and npm packages. `github.com/digitorus/pdf` stays on `v0.1.2` because newer releases break PDF signing (`pdfsign v0.9.0`).
- **Language servers stay running when you go idle.** A five-minute idle timer stopped gopls, so every return repeated *Setting up workspace*. Servers now stop only under memory pressure, and the Language Server Log records why each server starts, its environment and how long every loading phase takes.
- **Faster gopls start in multi-module folders.** Since 1.0.5 gopls received one workspace folder per module and loaded every module at startup (minutes with a dozen modules). It now receives the project root again and loads only the modules of the files you open; Java and TypeScript servers still get one folder per unit.
- **Code Studio users on Go 1.27:** linters, gopls and Delve installed with an older Go cannot read Go 1.27 packages. Reinstall them (Code Studio installs `@latest`).

## [1.0.5] — 2026-10-18

### Added

- **Security Intelligence in the editor for `go.mod` and `pom.xml`.** `go.mod` gets a scan lens, per-requirement markers and a one-click fixed-version edit (plus a guided `govulncheck` install); `pom.xml` also covers transitive dependencies resolved offline from the local Maven repository. New CycloneDX VEX export and a `cmd/secscan` command for CI (`-fail-on`, SARIF).
- **Problems → Export as MD.** The Problems panel exports every error and warning, grouped by file, as a Markdown checklist.
- **Compound run configurations wait for readiness** (port) before starting the next member; scripts in the project become run suggestions; language servers receive every project unit as a workspace folder.

### Changed

- Static-analysis cleanup in Code Studio and the Java adapter: unused code removed, `bufio.Scanner` errors checked, string building without temporary concatenations.

### Fixed

- **In-app update refused to start from linked folders.** The update helper compared its plan with its own resolved path as plain text, so an updates folder reached through a Windows 8.3 short name, a junction or a symbolic link made it reject the plan: nothing was installed and the app was not restarted. Paths are now resolved on both sides before the comparison; the helper prints the reason when it refuses a plan.
- **High CPU while adOmnia sits idle.** Several pieces of work kept running with nothing to do:
  - the developer log poll re-read and re-parsed the whole log file every 1.5 s on every screen (the log is on in release builds too) and de-duplicated entries with a quadratic scan; it now reads only the lines added since the last poll;
  - in a Git project, `git status` rewrote `.git/index`, the project watcher reported the `.git` folder as changed and the Git panel ran six to seven git processes again, in a loop. The watcher now ignores `.git`, `node_modules` and `.gitignore` entries, and git reads run with `GIT_OPTIONAL_LOCKS=0`;
  - the status bar resource indicator enumerated every process on the system once per process in adOmnia's tree (on Linux and macOS it spawned `pgrep` each time); it now reads the process table once per sample, every 5 s instead of 2 s;
  - a late or foreign gopls progress report could leave the Go Studio spinner on forever, with a 500 ms timer behind it; error toasts kept that timer running too;
  - every open terminal woke the backend 40 times per second even with no output.

Includes the changes tagged as 1.0.2–1.0.4, which had no separate section. Release notes: [docs/releases/v1.0.5.md](docs/releases/v1.0.5.md).

### Highlights

- **LSP document updates** use negotiated incremental UTF-16 edits; superseded read queries are canceled and identical diagnostics no longer schedule backend notifications. Full buffers remain available for restart replay and separate sessions retain independent unsaved overlays.

- **Go Studio understands concurrency and imports better.** A new *Goroutines* view lists every place the code starts concurrent work with static risk hints, and the package/call/interface graphs are readable on large projects (no more giant arrows or tangled edges, plus pan, zoom, focus, grouping and cycle detection).
- **One AI Assistant button** in Go Studio replaces the three provider buttons; it reopens the last provider you used (Alt+2).
- **Git lives inside each Go Studio project**, with a commit graph, worktrees and support for repositories nested in the opened folder.
- **Database grids finally show nested values** (objects, arrays, BSON types) and can take over the whole window.
- **More reliable desktop updates and no stray console windows on Windows**; the app also idles much quieter when its window is hidden.

### Added

- **Review agent changes (Go Studio).** After a milk or Claude Code turn, the files the agent created, modified or deleted appear above the chat and in *Tools → Review Agent Changes…*. Each change can be accepted or rejected on its own, per file or all at once; a rejection never overwrites a file that changed after the review was shown.
- **MCP for AI agents (Go Studio).** Claude Code now receives MCP servers when a chat session starts (milk's own protocol does not take them yet). *Context servers (MCP)* in the milk settings takes a JSON list (stdio `command`/`args`/`env` or HTTP `url`/`headers`), configured once for every agent. adOmnia also hands each agent its own server, `adomnia mcp <project>`: `collection_list_requests` and `collection_run` work on an exported collection folder, and `mock_start`, `mock_status`, `mock_hits`, `mock_clear_hits` and `mock_stop` drive a local mock server that lives in the agent's process. Everything stays on the machine; each agent's settings has a checkbox to turn the adOmnia server off.
- **Database Query Console.** A **Console** button opens templates by category (Search, Insert, Update, Delete, Aggregate, Schema & admin) for MongoDB, PostgreSQL, MySQL, SQLite and Redis, each with a Read / Write / Destructive badge. Pick a table or collection and the template is precompiled; **Tab / Shift+Tab** jump between its placeholders and choice lists offer your real column names. A line under the editor explains in plain language what the query will do and flags problems (no filter, several statements, full document replacement, unknown table or column), with one-click fixes such as *Add WHERE*, *Add LIMIT* and *Count first*. Destructive queries ask for confirmation that says why and how many rows or documents will be affected. SQL scripts run per statement (**Ctrl+Enter** runs the statement under the cursor or the selection, **Ctrl+Shift+Enter** runs all and stops at the first error). Completion is context-aware: only the updated table's columns after `SET`, only the target's columns inside `INSERT INTO t (`, column types in the list, and operations / collections / sampled fields / `$` operators in the MongoDB and Redis JSON runner. Saved queries are now records with a category, can be renamed, filtered, pinned as personal templates and exported or imported as a file (connection ids dropped, secret-looking values redacted); old favorites migrate automatically. With an AI provider verified in Settings, **Ask AI** proposes a query as a diff with its risk — it sends only schema names and the current query (never result rows) and nothing runs until you run it.
- **AI Assistant hub (Go Studio).** The right tool stripe has a single **AI Assistant** button (*Tools → Open AI Assistant*, **Alt+2**) that opens the hub in the same right column as Structure and Project, with one tab per provider (Copilot, milk, Claude). The button reopens the last provider you used and its badge shows that provider's state (ready, starting, error, not installed); hovering shows the classified error message, for example a proxy or network failure. Saved layouts with the old per-provider ids load unchanged, and contextual AI actions (test, debug, impact…) open the right provider.
- Go Studio **Goroutines** view (Architecture Explorer → Goroutines, or *View → Goroutines*): every `go` statement, `errgroup.Go`, `sync.WaitGroup.Go`, `time.AfterFunc` and `context.AfterFunc` in the project, grouped by package and function, including package-level initializers. Each launch shows its shape (literal, named, method, dynamic), whether it runs in a loop and is bounded, whether it uses and observes a context, WaitGroup/errgroup tracking, channel use and `recover`, plus the entry points (HTTP, jobs, main…) that reach it. Static risk hints — unbounded loop spawn, loop-variable capture (modules below Go 1.22 only), no waiter, fire-and-forget in a handler, no cancellation path, no recover — explain themselves on hover and can be filtered. Race reports link a "created at" frame to its static launch.
- Architecture Explorer package graph: focus with a chosen depth instead of a fixed cut at 40 packages (with an "X of Y" counter), transitive reduction, grouping by folder (click to expand), a cycles-only filter and optional standard-library / external-module nodes.
- **Markdown side panels in Go Studio** (button next to the eye / split / editor switch): the document **outline** with click-to-jump, the **backlinks** to the note found by project search, and a **local graph** of the note (outgoing links and backlinks) with toggles for unresolved links and orphan notes and a folder filter. No Hub state or Markdown backend is involved.

### Changed

- Go Studio opens Markdown files in **Preview** by default (the eye/split/editor switch stays top right) and remembers the choice per file; the split editor pane renders Markdown the same way. Mermaid files (`.mmd`, `.mermaid`) get the same editor / split / preview switch, drawn with the renderer used for ```` ```mermaid ```` blocks, so a syntax error shows under the diagram instead of breaking the editor.
- Go Studio navigation: the left stripe has distinct icons (19 px, tooltips on hover and keyboard focus) for Project, Git, service logs, usages, search, TODO and problems, and selecting one replaces the previous panel instead of stacking. Structure on the right holds only Structure, Context and Project; the AI Assistant column holds only the assistant. Search opens as a window with **Ctrl+F**, with filters and replace expandable.
- Go Studio Git opens on **Log** with a commit graph: lanes, parent connections, merges and branch/tag labels beside each commit. It also finds separate repositories and worktrees (a `.git` file) inside the opened folder; pick the repository in the panel header to inspect its branch, changes and history.
- Graphs in Go Studio (packages, calls, interfaces, context) are laid out with a full layered algorithm — long edges get their own lane so they no longer cross nodes, nodes are reordered to reduce crossings, edge ports are spread along the node border — and can be panned and zoomed (wheel, drag, +/−, fit). Arrowheads and strokes keep a fixed on-screen size, import cycles are drawn dashed in red, and hovering or selecting a node dims unrelated edges.

### Performance

- Dev logs: the periodic 1.5 s backend poll no longer wakes the whole UI when nothing changed. Empty or duplicate batches bail out instead of regenerating the entries array, so the Dev Log overlay (and its popped-out window) stops re-rendering and posting messages while the app is idle. Regression tests cover the no-notification contract.
- Background UI polls pause while the window is hidden and refresh immediately when it becomes visible again: browser-debug traffic/console/paused state, database statuses, Kubernetes logs and port forwards, proxy traffic and breakpoints, mock hits, WebSocket mock state, OTLP traces, Docker lab containers, large-log indexing progress, theme hot-reload watching and the dev-log sync all stop consuming RPC and CPU when nobody can see the result. A shared `visibleInterval` helper (with tests) replaces 15 hand-rolled intervals; user-started processes, terminals and debug sessions are untouched.
- The Hub clock now ticks on minute change instead of every second (it only shows hours and minutes); the Go Studio activity and Sonar progress timers also skip ticks while the window is hidden.
- Go Studio side panels no longer re-render on every keystroke: the Go panel subscribes only to the active file path (a primitive), the Context Propagation panel only to its active document, and the close guard only to a dirty-file key instead of the whole documents array, which is rebuilt on each character typed.
- Go Studio Context Propagation: the `context.Context` flow analysis is now debounced (700 ms, matching the gutter markers that already recomputed the same analysis with a debounce) instead of re-parsing the whole buffer on every character. Switching documents still updates the analysis immediately.
- Go Studio Dependency Graph: repeated panel opens no longer re-run `go list -m -json all`, `go mod graph` and `go list -deps` (up to 30 s timeout each). Reports are cached per session, module directory and Go binary; the cache is invalidated by module-file stamps (`go.mod`, `go.sum`, `go.work`, `go.work.sum`, Go binary) and by disk change events, which also affect the package-usage analysis. Covered by tests proving cache reuse, live rebuild after `go.mod` edits and invalidation from the file watcher.
- Orphaned managed child processes no longer survive a crash: gopls instances and debug adapters are recorded in a local registry next to the runtime lock, and the next startup terminates the ones left behind. The sweep identifies children by PID **and** executable name (a recycled PID pointing at another process is spared) and stands down entirely when a sibling adOmnia instance is still alive. Language servers and debug adapters register on launch and are released when their process exits; tests cover the sweep against real processes.
- LSP backpressure: `MaxPendingLSPRequests` (128) is now enforced at the JSON-RPC layer. When a language server already has that many requests in flight, new ones fail fast with a clear error instead of piling up behind 15-second timeouts.
- Startup bundle guard: `yjs`, `y-monaco`, `@xterm/*` and `d3-force` are now denylisted like Monaco, YAML, Mermaid and the PDF libraries, so a future eager import cannot silently pull them into the startup graph. Verified against the 650 kB budget (601 kB current).
- MCP configurations are serialized once instead of twice when persisted to localStorage and backend storage.
- New pure store selectors in `stores/goide.ts` (`sessionGoIDEDocument`, `activeGoIDERelativePath`, `goIDEDirtyKey`, `goIDEDirtyDocuments`) so components can subscribe to minimal, stable slices of editor state.

### Security

- **Destructive operations always ask for confirmation.** MongoDB `runCommand` could execute any command (`dropDatabase`, mass writes) without confirmation, and SQL statements with side effects (`CALL`, `DO`, `COPY`, `MERGE`, `REPLACE`, `LOAD`, `GRANT`, `REVOKE`) were neither flagged nor confirmed. They now require confirmation on the server and are marked destructive by the query interpreter.
- **`/vault/decrypt` refuses database credential references** (403): the saved password/DSN references are opened only by the database runner in Go and never returned to the renderer.
- **The fallback database encryption key is bound to machine and user** on Linux/macOS (the same contract DPAPI gives on Windows): a leaked or backed-up configuration directory alone no longer exposes it. Existing plaintext key files keep working.

### Fixed

- **Go Studio: some Go files stayed without semantic colors** (functions, types, parameters, packages). When gopls was still loading a large project, the first request timed out and Monaco never asked again. Failed requests are now retried with backoff (2 s up to 30 s, six times) and every open file is refreshed when gopls finishes loading. The general editor themes also carry the semantic colors, so opening an API Studio editor no longer turns Go functions white.

- **In-app update kept the old version and could leave no app behind.** The helper moved the executable away before installing the new one and deleted it before restoring the backup, so a locked file (antivirus, OneDrive, the just-closed process) could leave the folder empty. The executable is now replaced in place with an atomic rename and is never removed; the new version confirms as soon as its window runtime is ready instead of after the workspace loads, a version mismatch rolls back at once, and `apply.log` records every step. Windows CI now runs the updater tests.

- Claude Code now really receives the configured MCP servers and adOmnia's built-in one: `session/new` still sent an empty `mcpServers` list.

- The database backend's confirmation check for destructive SQL was easy to sidestep: a leading comment hid a `DELETE` or `DROP`, a `WHERE` on its own line was not seen, and only the first statement of a script was checked. It now ignores strings and comments, recognizes a real `WHERE`, and inspects every statement.
- Go Studio error colours now follow the active theme: `--color-danger` was never defined, so editor diagnostics, the context graph and other danger styling fell back to a fixed red. It is now an alias of `--color-error`.
- Go Studio editor tabs scroll the active tab into view and can be switched with the arrow keys, Home and End; only the active tab takes part in the Tab order. The Change Signature and Move Symbol dialogs use the shared modal backdrop, and the window close button and a few red hovers use the theme error colour.
- Revoking trust on a project now also closes its terminals and debug sessions, not just run processes and the language server.
- Saving a file on Windows retries when an antivirus, indexer or gopls briefly holds it, then explains that another program is using the file; saving through a symbolic link keeps the link instead of replacing it with a regular file.
- Errors from tools Go Studio runs (go commands, gist creation, shutdown analysis, move symbol) no longer dump raw terminal output: colour codes are stripped and long output is reduced to its first and last lines.
- The language server connection cancels in-flight requests from the server when it closes, and closing a project no longer skips cleanup if forgetting its recovery data fails. The terminal profile list discovers WSL, Docker and SSH targets in parallel.
- Go Studio pane splitters are visible again on dark skins: the divider uses a theme-derived `--color-divider` token (also on the Git, Markdown, Database, LaTeX, Mermaid, API and Log Inspector resize handles), draws a 2px line at rest that turns accent on hover, drag or keyboard focus, and widens its 10px hit area across the island border instead of covering panel content. Splitters can also be resized from the keyboard (arrow keys, Shift for a larger step) and reset to their default size with a double click; pane clamps and default sizes live in one place shared with the layout loader.
- Database grids show nested values instead of `Object (2 fields)` and `[object Object]`. A cell holding an object or an array previews it on one line (`{ street: "Via Roma", city: "Milano" }`) and opens a cell inspector with the value as a searchable JSON tree — BSON wrappers read as `ObjectId('…')`/ISO while **Copy JSON** keeps the real structure. Clicking a row number opens the whole row (a read-only document card in the MongoDB explorer) with **Copy row JSON**. Query results and the MongoDB explorer both take over the whole window (**Ctrl+Shift+F** while the panel is focused, Esc to leave), an **Expand nested** toggle flattens nested values into dotted columns (`address.city`, `tags[0]`), and JSON/CSV exports stop losing objects: CSV cells are JSON and the JSON export keeps typed Mongo values. Long result sets render only the visible rows (no library), columns resize from a header grip (double click resets), and Table / Tree / JSON views share one control. The panes say what is really loaded: `N rows (limit L, auto-limited)`, `Page X of Y`, and the MongoDB explorer flags when only the current page is in memory.
- Desktop updater: scheduling now prepares the helper before shutdown, waits for WebView data locks to clear, keeps staging and rollback data in the private updater cache, and always relaunches desktop builds with a visible GUI. Failed startups restore the previous version and surface the failed version, reason and `apply.log` in the update notice.
- Windows process launches now share one no-console policy across Go Studio, Git, Docker, Kubernetes, MCP, network tools, log streaming, Copilot and milk. A source guard rejects new background `os/exec` calls, while Go Studio shows architecture, error-analysis and move-symbol work as per-project status-bar tasks.
- Go Studio Play, Build and Debug now resolve executable `main` packages inside `cmd/`, nested modules and `go.work` workspaces. The first Play saves the resolved module-scoped Run configuration; projects with several entry points use the active file, the conventional `cmd/<module>` package or an explicit picker instead of silently running the project root.
- Go Studio folder tests and **Run with Coverage** now include descendant packages, retain the real exit code and bounded compiler diagnostics, and reject empty coverage profiles instead of reporting a misleading 0.0%. Coverage paths resolve across nested modules and `go.work` projects.
- Claude Code and milk now start with the app's proxy and corporate CA settings, preserve classified startup diagnostics, and redact sensitive environment values. Claude's ACP adapter is resolved locally or from the offline npm cache; installation requires the explicit **Install adapter** action, while **Test connection** checks local tools, npm reachability and Bedrock identity.
- Go Studio no longer enters a React #185 render loop when the status bar observes background tasks; the Zustand selector now keeps a stable per-project task snapshot.
- Go Studio now owns Git per project: every open project session gets a bottom Git workbench with Changes, Log and Worktrees for its detected repository root, while the standalone Git shortcut is removed from Home. Go projects also get a conditional Go optimization workbench for pprof, compiler escape/inlining analysis, struct field alignment and project-scoped Go tools.
- Go Studio project tree: dragging a `.go` file into another package now performs a checked semantic move, preserving the file name and header while rewriting package declarations, imports and references across the module. The move is refused without touching disk when it would break compilation, create an import cycle or leave an unexported reference behind.
- Go Studio project tree: the right-click menu now exposes direct **Git Pull** and contextual **Reset to HEAD** actions on the project root, packages and individual files. Reset appears only where changes exist, requires confirmation, restores tracked files and keeps removed untracked files in Local History.

### Added

- **Query console (Database Studio):** a collapsible console beside the editor offers ready-made queries by category (Search, Insert, Update/Set, Delete, Aggregate, Schema/Admin) and by driver — 76 templates for MongoDB, PostgreSQL, MySQL, SQLite and Redis, pre-filled with the selected table or collection and expanded with real tab stops (Tab / Shift+Tab / Esc). Completion knows the loaded schema: SQL columns in context (`UPDATE x SET`, `INSERT INTO t (`, `WHERE`) with their types, Mongo operations/fields and Redis commands in JSON. Under the editor an interpreter explains in plain words what a query does, with a Read/Write/Destructive badge and warnings (no filter, multiple statements, full document replacement, unknown column, unindexed field); chips add a missing `WHERE`, `LIMIT` or a row count in one click. Writes ask for confirmation with a real estimate ("It will affect N rows"), Ctrl+Enter runs the statement under the caret and Ctrl+Shift+Enter the whole script with a per-statement outcome, and the Go side now recognises destructive statements past comments and line breaks. **Ask AI** (opt-in, never automatic) turns a plain-language intent into a proposed query shown as a diff with the same risk badge — insert or discard, never auto-run. Query history and favourites are records (category, driver, connection) with filters, rename, personal templates and a redacted file export.
- **One AI button in Go Studio:** Copilot, milk and Claude Code now share a single **AI Assistant** button in the right stripe and one hub panel with a tab per provider, each with its own status dot (ready / starting / not responding / unavailable) and the classified startup diagnostic as the tooltip. The button reopens the last provider used, remembered across restarts (`adomnia.goide.ai.lastProvider.v1`); `Tools → Open AI Assistant` (**Alt+2**) does the same and the three per-provider commands remain as aliases. The chats themselves are unchanged, and detached chat windows, saved tool layouts and contextual AI actions keep working without migration.

## [1.0.1] — 2026-10-12

### IDE bug fix release

- Completed the Go Studio project-tree workflow: safe drag and drop, semantic package/symbol moves, full file operations, project-wide find/replace, bookmarks, formatting, import optimization, Local History and direct Git stage, revert, pull, push, diff, history and blame actions.
- Added integrated HTML editing and sandboxed preview, Claude file icons, `.gitignore` templates, global editor undo/redo controls and reliable project-root discovery when a Go entry point lives under `cmd/`.
- Added real file and recursive folder comparison, persistent Sources/Tests/Resources/Excluded directory marks, GitHub Gist publishing through an explicitly confirmed `gh` action, and direct package, call and interface diagrams from the context menu.
- Added dev-container startup, handler unit-test generation, request goroutine capture, gRPC capture and retry-policy links to the connected Go Studio workflow.
- Improved Runtime Lens and trace attribution while keeping background polling bounded.

- Go Studio P2: Trace Studio can arm a transient debug group across 2–16 explicitly matched Go projects. A request keeps each breakpoint's service and goroutine; pause/continue and source navigation follow that service. Temporal attribution is labelled probable. Received parent/child span IDs expose service boundaries and missing parents are reported.
- Go Studio enterprise handoffs: project XML/WSDL files open SOAP Studio, WS-Security or XML Tools; standalone SOAP envelopes accept an explicit endpoint and SOAPAction. JKS/PKCS12 files open the existing certificate tools through bounded binary reads. Project PEM paths can be proposed and explicitly applied to HTTP mTLS settings. See docs/GO-STUDIO-P2-PARTIALS-2026-10-11.md for scope and acceptance limits.

- Go Studio P2: source-line Context now shows observed channel/mutex waits, static concurrency findings, paused error values with on-demand Unwrap inspection, and optional values from the matching paused frame. Trace Studio opens a span's source and runtime Context through the entity router.

### Fixed
- Go Studio debugger: after a manual Pause the goroutine list loads even when the current frame has no source, and frame variables show even when Delve cannot list globals.
- Workspace graph: imports between modules of a go.work workspace (or local `replace` directories) are now package edges, so impact and heatmap see them.
- Markdown (AI chats, previews): inline code containing `&`, `<` or `>` showed `&amp;`-style entities.
- gO Studio: calls between modules of a go.work workspace were missing from the Architecture Explorer and the workspace graph; a graph saved by an older adOmnia is now rebuilt instead of reused.
- gO Studio: Code and Edit menu commands stayed disabled ("Open a Go file first") right after opening a file from Go to File.
- Log Inspector: a live service source opened while the saved investigation was loading no longer disappears.
- gO Studio: saving a new run configuration (and the automatic Start workspace setup) failed with `parsing time ""`; Compose run configurations were rejected with `contesto Docker: target non valido`.

### Added
- **Runtime Lens polling:** the lens stops polling the local OTLP receiver while the window is hidden and slows down (3 s → 15 s) after repeated empty polls, so a background editor costs less.
- **Reproduction Studio:** a saved reproduction now also captures the database state relevant to the bug (`db/tables.md`: the tables the observed SQL touches and their schema, read from the matching Database Studio connection), the feature flags the service reads with their captured values (`flags.md`), and the project's declared databases and brokers as a `docker-compose.yml`, so the failure can be replayed without rebuilding the environment by hand. The README steps mention them.
- **Why is this goroutine running?** In the debugger, the goroutine inspector shows the request route or message topic it serves, how long it has been alive (lower bound, from the first pause that saw it), the context it holds walked through its parents with deadlines, and how that context can be cancelled.
- **v1 release surface:** Arcade is removed from the Hub; LaTeX, standalone PDF, Kubernetes and Plugins are omitted from navigation/search and saved Hub tile discovery without deleting code or workspace data. Live Collaboration is an opt-in beta. PDF file imports remain fully supported, and PDFs opened from the Go project tree use the full PDF editor, including in detached Go Studio windows. Git drag rebase/cherry-pick actions are parked; AI and advanced analysis remain available. Scope and reactivation gates are tracked in `mds/V1-RELEASE-SCOPE-TODO.md`.

- **IDE resource monitor:** the bottom-left status bar shows live application/child-process RAM and CPU, with language-server PIDs and project paths in an expandable detail. gopls starts are serialized, idle servers without editors suspend after five minutes and resume on reopening; optional directory filters, module scope and diagnostics on save complement a one-second deep-diagnostics delay.

- **Go memory model helper:** *Architecture Explorer → Memory model* lists, for the function under the cursor, the channels, mutexes, WaitGroups, Once, atomics and go statements it uses, every other place of the package that touches them, the happens-before edges the Go memory model guarantees between those goroutines and common mistakes (locks without unlock, channels only sent to, multiple closes); *Explain with AI* sends it to the chat.
- **Shutdown analyzer:** *Analyze shutdown* (in the startup analyzer) starts the service, sends it an interrupt once ready (SIGINT; on Windows a CTRL_BREAK through a small helper built once with your Go) and checks the graceful shutdown: context cancellation logged, listener closed, database and broker connections closed, exit within the grace period; a process that does not exit is reported with the connections it leaks and, when it serves `/debug/pprof`, the goroutines keeping it alive.
- **Startup analyzer:** *Run → Analyze Startup…* builds a main package, starts it with the run environment and `GODEBUG=inittrace=1`, and shows how long it takes to be ready (port open or a health path answering): a timeline of output lines with the gaps between them, the first connection to each database or broker, the listen and ready moments, and the slowest package `init` functions. The process is stopped as soon as it is ready.
- **Runtime snapshots:** *Snapshot* in the Workspace bar (or *Run → Runtime Snapshots…*) saves a running service's goroutines and heap (from its `/debug/pprof`), recent requests, broker messages, SQL, logs, error lines and traces to `.adomnia/snapshots/*.json`; *Compare* shows what moved between two snapshots: totals, goroutines and heap by function, new error lines.
- **Why is this dependency here?** Change Impact on a `require` line of go.mod (external or local/workspace module) explains it: import chain from `go mod why -m`, the project packages that import it, its inclusive share of the loaded profile, its bytes in the last inspected binary and its vulnerabilities from the last scan.
- **Binary Inspector:** *Architecture Explorer → Binary* builds a main package to a temporary file and shows its size by package and by symbol (each byte counted once, BSS excluded), the `//go:embed` files, the Go version, main module, module versions and build settings (GOOS/GOARCH, CGO, ldflags, VCS revision); *Compare* builds the same package at a branch or commit and lists the size change per package.
- **Event contract drift:** the Go type each Kafka/NATS/AMQP producer serializes and each consumer decodes (JSON, protobuf) is compared per topic — fields a consumer reads that no producer sends, type mismatches that break decoding — and with the project's Avro (`.avsc`) and JSON Schema (`*.schema.json`) files; *Diff* also lists how produced messages changed since a branch or commit (removed fields and type changes are breaking).
- **API contract drift:** *Architecture Explorer → API contract* compares the routes and JSON DTOs of the code with the project's OpenAPI 3 / Swagger 2 file — routes served but not documented, documented but not implemented, fields missing on either side, type and required mismatches — and *Diff* lists the API changes since a branch or commit, marking breaking ones (removed operations, removed response fields, changed types, new required request fields).
- **Live Dependency Heatmap:** *Architecture Explorer → Heatmap* ranks packages by the share of the last loaded profile they account for (inclusive), with coupling (importers × imports), fan-in/out, blast radius and size, and lists the imports between project packages that no profiled call crossed.
- **Architectural drift detection:** `.adomnia/architecture.json` (created from a template) declares layers, allowed dependencies, forbidden imports (standard library too), domain and service boundaries, and the layers allowed to query tables or use brokers; *Rules & drift* in the Architecture Explorer lists violations and import cycles with their location, and *Diff* compares with a branch or commit (temporary worktree, today's rules): new and fixed violations, imports added and removed.
- **Memory leak and allocation regression analysis:** asking the AI with a heap profile diff open sends a leak-suspicion question for `inuse_*` growth and an allocation-regression question for `alloc_*` growth.
- **Debug with AI:** while paused, the debugger toolbar prepares a chat draft with stack, locals, goroutines, the request and its trace, logs, runtime metrics, uncommitted changes, reaching tests and related functions; it recognizes panics, races, deadlocks, context deadlines, DB/Kafka/gRPC errors and slow requests, and offers *Open relevant code*, *Show likely cause*, *Explain why*, *Generate fix*, *Generate regression test*, *Reproduce* and *Compare with previous working commit*. Race cards have *Analyze with AI*.
- **Runtime-aware AI chats:** with workspace context on, Claude Code, milk and Copilot also receive what the running program did in the active file — OpenTelemetry spans (calls, p50/p95, errors), the last profile's CPU and allocation hot lines, and the live service's recent logs with errors first. Bounded and redacted like the rest of the context.
- **Public contracts and risk map in Change Impact:** functions of other modules that use the changed code are listed as *Used by other modules* and raise the risk (public contract); the *Risk* view scores every function and ranks packages by high-risk functions, with the riskiest ones one click away.
- **Change Impact suggests what to call and run:** *Send* on an impacted route opens (or reuses) its request in the API Workspace and sends it; *Open all in API* creates an `Impact: …` collection with every impacted route; *Run* starts an impacted `main`, *Up* a compose service that runs it.
- **Runtime numbers in Change Impact:** the changed function, its callers and the routes that reach it show calls, p95 and errors from the OpenTelemetry spans adOmnia received (live or loaded from a saved trace).
- **Security path analysis:** code security findings reachable from an HTTP route, a gRPC method or a consumed topic (through the workspace graph) are marked *exposed*, listed first, and show which entry points reach them.
- **Impact map:** the Impact tool window has a *Map* view that draws the workspace graph around the changed code — compose services, entry points, routes, tests and callers above it along their real paths, called functions, topics, tables and config below. Click opens the code, Alt+click moves the analysis there.
- **Project graph in Search Everywhere:** Shift Shift also finds HTTP routes, gRPC methods, topics, tables, env vars, config keys, compose services, dependencies and DTOs of the workspace graph (when it is built); Enter opens the place and its change impact.
- **Compose services in the workspace graph:** services of the project's compose files are linked to the `main` their build compiles (build context or Dockerfile folder) and to the services they `depends_on`; Change Impact lists the compose services that run the changed code.
- **External dependencies in the workspace graph:** every module required by go.mod is a node linked to the packages that import it; Analyze Change Impact on a `require` line of go.mod lists those packages, their functions and tests — what an upgrade can break.
- **Env vars and config keys in the workspace graph:** `os.Getenv`/`os.LookupEnv` and viper/koanf getters link functions to the variables and keys they read; Change Impact lists them and the impact of a key shows its readers, their callers and tests.
- **NATS and AMQP in the Architecture Explorer and workspace graph:** publishers and subscribers (nats.go subjects; amqp091-go/streadway exchanges, routing keys and queues) are entry points with their topics, open in Broker Studio and appear in Change Impact like Kafka topics.
- **gRPC methods in the workspace graph:** each exported method of a registered server is its own `Service/Method` node, so Change Impact names the exact RPCs a function reaches.
- **Change impact of a request/response type:** the workspace graph now holds the JSON DTOs of the HTTP routes and the types they contain; Analyze Change Impact on a struct lists the containing types, the routes, their handlers and callers, and the tests to run.
- **Active connections on the Service Map:** each service shows its established TCP connections and each edge the caller's open connections to the callee (database, broker or service port). The process is the span resource's `process.pid` or, without it, the owner of the port its server spans listen on; sockets are read with netstat/ss/lsof at most every 5 s.
- **WebSocket edges in the Architecture Explorer:** WebSocket servers (the function that upgrades) and clients (the `ws://` URL dialed) for gorilla, nhooyr, coder and x/net; client URLs open in the WebSocket client, and the Semantic Workspace Graph links functions to them.
- **Running workspace bar (gO Studio):** while the project's services run, a bar under the toolbar lists them with their detected port, plus **Open API** (the detected HTTP routes as a `<service> API` collection whose requests use `{{service:NAME}}`, so they reach the running service) and **Open logs** (every service streams into the Log Inspector). Also in the Run menu.
- **Port check before Start Workspace:** the ports the workspace binds (Compose services, a run configuration's PORT, `docker run -p`) are compared with the machine's listening sockets; a port held by another process is named with its process and PID before anything starts. Ports published by Docker for the project's own stack are not reported.
- **Clean Workspace (gO Studio, Run menu):** stops every run of the project and runs `docker compose down --remove-orphans` on each detected Compose file; a second confirmation optionally deletes the volumes (local database and broker data).
- **Claude Code in gO Studio:** a third chat next to Copilot and milk, through the official ACP adapter (`claude-agent-acp` on PATH or `npx`), using the `claude` login (optionally ignoring `ANTHROPIC_API_KEY`), with tool permissions in the chat.
- **Semantic Workspace Graph and Change Impact Analysis:** gO Studio keeps a graph of the project (packages, functions, tests, interfaces and implementations, HTTP routes, gRPC services, Kafka topics, SQL tables, entry points), saved locally and reused until Go sources change. *Code → Analyze Change Impact* shows what a change to the function under the cursor can break, through interfaces too: callers, tests (runnable in one click), routes, gRPC services, consumers, queries, modules and an explained risk. Claude Code, milk and Copilot receive the same neighbourhood with every message.
- Signed application updater: stable/beta channels, cached conditional checks, automatic verified download, progress/cancellation and installation after normal guarded shutdown. A native helper retains the previous version and rolls back failed startup. System-managed Linux installs remain under their package manager. Native packaged acceptance is tracked in `docs/UPDATER.md`.
- **Plugin adapters that teach service detection:** a plugin can now declare framework, broker and database adapters that do real work, not just flag a direct dependency. A *framework* adapter contributes handler parameter types (e.g. `*iris.Context`) and route registration methods, so routes are detected and linked to their handlers; a *broker* adapter contributes a protocol and its topic-bearing methods (e.g. `Produce`/`Subscribe` on pulsar), so topics are detected per import; a *database* adapter contributes query methods (e.g. `QueryRaw`), so tables are detected only where the module is imported. Adapters are declared under `contributes.adapters` with `handlerTypes`/`routeMethods`, `broker`/`topicMethods` and `sqlMethods`, validated like the rest of the manifest, and reapplied on enable/disable (the cached project context rescans).

## [0.10.0-beta.1] — 2026-10-10

### Changed
- Start the stabilization cycle toward v1.0.0. Tags identify reviewed releases rather than individual commits.
- Nothing-style API error states and palette-aware Request, Response and Send labels.
- The v1 acceptance gates are tracked in `docs/V1-CHECKLIST.md`.

### Added
- **Start workspace in order:** containers first, then a wait until they are ready (healthy, running or finished with 0), then migrations and seed data one after the other, then the Go services. Migrations and seeds are detected from `cmd/migrate`/`cmd/seed`-style packages (no longer started as services) and Makefile targets; golang-migrate and goose folders are reported. A failed task keeps the services stopped, and every stage is reported in the Run console. Any compound can have *Tasks after the containers are ready*.

## [0.9.78] - 2026-10-10

### Added
- **Redis in Database Studio:** Redis connections (ACL user, TLS, `redis://`/`rediss://` URI), SCAN-based Key Explorer and a JSON command runner with confirmed writes. Guide: `docs/DATABASE-REDIS.md`.
- **Environments for all of adOmnia:** the active environment's `{{VAR}}` now also resolve in Database Studio connections, gRPC, Broker Studio/Kafka and SOAP (before WS-Security signing); Go Studio runs receive it as process environment (run-configuration values may use `{{NAME}}`).
- **Environment stages and Matrix view:** *Add stages* creates Development, Testing, Certification and Production; *Matrix* edits every variable across stages side by side. Each stage stays a normal environment (no migration).
- **Import / Export all environments** (adOmnia file or Postman environment; merge by name; private environments and plain secrets left out of exports).
- **Manage environments everywhere:** from the Hub (*+ Manage environments*), the API Workspace header and the collections menu; right-click an environment to create, rename, duplicate or delete it.
- **Live Collaboration progress:** shared environments with per-variable secret opt-in, collection inbox merge, live Go Studio editing with Yjs, read-only remote project, reconnect with bounded replay, local audit log.
- **SQL completion in Database Studio:** the query editor suggests tables after `FROM`/`JOIN`, columns of the tables in the query (also through aliases like `u.`), and keywords. It opens while typing or with Ctrl+Space; arrows, Enter/Tab and Esc work as in Go Studio. Columns load with the schema for SQLite, PostgreSQL and MySQL.
- **Execution plans in Database Studio:** Explain opens a Plan tab with the plan as a tree (SQLite, PostgreSQL JSON plans, MySQL), full scans and bad row estimates flagged, and the most expensive step highlighted by its own cost. **Explain analyze** (PostgreSQL, MySQL) measures every step; it only accepts SELECT/WITH because it really runs the query.
- **Query → schema:** Schema Explorer puts the tables used by the current query first, marked *in query* and expanded with their columns and types; every table can be expanded. SQL opened from Go Studio's Data access view lands on its schema the same way.
- **Kafka replay and fixtures:** a consumed message has **Replay** (produces it again on the same topic with its key and headers, and shows the new partition/offset) and **Save fixture** (a small `*.kafka.json` file to commit). **Load fixture** in the producer fills topic, key, headers and payload back.
- **Kafka in Go Studio's Architecture Explorer:** a *Kafka topics* section lists each topic with the functions that produce and consume it; consumers show their consumer group (kafka-go `GroupID`, sarama/franz-go group, confluent `group.id`, also when set in a constructor) and producers/consumers their message format (JSON, Protobuf, Avro, Schema Registry…). Retry and dead-letter topics are flagged from their names.
- **JSON → Go struct:** a Kafka message with a JSON payload has **Go struct** (nested types, slices, `time.Time`, pointers for nulls, `omitempty` for keys missing in some items, Go initialisms like `ID`/`URL`); JSON Studio has the same as **Copy Go**.
- **Debug a Kafka message:** in Broker Studio, **Debug consumer** finds the Go function that consumes the topic in an open trusted project, sets a breakpoint right after the message is read, starts the project under Delve and replays the message, so Go Studio stops with the message in hand. Go Studio's Kafka topics list has **Debug** on every producer (breaks on the send) and consumer.
- **.proto in Go Studio:** `.proto` files are highlighted (they opened as plain text). Every `rpc` has CodeLens: the Go method that serves it (from `RegisterXServer`), **Debug** (breakpoint in the handler, project under Delve, gRPC client connected to the debugged service with the rpc selected and a 5-minute deadline) and **Call in gRPC client**.
- **.proto navigation and code generation:** F12 on a message/enum/service type jumps to its declaration, also in imported files; Go to Symbol lists messages, enums, services and rpcs. **Generate Go code** runs `buf generate` when a `buf.gen.yaml` is configured, otherwise `protoc` in the nearest Go module with `protoc-gen-go` (and `protoc-gen-go-grpc` for services) passed explicitly, so plugins outside `PATH` are found; missing plugins can be installed in one step.
- **Live gRPC streams:** client- and bidi-streaming methods have **Open live stream**: send each message when you want, watch replies arrive while the stream is open, then **Close send** (or Cancel). History records the messages actually sent.
- **Docker Lab containers:** the status table shows each container's healthcheck (healthy, starting, unhealthy) and has **Restart** (one container or the whole lab) and **Shell** (opens your terminal with `docker exec -it … sh`). Both act only on the lab's own containers. Docker Lab texts and preset descriptions are now in English like the rest of adOmnia.
- **Plugins:** the plugin manager, install dialog and plugin panels are now in English, and their status colors use the theme tokens (they were fixed Tailwind reds/greens that ignored the theme).
- **Log Inspector:** **Group repeated logs** shows one row per message template (numbers, ids, hex and quoted values ignored, level and service kept apart) with a ×N count. Go panics and goroutine dumps fill the thread field with their goroutine, so the *Thread / goroutine* filter isolates it.
- **Config & Environment (Go Studio, View menu):** every variable the code reads (`os.Getenv`, `LookupEnv`, `env` struct tags) against the `.env`, `.env.staging`, `.env.test`… profiles: *missing* (read but defined nowhere), *not in every profile*, *unused* (defined but never read), the value in each profile (secrets masked) with click-through to code and file, and **Compare profiles**.
- **Trace Studio (Observability → Traces):** a local OpenTelemetry receiver on 127.0.0.1 (OTLP/HTTP 4318, JSON or protobuf, and OTLP/gRPC 4317) that listens only after you start it. Point any OpenTelemetry SDK at it (`OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:4318`) to see real traces: per-service colors, HTTP/DB/RPC/messaging spans, errors and exception events, attributes, **Open source** from `code.filepath`/`code.lineno` straight into Go Studio, and a before/after comparison of two traces.
- **Runtime Lens (Go Studio):** above every line that starts an OpenTelemetry span (`code.filepath`/`code.lineno`), the lens shows calls, p50/p95, errors, how long ago it last ran and *hot path* / *slow path* flags; p99, average and max are in the tooltip. Data comes only from the local receiver; turn it off with View → Toggle Runtime Lens.
- **Service Map (Observability → Traces → Service map):** built from the received traces: services, databases, topics and external APIs, with HTTP/gRPC/SQL/messaging connections showing calls per minute, p95 and failures. Click a connection to open a trace or a failing one, the calling code, the topic in Broker Studio or Database Studio.
- **Trace Studio insights:** each span shows where time and failures come from: network time of a call between services, time a message waited in the broker, the span where an error starts (not the ones that only propagate it), parallel and asynchronous work.
- **Trace → logs:** a span in Trace Studio and a failing connection in the Service Map open the Log Inspector on the lines that carry the same trace id.
- **Service Map → code architecture:** the map opens Go Studio's Architecture Explorer for the code side of the same system.
- **Kafka lag on the Service Map:** a topic → consumer connection shows the consumer group's lag, asked to the brokers the spans name (`messaging.consumer.group.name`, `server.address`).
- **Service Map → handler:** a connection between two services opens both the calling code and the handler that answers it, when the spans carry `code.filepath`.
- **Exceptions and backoff in Trace Studio:** an exception event shows its stack with the project's frames clickable (recovered panics included), and a retry shows how long it waited after the previous attempt.
- **Save and load traces:** Trace Studio saves the selected trace to a file and loads it back (also a reproduction's `trace.json`), so a request seen before a fix can be compared with the same request after it.
- **Trace → debugger:** *Break here* on a span sets a breakpoint on its line in the project that owns it; the next request through that service stops there under the debugger.
- **Retries in traces:** a call repeated under the same parent (or with `http.request.resend_count`) is marked `retry N` in Trace Studio, counted on its Service Map connection and in the Runtime Lens of the calling line.
- **Runtime Lens on consumers:** a message handler line shows how many messages it processed and the rate per minute.
- **Traces in the request timeline:** live requests carry a W3C `traceparent`; when the service (and the services it calls) export spans to the local OTLP receiver, they appear in the request's Timeline with their service, duration and source line.
- **Messages and logs tied by trace id:** a Kafka message carrying the request's `traceparent` (standard OpenTelemetry propagation) and log lines with its trace id are attributed to that request by id, even when other requests are in flight.
- **One request across services:** log lines a consumer in another service prints with the request's trace or correlation id appear in the request's Logs, labelled with that service; a request's Kafka message opens its producer and consumer code, looking in every project open in Go Studio. Services started from a sub-package are named after it (`go run ./cmd/billing` → billing).
- **Replay from the request:** a Kafka message a request produced can be replayed from its Kafka tab (same topic, key, value and headers, without the request's ids).
- **Profile this request:** the flame button on a live response captures a CPU profile from the service's `/debug/pprof` while the same request is sent again for 5 seconds, then opens it in Performance Studio.
- **Re-run with race detector:** from a live response, restart the service with `-race`, send the same request again and see the data races it reports in Go Studio.
- **Go Studio Context pane:** a Context tab next to Structure follows the cursor and shows what that code is in the running system: the route it serves and its last live requests, its SQL with the statements captured, the topics it produces or consumes and the messages seen, the test around it and its last result, interfaces and implementations, goroutines created on the line (at a debugger pause), a go.mod dependency with its importers, the line's problems and Runtime Lens numbers.
- **WebSocket ↔ Go handler:** when a WebSocket URL reaches a live Go service, the client names the handler that upgrades it: *Handler* opens it, *Debug handler* sets a breakpoint on the upgrade and connects under Delve, a live connection's log lines (they carry its id) open with *Connection logs*, and under Delve *Goroutines* selects the goroutines serving the connection.
- **Save reproduction:** after a request to a live service (API Workspace response bar, or the Request tab while debugging) adOmnia writes `repro/<when>-<request>/` into the service's project: README with outcome, numbered steps and the values that will differ on replay, `request.http`, a Go regression test that fails while the bug is there, `queries.sql`, Kafka fixtures, `.env.example`, logs and breakpoint stacks. It also keeps the service configuration (`config.md`: variables the code reads and their .env values) and the request's OpenTelemetry trace (`trace.json`) and the lines other services logged with its id. Secret headers, body fields, log tokens and span attributes are stripped.

### Changed
- **Browser-style request tabs**, a **Nothing-style Send** button in the skin's own colors, and a cleaner composer whose section tabs and body toolbar appear on hover; an empty body opens straight into a JSON editor.
- **Environments and Hosts** switchers moved to the API Workspace header; the sidebar keeps the Workspace switcher.
- **Static Hub wordmark** in the palette colors replaces the animated WebGL mark (`three` removed).
- **Status bar:** Dark / White reset to default colors, *Custom* opens the accent and base color menu; error code, history counter and workspace name removed.
- **Dependencies:** Wails `v3.0.0-beta.28` (Go module, `@wailsio/runtime`, CI), mongo-driver 2.9.2, go-redis 9.23.0, protoreflect 1.19.0, gjson 1.20.0, x/tools 0.51.0, mermaid 12.1.0, react-tabs 1.1.22, plugin-react 6.1.2, postcss 8.5.29.
- **Faster startup:** icons are bundled with the panels that use them instead of one shared chunk, so the initial JavaScript drops by about 62 kB.

### Fixed
- Collections: a new subfolder now expands its parent, so it no longer looks like nothing happened.
- The environment and hosts managers open above the window titlebar instead of inside it (desktop clicks were lost in the drag region).
- Database Studio re-renders when the active environment changes.
- A search handed to the Log Inspector by another panel (Browser Debug, debugger, Trace Studio) is no longer replaced by the saved investigation that loads a moment later.
- Live response views (tabs, Kafka messages, SQL statements) stay readable in a narrow response pane.
- Opening code from another panel (a request's Kafka producer, a trace span, a breakpoint frame) now centers the line in Go Studio instead of moving the caret off-screen or leaving the editor scrolled sideways.
- Stack traces recognise Go module caches under any GOPATH and the Windows Go installation as library code, so only the project's frames are offered to open.
- Go Studio: Ctrl+hover on a symbol no longer fails in the background ("Model not found"); the definition preview reads the target file, standard library and module cache included. Editors also stop disposing a file's model while a split or another view still shows it.
- The API Workspace no longer shows "Something went wrong" after a request to a live service that stopped at no breakpoint.

## [0.9.77] - 2026-10-09

### Changed
- Customizable Hub modules: reorder, add, remove, restore defaults, and swap the Today column.
- Six palette-aware Glyph studio icons replace metallic artwork.
- API workspace uses locally bundled Geist Sans and Geist Mono; custom skins retain typography overrides.
- Monaco editor surfaces follow active theme and personal base colors.
- Database Studio SQL completion suggests schema tables, columns, and keywords.


## [0.9.76] - 2026-10-08

### Added
- **Personal appearance:** Settings > Appearance chooses a primary and a base color, previews them on a card or across the whole app, and saves up to 50 named local profiles. Surface, text and action shades are derived automatically for readable contrast.
- **Base color from the status bar:** right-click Dark or White to pick that mode's base color next to the accent color.

### Fixed
- Clicking Dark or White no longer resets the chosen base color to the adOmnia default: each mode remembers its own base and restores it when you switch back.

### Changed
- **Tris AI plays perfectly:** depth-aware minimax that wins as soon as it can and always blocks; it no longer makes random mistakes. Score: 3 points per win, 1 per draw.
- **Arcade trimmed to Snake, Tris and Pong:** Asteroids, Dot Bubble and Glyph Racer are removed.

## [0.9.75] - 2026-10-08

### Changed
- **Hub fits one page:** the Today column drops the workspace card, the Open workspace button and the daily request counter. Start something new (Open project, New request, Add connection) moves up under the clock, and tighter studio cards keep the whole Hub visible without scrolling, down to 1280×760.

## [0.9.74] - 2026-10-08

### Added
- **Dot Bubble:** aim and shoot patterned bubbles, match three, drop disconnected groups and clear the board. Dot, plus and cross symbols distinguish the three colors; a new ceiling row descends every six shots.
- **Glyph Racer:** switch between three lanes, dodge obstacles and collect energy. Speed increases gradually, with escape lanes preserved in every generated obstacle row.
- **Arcade menu:** six explicit game titles in the Hub. The wordmark and Arcade button open the menu; games are no longer selected randomly. Esc returns to the menu.

### Changed
- All six games share a Nothing-inspired dot-matrix HUD, theme-aware player accents and local best scores. Snake now follows the selected accent palette.
- The arcade engine loads only when a game is selected, keeping optional games outside the app startup bundle.
- Cached background geometry, smooth continuous movement, idle rendering suspension, focus/visibility pause and physics substeps reduce unnecessary rendering and improve collision reliability.

### Fixed
- Fast Pong balls no longer skip paddle collisions; vertical speed is capped.
- Resizing preserves the logical game board. Snake ends with a win on a full board; Tris fits small boards and ignores grid-divider clicks.
- Finished game pieces remain visible instead of blinking away on a frozen final frame.

## [0.9.73] - 2026-10-08

### Added
- **Hub arcade:** clicking the FOLD wordmark now opens a random mini game (never the same twice in a row) in the Today box: **Snake**, **Tris** (tic-tac-toe against a minimax AI that sometimes slips), **Pong** (first to 5 against the AI) and **Asteroids** (turn, thrust, fire; big rocks split). All four share one dot-matrix renderer, so they look the same: Nothing-style dots, text color and accent color, score and per-game best in the Doto font. Arrows/WASD, Space or Enter as the action key, P to pause, Enter to play again, Esc to return to the wordmark.

### Changed
- **Snake:** an accent flash when it eats, a fading tail and a blinking snake on game over. P pauses (Space is now the action key shared by all games).

### Fixed
- **Arrow keys leaked to the app while playing:** the game now owns the arrow keys only while it is active; clicking outside the box pauses it and hands the keyboard back to the app.

## [0.9.72] - 2026-10-08

### Added
- **Snake in the Hub:** clicking the FOLD wordmark opens a dot-matrix Snake in the same box, Nothing-style: the snake in the text color, food in the accent color, score and best in the Doto font. Arrows or WASD to play, Space to pause, Enter to retry, Esc (or the Esc button) returns to the wordmark. The best score is kept locally and the game speeds up as the snake grows.
- **FOLD in the Hub:** the Today column shows FOLD (Ship Notes, MIT), a folded-metal object drawn with Three.js. It opens with the adOmnia wordmark made of particles, which stays until clicked (clicking opens Snake); untouched, it fades into six cycling forms after five minutes, and clicking the forms brings the wordmark back. It holds the "thinking" form while a request is in flight, leans toward the pointer; the metal stays white while the wordmark takes the accent color. Three.js loads only with the Hub.
- **Dot-matrix time and date:** time, date and time zone in the Today column use the Doto dot-matrix font, bundled locally.
- **Spanish README:** `README.es-ES.md` is rewritten from the current README, and both READMEs link to each other.

### Changed
- **The palette colors the brand:** the rail logo, the rail icons and the Hub studio icons follow the accent color in Dark and White.

## [0.9.71] - 2026-10-08

### Changed
- **Hub "Today" column:** the right side of the Hub is redesigned in a Nothing-inspired style: a live dot-matrix clock with date and local time zone, the active workspace with open tabs and time since the last request, an Open workspace button, today's request count and the Start something new actions. Clock, workspace icon and button follow the accent palette in Dark and White.
- **Executable icon matches the app:** the exe, launcher, `appicon.png`, Linux icons and the running window icon use the white mark on the dark tile instead of the neon gradient. The neon tile is kept as `assets/icons/icon-neon.ico`.
- **Database Studio resizes like the rest of adOmnia:** the Connections column, the Favorites/History/Schema column, the MongoDB database navigator and the split between query editor and results use the shared drag handle and keep their size across restarts. The logic lives in the reusable `useResizableSize` hook.
- **Database Studio logos:** connections and the Database Type picker show the SQLite, PostgreSQL, MySQL and MongoDB logos (Simple Icons) in readable brand colors on Dark and White; the selected type shows the logo in white. `BrandIcon` moved to `components/ui` so any module can use it without loading Go Studio.
- **Rail order:** Go Studio is first, followed by API Core. Browser Debug moves from its own rail entry into Power Tools › Debugging.

### Added
- **Today's requests:** every sent request is counted per day, with errors (network failures and HTTP status >= 400) counted separately. The counter is stored locally, survives restarts, resets at midnight and does not depend on response history size or the save-responses setting.
- **Accent color from the status bar:** right-click Dark or White in the bottom-right corner to pick the accent from presets, the color wheel or a HEX value.

### Fixed
- **Moving the window from the Hub:** with the app titlebar enabled, the whole top strip of the Hub is an invisible drag area (double-click maximizes); before, only a small handle next to the window controls worked.
- **Smaller embedded frontend:** two unused PNGs (old logo and neon icon) are no longer shipped inside the executable.
- **Dark column next to the rail:** panels now fade in without sliding, so Chromium/WebView2 no longer leaves an unpainted dark strip beside the rail in White.
- **Go Studio code dark in White:** the request Scripts editor and the OpenAPI spec editor forced Monaco's dark theme, which is shared by every editor on the page. They now follow the app theme.
- **Windows and Linux build scripts use the new icon:** `build.ps1` and `build-linux.ps1` regenerate icons from `adomnia-mark.svg` through `scripts/sync-icons.ps1` (keeping the committed icons when sharp is unavailable) instead of the old ImageMagick pipeline. The plain `go build` fallback also embeds the icon.

## [0.9.70] - 2026-10-08

### Added
- **Live Collaboration (LAN):** Workspace › Live Collaboration hosts or joins a session on the local network over TLS 1.3 with the host certificate pinned by the invite. Invites are single-use and expiring; roles are Viewer, Editor and Controller and are enforced by the host, which can change roles or remove participants. Collections, open requests and non-private environments can be shared. The backend strips secrets before anything leaves the machine, and a preview shows what is sent. Received items wait in an inbox and are imported only on consent, with a warning when they contain scripts.

### Changed
- **New identity:** a hexagonal adOmnia mark replaces the previous logo. The neon tile is the executable and launcher icon; the in-app logo, favicon and running window icon follow the theme (white on Dark, black on White) on Windows, macOS and Linux. Win95 and Sketch keep their artwork. White and black `.ico` files are provided for shortcuts and Linux packages install a symbolic icon.
- **Quieter interface:** the Hub drops its top bar (Ctrl/Cmd+F opens the command palette), global search moves to the bottom of the rail with a search icon, request and response panes no longer repeat their titles, and JSON highlighting uses a neutral, token-based palette.
- **README:** rewritten with new banner and screenshots; old images removed.
- **Go root is a thin binding layer again:** logic moved from root files into `internal/`: `update`, `dropfiles`, `windowchrome`, `devlog`, `aigateway`, `mcp`, `devsession`, `goide` and `copilot`. Wails binding names are unchanged and bindings are regenerated.
- **Working notes moved to `mds/`:** todo lists, the collaboration plan and `PRIVACY.md`. The root keeps README, LICENSE, CHANGELOG, CLAUDE/AGENTS and the GitHub community files.
- **Credits:** Settings shows "All rights reserved · Developed by Andrea Cavallo"; About lists Andrea Cavallo.

## [0.9.69] - 2026-10-08

### Added
- **Custom accent palette:** Appearance settings offer presets, a color picker and HEX input. The locally saved accent updates shared UI tokens, the brand mark, Monaco selections and terminal cursors immediately in Dark and White; reset restores the theme palette. Derived colors preserve readable text and actions, while semantic status and syntax colors remain distinct.
- **IDE plugin contributions:** enabled plugins integrate commands, code actions, analyzers, project templates, language-server lifecycle and Developer Context adapters through the existing sandbox and trust controls.
- **Kubernetes log source links:** pod logs resolve Go file locations against the explicitly selected local project; ambiguous paths remain plain text.
- Community launch material and a collaboration planning document.
- **AI test failure analysis (P4):** the Tests detail view offers Analyze failure for a failed result. It prepares a reviewable milk/Copilot draft with recorded output, failure location and the existing scoped reproduction command (repeat count, shuffle seed, race and build tags). No provider call or rerun happens automatically. Project AI policy and source-location exclusions are checked before preparing the draft; recognized secrets are redacted before limiting output to 40 KiB. Switching test, run or project during preparation discards the stale draft. Native desktop/provider smoke remains tracked separately.

### Fixed
- **Recovery latency checks on shared CI runners:** the original 500 ms budget now applies to the nearest-rank 95th percentile across 50 snapshot writes and 20 recovery loads. Isolated filesystem scheduling spikes remain visible in logs without failing the release; repeated slow writes still fail. Every recovery load verifies all ten buffers and their content hashes.

### Changed
- Editorial main Hub with shared theme tokens, real workspace and request activity, metallic studio icons and the gO Studio entry.
- Consistent Dark/White surfaces and default typography across studios. The footer exposes only Dark and White; API response waiting/loading views use a compact layout without the logo.
- `main` is the canonical default branch, with `develop` retained for development. CI branch filters, documentation and release links no longer reference the redundant `master` branch.

## [0.9.68] - 2026-10-07

### Fixed
- **AI chat editor context:** milk and Copilot now attach the active file path and live editor buffer, including unsaved changes, at send time. Project context includes a bounded, filtered file index rather than assuming the provider knows the editor. Copilot no longer depends on its language server having already tracked the document. milk displays file/project attachment switches and the actual attachment labels; Copilot preserves its switches across detachment. Detached milk receives active-file snapshots and forwards context choices to the project owner. Exclusions, remote-provider project policy and inline-secret redaction apply before sending; missing files are reported explicitly and milk slash commands remain unchanged. Regression tests cover both outbound transports, detached snapshots, project isolation, policy, selections and multibyte prompt limits.

## [0.9.67] - 2026-10-07

### Changed
- README and release notes now describe the modular Go Studio workspace: movable, maximizable and detachable tools, with automatic expansion of the editor and remaining views. The complete native smoke check and future docking features remain explicitly tracked.

### Fixed
- **Sidebar navigation to Git Sync:** opening Git Sync with no active request and no collection no longer crashes with `Cannot read properties of undefined (reading 'request')`. Missing or closed active tabs and tool tabs are ignored when finding a collection request. Two component regression tests reproduce the original exception and cover a stale active-tab ID.

## [0.9.66] - 2026-10-07

### Added
- **Flexible Go Studio tool views:** Run output, service logs, Terminal, Copilot Chat and milk can move to the left, right or bottom, maximize inside the workspace, or open in a native window. Detached tools disappear from the IDE layout; their column/row is reclaimed automatically by the editor and remaining tools, without a placeholder. Closing or bringing back a tool returns its view while its process/conversation remains owned by the project. Drafts, filters and terminal selection stay shared in memory; PTY history bootstraps with a sequence checkpoint. Positions are saved locally per session. Drag docking, arbitrary tab groups, window-bound persistence and a complete multi-monitor/streaming native smoke remain tracked in `docs/architecture/modular-workspace.md`.
- **Kafka roles in Developer Context (P2):** topics detected from Sarama `ProducerMessage` and kafka-go `Writer` now carry a producer flag; kafka-go `ReaderConfig` and franz-go `ConsumeTopics` carry a consumer flag. A topic used in both directions keeps both flags and its source locations across files; saving a file refreshes removed roles. Detection is static and local, for literal topic names; ambiguous `Record`/`Message` values remain unclassified. Detector/merge and manager scan/invalidation tests cover the behavior; no new UI or native interaction was introduced.
- **Plugin extension architecture (P3):** plugins can now run as WASI modules (`runtime: "wasm"`, wazero) with no filesystem, network or environment — stdin JSON, stdout JSON, stderr as log lines, under the sandbox memory and time limits; a plugin can be signed (`signature.json`, ed25519) so install verifies it, a trusted key marks it *trusted*, and any file change after signing disables it; and plugin developer mode (`LinkDevPlugin`) hot-reloads a plugin from its source folder on every change (fsnotify, 300 ms debounce) with dedicated `info`/`error`/`reload` logs. A validated `contributes` block declares commands, code actions, analyzers, templates, languages and adapters, exposed through `GetContributions`. `go test ./internal/plugins` exercises a real WASI module built in-test, signing/trust/tamper detection, contribution validation and hot reload; `go build ./...` passes.

- **Remote development (P3):** Run configurations select WSL distributions, SSH hosts or running containers. Commands map project paths and stop remote process groups when their input closes; SSH hosts and containers also appear as terminal profiles. This executes commands remotely; it does not move the editor or language server to the remote host.
- **Go tools for Kubernetes pods:** the pod Go tab forwards Delve or pprof on a free loopback port and opens Go Studio for remote debug attach, live profiles and execution traces. The pod must already expose the selected tooling endpoint.
- **Distribution templates:** Scoop, Homebrew, Snap and Flatpak manifests, a checksum renderer and optional Scoop/Homebrew publishing workflow. Store/bucket publication remains separately configured; templates do not establish store availability.

### Changed
- Import/export documentation and AI capability aliases now include Insomnia and Bruno. The obsolete `adomniatodolist.md` was removed; Go Studio and OpenShift work queues remain in their dedicated Markdown files.
- CI runs the complete frontend test suite and uncached Go tests before building release artifacts. Desktop release workflows now use the same Wails `v3.0.0-beta.26` pin as the application. Package publishing conditions read secrets through job environment variables.

## [0.9.65] - 2026-10-07

### Added
- **AI actions read the live project:** *Generate SQL Query* and *Generate Migration* attach the real schema (tables, columns, types, NOT NULL, defaults) read from the project's database when a Database Studio connection matches one of its datasources (.env, compose, config). *Generate Kafka Message* attaches partitions, replication, message counts and non-default configs of the code's topics, read from the project's Kafka broker (with the Broker Studio credentials when saved). Every AI action also attaches compiler errors from the other files of the workspace. Read-only, with a 5 s timeout; a service that is down never blocks the action.

### Fixed
- **Collection export tests:** the single-request export comparison no longer depends on a random id; the *Exporting collection...* toast is translated.

## [0.9.64] - 2026-10-07

### Added
- **AI actions in the gO Studio editor:** right-click → *AI: Explain Code, Explain Error, Generate Tests, Improve Error Handling, Find Race Risks, Generate Docs*; the command palette (F1) adds *Generate Benchmark, Generate Fuzz Target, Generate Mock, Find Goroutine Leaks, Find Allocation Hotspots, Find Missing Context Propagation, Explain Dependency, Explain Architecture, Generate API Call, Generate SQL Query, Generate Migration, Generate Kafka Message*. The last six attach the Architecture Explorer's analysis (packages and imports, modules and external packages, HTTP/gRPC endpoints with request types, queries and tables, Kafka producers and consumers with topics). Each action writes a prompt with the real workspace context: the selection or the enclosing declaration, the file's compiler and linter problems, gopls references to the symbol at the cursor, the uncommitted Git diff, the failing tests of the last run and the file's coverage. The prompt opens in the milk or Copilot chat, ready to review before you send it. Secrets are redacted, and `.adomnia/aiignore` and the project AI policy are respected.
- **milk agents from your environment:** *milk settings → Models from your environment* detects DeepSeek, OpenAI, Gemini, OpenRouter, Groq and Mistral keys already set as environment variables (names only, never values). One click adds the agent to `~/.milk/config.json` as primary or escalation, with a `token_cmd` that reads the variable each time milk starts, so the key is never written to disk. milk restarts by itself.

### Fixed
- **Accessibility audit:** Kubernetes service and config map rows can be selected with the keyboard (Enter/Space), and the milk chat's link handler is marked as a delegate, so the source accessibility audit is green again.

## [0.9.63] - 2026-10-06

### Changed
- **milk chat made to be read:** Geist at 13.5 px with full-contrast text for answers, Markdown rendered (lists, emphasis, code, tables; sanitized, no remote images, links open in the browser), JetBrains Mono only for machine output. Slash-command output such as `/agent list` keeps its aligned columns. A chip shows which agent answered (sky for the primary, night blue with ✦ for the escalation), reasoning and tool calls fold away, and the composer, permission prompts and empty states are larger and clearer.

### Fixed
- **Project tree icons:** every folder shows its icon when a folder is opened; before, folders without Git changes could appear without it.

## [0.9.62] - 2026-10-06

### Added
- **Install and update milk from adOmnia:** *milk settings → Install milk / Update milk* downloads the newest [milk release](https://github.com/scoutme/milk/releases) (v0.4.0 or later) for your platform, verifies its published SHA-256 and puts it where milk's own installer would (`%LOCALAPPDATA%\milkin` or `~/.local/bin`), then enables and starts it. The download goes through adOmnia's network policy (proxy, corporate CA, offline mode) and is listed in network activity.

### Fixed
- **Old milk versions:** a milk older than v0.4.0 (no `milk serve --acp`) is now recognized and reported as *too old* with an *Update milk* button, instead of failing with "milk process is not available".

## [0.9.61] - 2026-10-06

### Added
- **milk in gO Studio:** [milk](https://github.com/scoutme/milk) is now an AI chat beside the editor (side pane, tool stripe, *Tools → Open milk*). milk routes each prompt between a cheap primary agent and a deep escalation agent, with tools, MCP and memory. adOmnia starts the milk you installed as `milk serve --acp` (Agent Client Protocol over stdin/stdout) and never bundles a copy, so updating milk from its repository is all it takes to get its new features. The chat shows the routed agent, the tool calls, the model's reasoning apart from the answer, and asks before every tool call unless you turn that off. *milk settings* enables it, sets a custom binary path and shows the process logs. Agents and their keys stay in milk's own config (`~/.milk`).
- **Kubernetes Studio, beyond pods:** tabs for Deployments (ready/desired, images), Services (type, IPs, ports, selector), ConfigMaps (full data) and Secrets (key names and sizes only — values are dropped in the backend and never reach the UI). From a pod: run one-shot commands in a container (`sh -c`, 60 s, last 1 MB of output), download or upload single files (up to 16 MB), and start a port forward. Services forward too. Every forward listens on 127.0.0.1 only, shows its live status in *Port forwards* and stops with the app.

### Fixed
- **Kubernetes Studio context and namespace pickers** read the backend's `{ name }` objects as names: the selectors showed `[object Object]` and never preselected the current context.

## [0.9.60] - 2026-10-06

### Added
- **Context propagation across packages:** the Context Propagation Inspector's *Context graph* is now a drawn graph; its *Project* scope uses typed analysis to follow `context.Context` through calls between packages and lists every function that receives a context but passes `context.Background()`/`TODO()`/`WithoutCancel` on. In the debugger, a context carrying a trace/request id opens the Log Inspector on that id.
- **Architecture decisions:** *Tools → Architecture Decisions…* lists the Markdown ADRs in `docs/adr` and opens them in the editor.
- **Dependency report export:** the Dependency Graph exports a local JSON report with modules, edges, licenses, weight and duplicates, plus updates and vulnerability counts when you asked for them.
- **Trace tree and trace → debugger:** Observability orders spans parent → child with indentation; a structured trace opens a multi-service detail, and spans matching a live debug request open its Split Debug View.
- **WebSocket binary viewer:** binary frames show as Hex/ASCII with the decoded size (first 4 KiB); the original Base64 stays copyable.
- **Benchmark comparisons:** a benchmark result compares with a chosen baseline — the previous run, the measurements saved on main/master (picked automatically when you work on another branch), any earlier commit, or a run pinned as the baseline before a refactor. Runs with `-count=N` keep every repetition: the panel compares medians and runs a Mann-Whitney U test like benchstat, marking a change *significant* or *~ noise* (at least 4 runs per side). A configurable regression threshold (default 5%) highlights slowdowns; saved history records branch and commit, also in the CSV export.
- **Fuzzing Studio:** *View → Fuzzing Studio* lists the project's fuzz targets with their corpus — seeds and failing inputs in `testdata/fuzz` and the inputs Go generated in its cache — and shows each input's typed values. Fuzz with a chosen duration and number of workers, replay one input or the whole corpus, promote a generated input to a regression case, copy it as `f.Add(...)`, delete inputs. Finished runs are recorded with throughput and new coverage; crashes are grouped by failure message, with the minimized failing input one click away.
- **SQL outcome in Live Session:** SQL capture now reads the database's answers too: each statement shows its time, rows returned or affected and the error with its code; slow statements (≥ 100 ms), possible N+1 patterns (the same statement three or more times in a request), transactions with how long they stayed open, and hints for deadlocks, lock timeouts and cancelled statements. *Code* opens the line that runs the statement (from the Architecture Explorer analysis, or a search). pgx's cached prepared statements are now captured on every execution.
- **Data access in Architecture Explorer:** database/sql, sqlx, pgx and GORM calls with their SQL, tables, transactions and prepared statements; a table view shows which functions read or write each table and opens it, or the exact statement, in Database Studio.
- **REST routes understood from the code:** route detection follows group prefixes, resolves the handler behind each route (methods, closures, `http.HandlerFunc`, wrappers, handler factories), lists route and global middleware, and finds the request and response DTOs the handler decodes and writes; OpenAPI generation now includes request bodies, responses and component schemas built from the structs and their `json` tags. Frameworks are small adapters (net/http, chi, gin, echo, gorilla/mux, fiber, httprouter).
- **Route lenses:** *Mock*, *Copy cURL* and *OpenAPI* next to *Open in API Client* above every HTTP route in the editor.
- **Documentation:** *View → Documentation* shows every Go package as `go doc` would (types, functions, methods, notes, links to the source) and every `.proto` file's services, RPCs, messages and enums, with optional hints for undocumented exported symbols and a one-click `// Name ` stub. *Generate* writes `docs/API.md`, `docs/ARCHITECTURE.md` (with Mermaid diagrams), `docs/openapi.json` from the HTTP routes found in the code (opened in API Docs) and `docs/PROTO.md`, never overwriting a file without showing the change.
- **Mermaid diagrams in Markdown previews:** ` ```mermaid ` blocks render as diagrams in Go Studio and in the Markdown module (loaded only when a document has one); `file.go#L12` links in Go Studio's preview open that line.
- **Architecture Explorer:** *View → Architecture Explorer* builds, from the types and without running code, the import graph, the calls between packages, a call graph around any function, the module graph, and the list of entry points and services — `main`, HTTP routes, gRPC services, Kafka producers and consumers with their topics, DB repositories, scheduled jobs and CLI commands — each opening its code or the matching studio (API Client, gRPC client, Broker Studio, Database Studio).
- **Interface Explorer:** every interface with its implementations, near-implementations and their missing methods, who uses it and which methods callers really call, a consumers/implementations graph and gentle hints for interfaces that are too broad, implemented only once or declared on the producer side.
- **Error Handling Intelligence:** *View → Error Handling Intelligence* analyzes every module with full type information and groups problems by rule — ignored, discarded, unhandled and shadowed errors, `%v` instead of `%w`, `err.Error()` breaking the chain, `==` instead of `errors.Is`, type assertions instead of `errors.As`, invalid `errors.As` targets, errors returned without context, `panic` in library code, ineffective or swallowing `recover()`, `return nil, nil`. One-click fixes wrap with `%w`, switch to `errors.Is` and generate a contextual `fmt.Errorf`. Tabs list sentinel errors with their checks, error types with what they wrap, and each function's error paths.
- **Worker pool saturation:** the debugger's Concurrency view reports a saturated pool when every worker started by the same function (at least three) is busy at the pause while other goroutines wait to send on a channel, and selects the workers and the waiting producers.
- **Crash recovery responsiveness check:** an automated test measures recovery snapshots and restore with 10 dirty files on the real store (slowest snapshot ~13 ms locally and ~160 ms on the Linux CI runner, within a 500 ms budget below the 750 ms typing debounce; restore ~6 ms), alongside the real-kill test.

### Changed
- **Go toolchain switching keeps code intelligence in sync:** choosing, installing or resetting a Go SDK re-detects it and restarts gopls; *Reload Go + gopls* and *Install latest stable* in the toolchain dialog, a gopls *Restart* and *Choose binary* in the tools list. Releases and installed SDKs are ordered by real version (go1.26 before go1.9), and a failed gopls install says so instead of staying silent.
- **SonarQube setup is clearer:** the panel says why a scan cannot start (not enabled, project not trusted, scanner missing, token missing), labels the fields as the SonarQube server and project key, and explains that the scan reads the local project, not the service's API URL. `sonar-scanner.bat` on the Windows PATH is detected.
- **Native Linux sessions and local GTK4 builds:** local builds now use GTK4/WebKitGTK 6 by default, while release packaging explicitly keeps GTK3/WebKitGTK 4.1. Linux follows the detected Wayland or X11 session without forcing XWayland; legacy `app-xwayland` settings remain compatible and load as app chrome.
- **Smoother code editing:** Go Studio enables Monaco inertial scrolling, smooth scrolling and smooth caret movement/blinking. Reduced-motion preferences are respected live. Font families, sizes, weights and ligatures are unchanged; font smoothing follows the platform, forced editor text-layer hints are disabled, and Monaco refreshes glyph measurements when local fonts finish loading.

### Fixed
- **API Workspace in its own window shows the collections:** opened from Go Studio's Studios launcher (or detached from the rail), the API Workspace window now has the collections sidebar next to request and response, with the same width and resize handle as the main window.
- **Settings save immediately:** settings no longer wait for the workspace autosave interval. Writes are serialized to preserve update order and save errors remain visible.
- **GTK4 window icon:** native windows explicitly select the embedded adOmnia icon from an in-memory GTK resource, without installing files in the user's profile. Linux's program name matches the packaged `adomnia.desktop` entry.

## [0.9.59] - 2026-10-04

### Added
- **Open modules in windows from the rail:** right-click a module in the rail menu → *Open in a new window* (or *Show window* when it is already detached), or Shift+click it. Detached modules show a window mark in the menu.
- **Studios launcher in Go Studio:** the grid button in the Go Studio toolbar lists API Workspace, Database Studio, Broker Studio, Mock Server, gRPC and Docker Lab; one click opens the studio in its own window beside the code, or brings it forward. It also works from a project that is already in its own window.
- **Links from the code follow the module's window:** *Open in API Client*, *Send request*, *Add to Mock Server*, the Project Services handoffs (Database Studio, Broker Studio, Docker Lab), entity handoffs (database, topics, gRPC, WebSocket) and *Open in Power Tools* run in the window where that module lives and bring it forward, instead of switching the main window. From a module window, *open in Go* returns to the main window's Go Studio. Importing a collection from the project writes it where the API workspace is open, so a detached workspace is never overwritten by a stale copy.

### Fixed
- **Module windows never lose or overwrite edits:** closing a module window (its X, *Bring back here*, or quitting adOmnia) first writes the edits still queued there, with a 3-second safety net for a frozen window. Closing the main window closes the module windows first instead of leaving adOmnia running with only a module window. While the API workspace is open in its own window, the other windows never write their copy of collections, tabs, environments and hosts, and re-read it when it comes back.
- **Handoffs to a module window:** a module window keeps its module selected even after startup restores the main window's last view, so database, broker, gRPC and WebSocket handoffs sent to it are delivered instead of timing out. Module and project windows no longer change where adOmnia reopens.
- **Links from a Go Studio project window:** *open in Go* from a project window opens the code in that window, and Git, plugins, Search Everywhere panels, Log Inspector and Mock links bring the right window forward.

## [0.9.58] - 2026-10-04

### Added
- **Any module in its own window:** the ⧉ button in a panel's header opens that module — API Workspace, Database Studio, Broker Studio, Mock Server, Docker Lab and the other studios — in its own native window, so code, API, database and messages can sit side by side or on separate monitors. One window edits a module at a time: while it is detached, the main window shows *Show window* and *Bring back here* instead of a second copy, pending saves are written before the window opens, and the main window re-reads the API workspace from disk when it comes back. Closing the window also brings the module back. The Hub, Settings and Go Studio stay in the main window (Go Studio projects already move with *File → Open Project in New Window*).
- **Start and stop the whole local environment:** *Run → Start Workspace* detects the project's Compose files and Go `main` packages, reuses or creates shared Compose Up and Package run configurations (with restart on save), groups them in a pinned "Start workspace" compound and starts it, asking for runtime secrets of every member first. Without a Compose stack or service it opens the compound for manual setup. *Run → Stop Workspace* stops every running process of the project, with a controlled Compose stop. Nothing starts without the command and a trusted project.
- **Colour-coded comments in Go Studio:** comment tags stand out in the editor like Better Comments — `TODO`/`HACK`/`XXX` in amber, `FIXME`/`BUG`/`!` in red and bold, `NOTE`/`INFO`/`?` in blue, `* important` in the accent colour and bold. It works for `//` comments and for `#` comments in YAML, shell, Makefile and Dockerfile, ignores `//` inside strings and `//go:` directives, follows the theme colours and updates as you type.
- **Security panel: offline code scan in Go Studio.** *View → Security* (or **Security** in the status bar) now has a *Code* view next to *Dependencies* (govulncheck). It finds hardcoded secrets and committed private keys (masked), disabled TLS verification and old TLS versions, weak crypto and short RSA keys, plain HTTP, SQL and shell commands built from strings, path traversal and zip slip, gob decoding of untrusted input, unbounded request bodies and world-writable permissions. Every suppression needs a written reason (panel or `// adomnia:security-ignore <rule>: <reason>`); a versionable baseline in `.adomnia/security.json` keeps legacy projects readable; *Copy for AI*, *Save .md* and *Ask Copilot* export the active findings. Secrets are generic for every language (`internal/ide/security`), Go rules live in the Go adapter.
- **Vulnerabilities panel in Go Studio (govulncheck):** *View → Vulnerabilities* (or **Vulns** in the status bar) scans the module on demand and ranks findings by reachability (called, imported, required only), with advisory details and aliases, found → fixed version, vulnerable symbols, up to five clickable call paths from your code to the vulnerable symbol (dependencies and stdlib open read-only), the module dependency path, an upgrade preview of the `go.mod` change with a confirmed `go get module@fixed`, and *Copy for AI* / *Save .md* / *Ask Copilot* Markdown export.
- **Profiles from a running service:** Performance Studio → **From service** downloads a profile from `/debug/pprof` of a service on this machine (goroutines, heap, allocations, CPU for 1–60 s, block, mutex, thread creation), checks that it is a real pprof and saves it in the project root, where it opens. Goroutine and thread-creation profiles were the two that `go test` cannot produce. Localhost only, no proxy, trusted projects only.
- **Call graph view:** Performance Studio draws the most expensive functions as a layered graph from callers to callees, with edge thickness by cost and colours by code origin. Recursion does not break the layout. Click highlights a function's calls; double-click opens its source.
- **Line cost in the editor:** the open profile marks hot source lines in the editor with a heat bar in the gutter, the cost and share at the end of the lines that matter (≥ 1%), and a hover with the profile name. **Cost in editor** turns it off.

### Changed
- **A cleaner Hub:** the Hub fits on one screen down to 1280×720 with the headline "Call it. cOde it. Ship it.", a language-neutral **cO Studio** card instead of the Go-only one, new key art in dark, light and sketch variants, and the generic `</>` icon for the studio in the rail.

### Fixed
- **Dependency Graph vulnerability scan always came back empty:** govulncheck `-json` prints a stream of JSON messages, which the old parser read as a single object and silently discarded. Both the Dependency Graph and the new panel now read the stream, verified against real govulncheck v1.8.0 output.

## [0.9.57] - 2026-10-03

### Added
- **Create a profile or a trace in one click:** Performance Studio has a **Create .pprof** button (CPU, Memory, Block or Mutex) and Go Trace a **Create trace.out** button. You pick one local package with tests (`.` or `./pkg`); gO Studio runs its tests with the matching flag on the trusted project, saves a new timestamped file in the project root (`cpu-….pprof`, `trace-….out`) and opens it as soon as the run ends, with a **Stop** button while it runs and a clear message if the package has no tests or they fail. Go Trace now also lists `trace-*.out` files.
- **Optional SonarQube in Go Studio:** *View → SonarQube* (or the **Sonar** button in the status bar) configures a SonarQube server (URL, project key, sources, exclusions) and runs `sonar-scanner` on the trusted project, then imports the open issues from the Web API. It is off until you enable it, and it respects adOmnia's **Offline mode** and corporate proxy/CA; the server URL is validated and normalized, and the scan is refused while offline or for an untrusted project. Issues are listed by severity with file:line navigation, security-only and text filters, and per-severity counts. After the scan it waits for the server to finish processing the report, so the issues shown are the new ones; **Refresh** reimports without rescanning. Works with SonarQube 9.9 LTA, 10.x (including the new HIGH/MEDIUM/LOW severities) and SonarCloud, and its calls are listed under *Settings → Network & Privacy*. A **Copy problems** button copies every shown finding as `file:line [SEVERITY rule] message` (most severe first), **Resolve with AI** sends them grouped per file to the connected AI in adOmnia's preview-before-apply fix flow, and a **baseline** (`.adomnia/sonar-baseline.json`, keyed by rule/file/message so it survives code moving) hides the existing debt so only new problems appear. The SonarQube token is kept in memory for the session only — never persisted, never sent back to the UI — and no process starts without the project being trusted.

### Changed
- **IDE platform, phases 1–12 complete:** shared language registry, project units, SDK plumbing, language-server lifecycle, Run/Test and DAP live behind the language-neutral IDE core and the Go adapter. Existing `GoIDE` service names, settings, workspaces and saved configurations remain compatible. See [the migration plan](docs/architecture/ide-package-rules.md) and [the Code Studio reference](docs/CODE-STUDIO-REFERENCE.md).
- **Language contributions in the UI (phase 10):** the backend now reports its registered languages and their capabilities. The frontend describes each language in `components/ide/languages/<id>/` (icon, menu, commands, editor languages). The Go menu commands require the Go language, the menu bar builds language menus from the contributions, and editor intelligence (completion, hover, navigation, formatting, semantic highlighting, inlay hints, code vision) registers on the contributed editor languages instead of a hard-coded `go`. The status bar shows the active file's language icon, and the language-server status of one language no longer overwrites another's in the same project.
- **Language icons:** the project tree shows Simple Icons brand marks for Java, Kotlin, PHP, Ruby, .NET, C, C++, Swift, Dart, Scala, Elixir, Haskell, Lua and Zig sources, and for Maven and Gradle build files.
- **Project model without Go fields (phase 11):** `project.goModPath`, `goWorkPath`, `modules` and `looseGoDirs` are no longer part of the project returned to the UI. Go modules, `go.work` and loose folders are derived from the language units, and sessions saved by older versions are re-inspected on restore. Pure helpers used by the stores moved from `components/goide` to `lib/goide`.
- **Run/Test orchestration (phase 8):** the core owns test lifecycle, bounded history, result snapshots and progress/final events, plus pre/post tasks, compound runs, environment files, port checks and generic command/Make/Docker workflows. Go-specific flags, test2json, race reports and source mapping belong to the Go adapter. Saved opaque language options reach the runner unchanged; other language adapters and generic commands can run without a Go SDK. Existing flat Go fields remain supported for the current frontend.
- **DAP/Delve extraction (phase 9):** the core owns debugger sessions, breakpoints and DAP operations, with stdio, TCP startup and remote connections. The Go adapter supplies Delve launch/attach settings, error handling and runtime extensions for goroutines, defers, memory and registers.
- **Run tool window icon:** the Run stripe uses the Play icon, so it no longer looks like the Terminal one.
- **Dependencies updated:** Wails v3.0.0-beta.26 (bindings regenerated), xterm.js 6 with the matching fit/search add-ons, Monaco 0.57, lucide-react, Vite and Vitest patches; Go modules fsnotify 1.10.1, IBM/sarama 1.61.1 and modernc.org/sqlite 1.60.1.
- **Performance Studio and Go trace charts redesigned:** one validated palette (colour-blind safe, light and dark) colours every function by origin (your code, dependencies, standard library, Go runtime) across Top functions, flame graph and Callers. The flame graph renders at real pixel size (no stretched text), zooms on click, dims search misses and shows a hover tooltip; root stacks no longer overlap. Callers is a caller → function → callee view, Diff uses a diverging bar with ▲/▼ arrows, and view tabs are a segmented control. The trace timeline has a time axis, a GC/stop-the-world lane and bands, state encoded by colour and thickness, hover tooltips, stat tiles and per-goroutine time mix.
- **Performance reports for AI:** Performance Studio and Go Trace export the current view as Markdown written for an AI assistant (context, glossary, summary, top functions, hot paths, call edges, hot lines, profile diff; trace state breakdown, GC/STW, P utilization, longest blocking, long-running goroutines, scheduler latency, runtime events). *Copy for AI*, *Save .md* or *Ask Copilot*, which opens Copilot with the report in the message box for review. Source locations are project-relative or file names only, never absolute machine paths.

### Fixed
- **Run/Test edge cases:** fast test runs receive their ID before completion is published; trailing test output without a newline is parsed; returned snapshots do not share mutable timestamps or source locations with stored results. Concurrent Docker build/container callbacks preserve separate Rerun requests. Opaque Go options apply race, profiling, target-platform settings and real test coverage, and opaque test package paths remain confined to the project.
- **Language-server startup and workspace symbols:** server specifications carry startup arguments; workspace-symbol requests run independently across servers, preserving healthy results when another server times out.
- **Context menus near the left edge stay on screen:** a menu anchored on its right side (such as the terminal shell picker) is now always kept inside the window instead of opening partly off-screen to the left.

## [0.9.56] - 2026-10-02

### Added
- **Go execution trace viewer in Go Studio:** *View → Go Trace* (or the **Trace** button in the status bar) finds the `trace.out` / `*.trace` files a test run writes with the Execution trace (`-trace`) profiling option and reads them locally with Go's own trace parser — no `go tool trace`, no external process. It shows a **goroutine timeline** (running, runnable, waiting and syscall spans per goroutine), **scheduler activity** per P, **GC/STW ranges**, **blocking by category** (network, synchronization, GC, sleep) and **long-running or still-live goroutines**, plus a **runtime events** list (logs, tasks, regions). Clicking a span, an event or a goroutine opens the corresponding source frame, project files in the editor and standard-library files read-only. A filter narrows the timeline by goroutine id or starting function.
- **Images open in Go Studio:** clicking a `.png`, `.jpg`, `.gif`, `.webp`, `.bmp`, `.ico`, `.avif` or `.svg` in the Project tree no longer fails with *"not a UTF-8 text document"*. Images open read-only in a dedicated preview tab with zoom, fit-to-window and a dimensions readout, and are never sent to gopls or the code integrations. The same mechanism resolves **local images in the Markdown preview** (`![](relative/path.png)`), which previously showed as broken because a `file://` URL is not readable inside the WebView; the backend reads the image from the project and hands the preview a data URL.
- **Visible language-server activity and force reload:** starting, restarting or crashing gopls now always shows a small activity panel in the bottom-right of Go Studio with a spinner, the elapsed time, the indexing message and percentage, and buttons to **force reload gopls** or open its log. A crash keeps the panel visible with the error and the force-reload action, so a slow reload never looks like nothing happened. Starting or restarting gopls sets this state immediately, before the backend answers.
- **Performance Studio (pprof) in Go Studio:** the profiles a test run writes with `-cpuprofile`, `-memprofile`, `-blockprofile` or `-mutexprofile` are no longer just files on disk. *View → Performance Studio* (Alt+0), the **Profile** button in the status bar or the command palette lists every `*.pprof` found under the project (newest first, `.git` and `node_modules` skipped) and opens it in a tool window. The profile is read **locally** with the same parser as `go tool pprof` (`github.com/google/pprof`) — no process is started, no data leaves the machine. Views: **Top functions** with *Flat*/*Cumulative*, value bars, share of the total, *Group by package*, *Hide runtime* (drops `runtime.*` and Go SDK frames) and a function search; a real **flame graph** whose frame widths come from the sample stacks, with a *Flame*/*Icicle* toggle and per-frame value and percentage; **callers and callees** for a selected function (or the heaviest edges); a **sample-type selector** so a memory profile reads `alloc_objects`/`alloc_space` and `inuse_objects`/`inuse_space` separately; and a **diff** against a second profile showing base, target, delta and percentage per function, heaviest changes first. Every function with a `.go` frame opens its source — project files in the editor, standard-library files read-only. Reports are computed in Go (top, flame tree, call edges and cost per source line), so the UI never parses the raw profile. The execution trace (`-trace`) has its own viewer (see *Go execution trace viewer* above).
- **Local replaces in go.mod handled for you:** saving a go.mod in Go Studio that has `replace M => ../path` comments out any other replace of the same module (marked `// adomnia-off:`), because Go refuses two; removing the local replace and saving brings it back. The commit dialog warns when a go.mod you commit has a local replace, and every push from adOmnia (Git Sync, Git Actions, account push, force push) asks for confirmation when the commits being pushed contain one, since that path exists only on your machine.
- **Commit dialog shows the real changes:** the Go Studio commit dialog is now a large two-pane window: the changed files on the left (checkbox to include, click to inspect) and, on the right, the diff of the selected file between HEAD and what will be committed (unsaved editor text included), side by side or unified, with unchanged regions folded. Binary and very large files say so instead of showing nothing.
- **Shell picker next to the terminal tabs:** *+* and the shell menu (PowerShell, Command Prompt, Git Bash, WSL…) now sit right after the terminal tabs, so they stay visible even in a narrow panel.
- **Move Symbol to Package in Go Studio:** *Code → Move Symbol to Package…* moves a top-level func, var, const or type (with its methods) to another package of the module, new or existing. Every reference and import is rewritten across the module, including tests; moves that need unexported names, would create an import cycle or clash with an existing name are refused with the reason, and the affected packages are compiled with the changes in an overlay before the preview opens, so a move that would break the build never reaches your files.
- **Pending deferred calls from the runtime:** *Deferred calls* in the debugger now reads the goroutine's real defer chain (`runtime.curg._defer`): only defers that actually ran, across every frame, in the order they will execute, each with its `defer` line, function and one-click navigation. Debug builds disable open-coded defers, so the chain is complete; when the runtime is not readable it falls back to the source candidates.
- **Where a goroutine was created:** the goroutine detail in the debugger shows *Created at*, the exact `go` statement read from the runtime (`runtime.curg.gopc`) and opened with one click, plus the goroutine that ran it (*by goroutine #N*, selectable).
- **Total coverage against the base branch:** the Patch coverage view gets *Compare total with <base>*: Go Studio runs the same packages' tests on the merge-base in a temporary Git worktree (your working tree is untouched, the worktree is removed afterwards) and shows both totals with the delta in points, packages that are new in the branch and a warning when tests fail on the base.

### Fixed
- **Performance Studio accuracy:** inlined calls are expanded into their own frames (as `go tool pprof` does), so inlined callers appear in the flame graph, the cumulative column and callers/callees instead of vanishing; a function that shows up more than once in a stack (inlined copies, recursion) is counted once per sample in *Cumulative*; the Top list keeps the leaders of every sample type, so switching a memory profile to `alloc_space` no longer hides the functions that allocate most; and *Diff* only compares the same sample type (CPU with CPU, `inuse_space` with `inuse_space`), saying so when the second profile has a different kind.
- **macOS CI:** the disaster-recovery test no longer expects `\` to be a path separator on macOS; the recovery tests are green on Windows, macOS and Linux.

## [0.9.55] - 2026-10-02

### Added
- **Network & privacy for all of adOmnia (Settings → Privacy & Data):** one **Offline mode** switch blocks every connection adOmnia opens by itself to a non-local host — AI cloud providers, Copilot, update check, vulnerability database (govulncheck and gopls vulncheck), Go toolchain and module downloads (forces `GOPROXY=off`, `GOSUMDB=off`, `GOTOOLCHAIN=local`), Git host APIs — while local models and the requests you send from the API client keep working. A single **corporate proxy** (with NO_PROXY) and **CA bundle** apply to the API client, AI providers, Copilot, Git and the Go toolchain (project values still win). A **Network activity** log lists, in memory only, every connection adOmnia opened or blocked (category, host, path without query, status). adOmnia states plainly that it has no telemetry.
- **Private Go modules in Go Studio:** per-host credentials for GOPRIVATE hosts and the internal registry are handed to the Git credential manager (never stored by adOmnia, the token never comes back to the UI); a switch sets `GOAUTH=netrc;git …` so `go` reads them, and **Test module registry** probes the saved GOPROXY with proxy, CA and credentials and explains auth, TLS and proxy failures.

### Removed
- **Minimap in Go Studio:** the editor minimap, its View menu toggle and its setting are gone; saved preferences drop the old key.

## [0.9.54] - 2026-10-02

### Added
- **Flaky Test Detector in Go Studio:** the Tests panel reruns a test or the whole run ×10/20/50/100 in random order (`-count=N -shuffle=on`), counts passes and failures per test, marks flaky tests with a badge and a filter, shows failure rate and min/avg/max duration, and replays the exact order with the printed `-shuffle` seed. A flaky test lists possible causes read from its output (data race, deadlock, timing, port conflict, external service, channel or map misuse, test order) and offers a rerun with `-race` or a GOMAXPROCS correlation (`-cpu=1,2,4,8`) that shows the failure rate per value and whether failures follow parallelism. Tests found flaky are remembered per project on this machine (names and counts only): later runs mark them *was flaky* and include them in the flaky filter until the history is cleared. The copy button in a test's detail copies the `go test` command that reproduces it (filter, `-count`, the printed `-shuffle` seed, `-race`, tags and working directory).
- **Line history in Go Studio:** *Git → Show History for Selection…* lists only the commits that changed the selected lines (`git log -L`), each diffed against the current editor.
- **Test affected code:** *Run → Test Changed and Dependent Packages* runs `go test` on the packages with modified, staged or new Go files plus every package of the module that imports them (transitively, or only from its tests), one run per module.
- **Lint changed files only:** *Code → Run Linter on Changed Files* runs golangci-lint or staticcheck only on the packages of modified, staged or new Go files and reports only those files; the status bar says "in changed files".
- **Faster Find in Files on large repositories:** files are read in parallel and skipped without line scanning when they cannot match; on a 40-module, 4,000-file monorepo the search goes from about 3 s to 0.5 s on Windows. A scale test now measures project open, Quick Open and search on that monorepo (with `node_modules` noise) and fails on regressions.
- **Workspace module graph:** in a multi-module project or `go.work`, *Module Dependencies* has a *Workspace modules* view: which project modules each module requires (with local `replace`), which modules use it, read from the go.mod files without running Go.
- **Per-project AI access:** *Tools → AI for This Project* sets any provider, local models only (Ollama or a localhost endpoint) or off, saved in `.adomnia/ai-policy.json` to commit with the project. Fix with AI and Copilot honour it, on top of the built-in secret patterns and `.adomnia/aiignore`; the settings report includes it.
- **Settings report for privacy and audit:** *Tools → Export Settings Report* saves a stable JSON of what Go Studio may contact and how: trust state, project/global toolchain environment and network mode, AI provider, model, credential mode and gateway, linter. Keys, tokens, passwords and credentials in URLs are redacted, and home paths are left out.
- **Corporate proxy and CA for Go and Git:** the toolchain settings write a corporate proxy (`HTTPS_PROXY`/`HTTP_PROXY`, validated), `NO_PROXY` and a PEM CA bundle (`GIT_SSL_CAINFO`, `SSL_CERT_FILE`) for go, git and gopls, per project or as global default; a proxy password stays in memory only.
- **Offline and air-gapped Go toolchain:** the toolchain settings have a *Network* switch: *Offline* sets `GOPROXY=off` and `GOTOOLCHAIN=local` (only the module cache and `vendor/`), *Air-gapped* also sets `GOSUMDB=off`; *Online* removes those values and keeps every other setting.
- **GOPRIVATE UX:** the toolchain settings validate GOPRIVATE/GONOPROXY/GONOSUMDB (no URLs, credentials, spaces or empty entries, save blocked until fixed), explain what GOPRIVATE does and suggest a pattern from the project's module path.
- **Patch coverage:** the coverage summary's *Patch* view shows, as a pull request would, the coverage of the Go lines changed since the merge base with a chosen branch (local changes included), file by file with the uncovered changed lines.
- **Branch insights from coverage:** the coverage summary's *Branches* view lists `if`, `else`, `case`, `default` and `select` branches whose condition ran but whose body never did, out of all evaluated branches, each opening its line.
- **Coverage by function:** the coverage summary in the Tests panel has a *Functions* view (like `go tool cover -func`) listing every function and method from the least covered, each opening its declaration.
- **Changed symbols in the commit dialog:** Go Studio's commit dialog summarises the functions, methods, types, constants and variables added (+), modified (~) or removed (−) since HEAD in the checked files, with exported and test counts, *breaking* marks on exported symbols that were removed or changed signature (parameter renames excluded), the HTTP/gRPC handlers and the database or broker code they touch (read from the source), a jump to each declaration and a *Test changed packages* shortcut.
- **Pre-commit checks:** before committing, Go Studio saves, lints the changed files and stops if the checked files have gopls errors or lint warnings, offering *Show Problems* or *Commit anyway* (the check can be turned off in the dialog).
- **Disassembly and registers in the debugger:** a paused frame's *Disassemble* shows the machine instructions around the current one (Delve `disassemble`), grouped by Go line with the current instruction marked; the CPU button in *Variables* adds a *Registers* scope to every frame.
- **Memory view in the debugger:** the *Memory* card reads 64 B–1 KB of the paused process from an address (`0x…`) or from the address of an expression such as `&buf[0]`, shown as a hex dump with ASCII; unreadable memory stops the dump with a clear message.
- **Code quality and debt trend:** *Code → Code Quality…* shows gopls/lint errors, lint findings (with the baseline), last coverage and known flaky tests, the top rules and files, and the technical-debt trend of full lint runs (visible + baseline findings) recorded per project on this machine.
- **Custom analyzers as linter:** any binary set in *Go Tool Paths → Linter* that is not golangci-lint or staticcheck runs as `<binary> ./...` and its `file.go:line[:column]: message` output (go vet and `go/analysis` single/multichecker style) appears in Problems, with lint on save, changed-files lint and baseline.
- **Project linter settings:** *Code → Linter Configuration for This Project* opens `.golangci.yml` or `staticcheck.conf`; when the project has none it offers to create a minimal one for the detected linter (golangci-lint v1/v2 or staticcheck).
- **Lint baseline:** *Code → Save Lint Baseline* records every current golangci-lint/staticcheck finding in `.adomnia/lint-baseline.json` (by file, linter and message, so moved code stays hidden); later runs show only new findings and the status bar counts the hidden ones. Commit the file to share it; *Remove Lint Baseline* shows everything again.

### Changed
- **Go Studio project tree:** folders use a Finder-style icon (two-tone Apple blue, front panel tilted when open) in light and dark themes.
- **Grouped Structure panel:** symbols are grouped into Constants, Variables, Types, Functions and Methods with counts; methods sit under their receiver type after the fields, functions show parameters and result, fields and constants their type or value, with GoLand-style letter badges (also in breadcrumb and searches).
- **Minimap on by default:** the editor minimap is on (one-shot migration of saved preferences), fills the editor height with readable blocks and a soft view slider, and the inspection widget no longer covers it.
- **Cleaner Go Studio header:** a larger adOmnia logo, the project shown with the Finder folder instead of initials, and a tidier branch widget.

## [0.9.53] - 2026-10-02

### Added
- **Context Propagation Inspector in Go Studio:** *View → Context Propagation Inspector* (Alt+9) analyses `context.Context` flow in the current file, offline and on unsaved buffers, with editor markers: `Background()`/`TODO()` inside call chains, missing or too-wide timeouts, context stored in structs, leaked `cancel` funcs, ignored cancellation, broken chains and trace-ID propagation.

### Fixed
- **gopls startup error:** opening a file while gopls was starting no longer shows "Error loading workspace folders … addView called before server initialized"; documents are sent only after the initialize handshake.
- **System title bar hidden by default (Windows/macOS):** Settings v13 migrates a saved *System* choice back to the app title bar once; detached Go Studio windows are frameless and use the Go Studio toolbar as their window bar.
- **Hub fits on one screen:** the hero and the studio cards share the viewport height, so all six studios are visible without scrolling.

## [0.9.52] - 2026-10-02

### Added
- **Readable, colour-coded logs:** the Go Studio Run console colours each line by its log level (log, slog text/JSON, zap, zerolog, logrus), dims timestamps and highlights the level token; stderr is no longer red by default, since Go's `log` package writes there — compile errors and panics still are. Console and integrated terminal use the bundled JetBrains Mono (13 px terminal, re-measured once the font loads). Log Inspector colours messages by level and marks error/warning rows.
- **go.mod editor in Go Studio:** the Dependencies dialog has a *go.mod* tab to change module path, Go version and toolchain, add or remove `exclude` and `retract` directives, and preview `go mod tidy -diff` without touching files. Each requirement can list its published versions (*Versions*) to upgrade or downgrade to a specific one. Every change runs `go mod edit`/`go get` after confirmation.
- **Apply part of a change:** the Go Studio change preview (AI fixes, multi-file refactorings) has a checkbox per file and per change block; *Apply selected* applies only what is ticked, recomputing each file from its original text.
- **AI privacy in Go Studio:** *Fix with AI* and *Resolve all with AI* honour `.adomnia/aiignore` and the built-in secret list (`.env`, keys, certificates): excluded files are never sent, not even as package context. Secrets inside code (cloud/API tokens, JWTs, PEM keys, connection-string passwords, string literals assigned to password/secret/token names) are replaced with placeholders before sending and put back into the proposed change. Git commit analysis and AI pull-request drafts send redacted diffs.
- **Per-workspace crash recovery store:** Go Studio keeps unsaved buffers under one `recovery/<workspace-id>` entry per project in the local adOmnia store (never inside the repository); each snapshot rewrites only the project being edited, and the previous single store migrates automatically on first start. Disaster-recovery tests (real process kill during snapshot writes, 10 dirty files) now run in CI on Windows, macOS and Linux.
- **Quick model switch in chat:** Copilot Chat lists the models available to the signed-in account and switches by starting a clean conversation; AI di a0 switches from its own header, verifies the selected model first, and keeps the current model if verification fails. Custom a0 model IDs remain supported without opening Settings.
- **Database/Broker workspace recovery:** Database Studio restores query tabs, active query and limits; Broker Studio now also restores the active protocol, saved profile and Kafka resource tab. Only local metadata and Vault-safe profile references are persisted; brokers are never connected automatically.

### Fixed
- **Debugger error chain:** *Resolve wrapped errors* now reads `fmt.Errorf` wrappers directly (`*fmt.wrapError`), so it also works when the program never calls `Unwrap()` and the linker removed it; other error types still call `Unwrap()`.
- **Tool versions cached:** gopls, Delve and linter versions are read once per binary (size + date) and remembered across restarts; terminal shells (`wsl -l -q`) are re-detected at most every 5 minutes.

### Changed
- **Cleaner window and Hub:** the system title bar is hidden by default and the Hub fits on one screen.

### Verified
- TypeScript passes; 218 frontend test files / 949 tests pass; the startup bundle budget passes.
- `go vet ./...` and `go test ./...` pass; the Windows Wails 3 production pipeline builds a GUI `adomnia.exe` with the embedded icon.

## [0.9.51] - 2026-10-01

### Fixed
- **Go Studio on corporate PCs (VPN/proxy):** SDK detection no longer runs `go version`/`go env` inside the project, where a newer `toolchain` directive made Go try to download it through GOPROXY (21 s measured, then "Go not found" after the 8 s timeout). Go is now available in milliseconds (VERSION file), `go env` completes in the background, results are cached across restarts and timings are logged per phase.
- **No silent toolchain downloads:** processes get `GOTOOLCHAIN=local` unless the user chose otherwise; tool installs pick a version compatible with the selected SDK.
- **Hub artwork in light mode:** the a0 scene now selects the light asset directly instead of relying on competing global CSS selectors, so the illustration remains visible after changing theme.
- **Recovery test hygiene:** background buffer-recovery notifications are DOM-safe, eliminating headless test-suite unhandled rejections.
- **Frontend dependency advisories:** DOMPurify and `fast-uri` are updated to patched releases; `npm audit --omit=dev` reports zero vulnerabilities.

### Added
- **Copilot chat identity:** the chat header shows provider (GitHub Copilot / GitHub Enterprise), host, account and the model actually used, or "Model: managed by GitHub Copilot".
- **Claude Code settings:** the Anthropic and Bedrock providers read `~/.claude/settings.json` and the workspace `.claude/settings(.local).json` (API key/auth token, base URL gateway, model, custom headers, proxy), cached by file date; AI settings list the detected files and variable names, never values.
- **Change Signature in Go Studio:** *Code → Change Signature…* (Ctrl+F6) reorders or removes parameters; gopls rewrites the declaration and every call in one previewed change.
- **Merge editor in Go Studio:** *Git → Resolve Conflicts…* opens the three-way conflict editor without leaving the IDE; each conflict block now has *Ours*, *Theirs*, *Both* and *Base* buttons (also in Git Studio), with a live count of conflicts left.
- **Crash recovery follows a moved project:** unsaved-buffer snapshots of a project whose folder was moved or renamed are offered again when it is opened at the new location (matched by its `go.mod` module path, only if the old folder is gone).
- **Go Studio terminals come back:** reopening a project reopens its terminals with the same name, shell and folder (relative to the project, so a moved project still works); only metadata is saved, never output or processes, and the shells start only on a trusted project when the Terminal tab opens.
- **Dependency Graph in Go Studio:** *Tools → Dependency Graph…* shows the module dependency tree (direct → transitive), duplicate transitive dependencies with who requires each version, per-module license, estimated weight and package-count impact, plus **unused** and **indirect** indicators. **Check updates** reports the latest available version (`go list -m -u`) and **Scan vulnerabilities** runs `govulncheck` on demand; both need the network, while the graph itself is computed offline.
- **Runtime Enrichment in Go Studio:** *Tools → Runtime Enrichment…* overlays the Live Development Session telemetry on the static picture — components actually exercised (routes, source files, datasources, broker topics), call frequency, average and max latency, error counts, dynamic edges (request → file / query / topic) and runtime-only integrations. With a module selected it also flags the static dependencies that never appeared at runtime.

### Changed
- **Fast IDE appearance switch:** Go Studio's bottom status bar now exposes dedicated Light and Dark buttons.
- **Apple-inspired light skin:** cool-white chrome, brighter editor islands, subtle blue-grey borders, larger radii and softer elevation match the supplied macOS-style IDE reference while preserving adOmnia's accent and readable code colors.

### Verified
- TypeScript passes; 215 frontend test files / 924 tests pass; the production Vite build passes.
- `go build ./...`, `go test ./...`, focused Go Studio/theme/runtime tests and the Windows Wails 3 production pipeline pass for version 0.9.51.
- `npm audit --omit=dev` reports zero vulnerabilities.

## [0.9.50] - 2026-10-01

### Added
- **Copilot Ask Chat in Go Studio:** a per-project streaming chat backed by the official Copilot Language Server. Each message can carry the current file, the live Monaco selection and a bounded, secret-filtered workspace-manifest context. Replies stream into the pane; **Stop** cancels the active JSON-RPC request and **New Chat** destroys the server conversation. The built-in secret exclusions and `.adomnia/aiignore` are enforced before context reaches the language server, and chat history is session-only.
- **Extra Go Tools:** *Go → Toolchains* now detects, installs and runs **govulncheck**, **goimports**, **mockgen** and **stringer**, plus any user-defined tool (binary name, optional `module@version`). Tools are found in adOmnia's tools folder, `GOBIN`, `GOPATH/bin` or the `PATH`; **Install…** runs `go install` with the project SDK after confirmation, **Run…** runs the tool with structured arguments in a project folder (no shell) and streams output to the Run console.
- **AI di a0 tool window:** the provider-configured a0 assistant now lives in the same closable right tool window as Structure and Project — a separate choice from Copilot — instead of the former global floating launcher and popup.

### Changed
- **Unified Settings dialog** (*File → Settings…*, Ctrl+Alt+S) gathers every Go Studio preference in one searchable dialog, with links to keymap, toolchains, tool paths and Copilot.
- **Right assistant tool window:** Copilot and AI di a0 are separate stripe choices in the same closable column; each button opens or closes it.

### Fixed
- **Copilot lifecycle hardening:** workspace notifications are gated on server initialization; Copilot starts only with an active project; one active workspace per account/project; and chat resolves a valid model via `copilot/models` (`{}`) before the first turn, so an empty model cache no longer mislabels or drops chat.

## [0.9.49] - 2026-09-30

### Added
- **GitHub Copilot in Go Studio:** official Copilot Language Server (SHA-512 verified install), GitHub.com / Enterprise Cloud / Enterprise Server accounts, ghost text, proxy and company CA, secrets and `.adomnia/aiignore` never sent. Off until enabled.
- **Go Studio terminal:** rename (double-click), split view, Ctrl+click on `file.go:line` and stack-trace frames, Ctrl+F search, copy clean output, clear, per-project command history (secrets never stored, no auto-run) and *Run in Test Explorer* for a typed `go test …`.
- **Low-Resource Mode** and **Low-Resource Mode on Battery** in Go Studio's View menu, with a status-bar badge.
- **Runtime Inspector** in the debugger (slices, maps, channels, interfaces, context, error chain), STATIC lifecycle hints from *Inspect source*, persisted race sources with a regression-test starter.
- **Benchmark Studio:** single or package benchmarks with `-benchmem`, metrics, local history, comparison with the previous run and CSV export; Test Explorer search and filters.
- **Live Development Session:** a Go service started from Go Studio (Run or Debug) is shared by every tool. A debug bar in every tool shows the service, port, paused location and Continue / Step / Stop (F9, F8, F7, Shift+F8, Ctrl+F2). **Debug Request** starts or reuses the service under Delve, waits for its port or health path, sends the request and shows PAUSED AT BREAKPOINT with Open in Go Studio; the response waits for the debugger. See [docs/LIVE-SESSION.md](docs/LIVE-SESSION.md).
- **Request ↔ code:** `{{service:name}}` linked requests with Local / Docker / remote targets; the handler that serves a request (with contract drift against the service's OpenAPI); handler CodeLens in Go Studio (open, run, debug request, last response, history); a Request tab in the Go Studio debugger.
- **What a request caused:** Logs, Debug, Timeline, DB and Kafka views of each request, tied by `X-AdOmnia-Request-ID` or by time; SQL from the service's logs or an opt-in loopback capture proxy (Postgres, MySQL); a Kafka watch without consumer group; service logs as a Log Inspector live source; *Mock this response*.
- **Navigation without losing context:** Go Studio and the API Workspace stay mounted across tool switches; Split Debug View; Ctrl+Tab context switcher; Alt+Shift+1…5 tool keys; palette commands. Interceptor and Browser Debug requests to a live service join its session.

### Changed
- **No separate title bar:** with the integrated window chrome the panel header is the window bar (drag, double-click to maximize, window controls at the right); the app titlebar is the default on Windows and macOS from the first launch.
- gopls diagnostics are coalesced (one update per file every 150 ms, max 1000 per file); the Run console draws the last 5000 lines; large Project folders load in pages of 500.

## [0.9.48] - 2026-09-30

### Added
- **Go Studio Project refresh:** *Reload from Disk* always reads the selected
  file again and asks before discarding unsaved text. *Refresh Folder* and
  *Refresh Project* reload the cached tree branch while preserving dirty tabs
  for Reload / Keep / Compare.
- **IDE-grade Project context actions:** Go files now expose Find Usages,
  Inspect Code, Refactor This, Move to New File, Bookmarks, Reformat, Optimize
  Imports, Run and Debug from the project tree; folders and non-Go files retain
  only actions that apply to them.

### Changed
- **gO rail entry:** the Go Studio launcher uses a compact, transparent cyan
  gO mark and retains the focused left-side active indicator instead of adding
  an intrusive tile around the icon.
- **README:** the Go Studio section now introduces the current IDE screenshot,
  showing the project view, editor actions and Run console in the local desktop
  workspace.

### Removed
- **Brick Workshop skin:** the LEGO-inspired theme, Hub artwork, settings
  entries, translations, built-in theme metadata and obsolete release mentions
  have been removed completely. Existing users fall back to the normal theme
  choices without a workspace migration.

### Verified
- 17 focused frontend tests covering the compact rail, the Project context menu
  and Go Studio disk refresh pass.
- TypeScript, the production frontend build, `go test ./...` and the Windows
  Wails `build.ps1 -Version 0.9.48` pipeline pass.
- Browser smoke check: the compact gO rail entry is visible in the Hub and
  opens Go Studio directly.

Full release notes: [v0.9.48](docs/releases/v0.9.48.md).

## [0.9.42] - 2026-09-29

### Fixed
- Go sources and test fixtures stay LF on Windows (`.gitattributes`), which fixes a Go Studio refactoring test that failed on Windows whenever gopls was installed.

### Added
- **Concurrency View (Go Studio debugger):** goroutine filters and grouping by identical stack; relation chips (channel, mutex/RWMutex, WaitGroup, context, network, database, timer); new diagnostics for channels without consumer or producer, RWMutex contention, a WaitGroup that can never reach zero and excessive goroutine counts; OBSERVED / CONFIRMED evidence badges; a goroutine timeline across pauses; copy snapshot as JSON.
- **Race Detector UX:** *Run with Race Detector* for the active run configuration; races compared across runs (new, recurring, gone), duplicates counted, accesses marked earlier and later.
- **Project tree decorations:** file names coloured by Git status, gopls errors and warnings underlined, a dot on files with failed tests; folders inherit the most important mark. Kubernetes, SQL, proto and script icons.
- **go.work management and Clone Repository** in Go Studio, with a hardened `git clone`.
- **Vulnerability diagnostics in Go Studio:** opt-in (Code menu, with confirmation), gopls marks vulnerable `go.mod` requirements using the Go vulnerability database.
- **Go Studio navigation and generation:** Call Hierarchy (Ctrl+Alt+H) and Type Hierarchy, Go to Test (Alt+Shift+T) with test generation, Recent Locations (Ctrl+Shift+E), Last Edit Location (Ctrl+Shift+Backspace), Next/Previous Problem (F8), and Code → Generate… (Alt+Insert): constructor, getters, setters, extract interface, table-driven test, benchmark and fuzz test.
- **Go Studio editor core:** Sticky Scopes, optional Minimap, Font Ligatures, Zoom (Ctrl+= / Ctrl+- / Ctrl+0), Zen Mode (Alt+Shift+Z), Preview Tab, Type Hints, Save Files on Focus Change, Trim Trailing Whitespace on Save, project-root `.editorconfig` support and Replace in Files through the change preview.

### Verified
- Go Studio Go tests pass; 791 frontend tests across 175 files, TypeScript, the production build and the startup budget pass.
- The debugger and Concurrency View need a manual check with a real Delve session and blocked goroutines.

Full release notes: [v0.9.42](docs/releases/v0.9.42.md).

## [0.9.41] - 2026-09-29

### Added
- **Concurrency-first debugger in Go Studio:** the Debug tool window groups goroutines by package and starting function, shows each goroutine's state (running, chan receive/send, select, mutex, WaitGroup, sleep, I/O…), what it is blocked on and the source line, with a detail card and a folded call stack.
- **Concurrency view:** a state summary, diagnostics for possible deadlocks, blocked channels, mutex contention, possible goroutine leaks and data races, and a flow of starting function → goroutines → awaited channels and mutexes.
- **Race detector:** *Run → Test Current Package with Race Detector* runs `go test -race`. Race reports from tests, runs and the debug console become navigable cards with both accesses and the creation stacks.
- **Inline values while debugging:** variable values appear at the end of the lines of the paused function.
- **More debug keys:** F6 and F10 also step over, F5 also resumes (only while paused).

### Changed
- The Debug tool window is redesigned: larger text, grouped toolbar, Session / Concurrency switch, typed value colours, copy value, lazily loaded scopes and package globals (Delve `showGlobalVariables`, system goroutines hidden).

### Fixed
- The `danger` colour was missing from the Tailwind theme, so error and stop colours in Go Studio had no effect.
- Coloured icon buttons in Go Studio (Run, Debug, Stop, Restricted) lost their colour because unlayered CSS overrode Tailwind 4 utilities.
- gopls telemetry is really off: `GOTELEMETRY=off` is read-only for Go's telemetry library and still started the `** telemetry **` process. gopls now starts with `GO_TELEMETRY_CHILD=2`, which starts no telemetry process (verified with gopls v0.23.0 on Windows) and leaves the global `go telemetry` mode untouched.

### Verified
- Go Studio Go tests pass, including goroutine state inference and race report collection.
- 768 frontend tests across 170 files, TypeScript, the production build and the startup budget pass.
- The debugger UI was checked against a simulated paused session; a real Delve session with blocked goroutines still needs a manual check.

Full release notes: [v0.9.41](docs/releases/v0.9.41.md).

## [0.9.40] - 2026-09-29

### Added
- **Maximize Editor in Go Studio:** Ctrl/Cmd+Shift+F12 or a double-click on an editor tab hides Project, Structure and the bottom tool window, and restores them as they were. Project and Structure get a hide button, and Project a shortcut (Alt+1).
- **Modern Go Studio menus:** icons on every command, check marks for toggles, rounded studio panels and keycap shortcuts.
- **docker compose in Go Studio:** ▶ on `services:` (Up all, Down) and on each service (Up), with Stop running `docker compose stop` and a *Docker Compose* run configuration type.
- **Send to API Workspace:** right-click a Postman, Insomnia, Bruno, OpenAPI or Swagger file in the Go Studio project tree to import it into the API Workspace.
- **Recent projects in the Go Studio project menu:** projects that are not open can be reopened from the toolbar.
- **Encrypt private keys in Power Tools:** the PEM / JKS tool encrypts and decrypts private keys as standard PKCS#8 (PBKDF2-SHA256 600k + AES-256-CBC, verified with OpenSSL). Go Studio opens `.pem`/`.key`/`.crt`/`.cer` there from the project tree.
- **File icons:** the Jenkins emblem for Jenkinsfiles, and a key for `.pem`, `.key`, `.p12`, `.pfx` and `.jks`.
- **Maximize Go Studio:** a toolbar button and Ctrl/Cmd+Shift+F11 hide adOmnia's rail, panel header and status bar.

### Changed
- Confirmation dialogs are redesigned: commands and paths sit in a structured, wrapped, monospaced section, and the dialog has a clear icon (command, question or deletion), a soft blurred backdrop, a spring entry and safe default focus. Go Studio dialogs share the same backdrop and animation.
- The a0 launcher in the bottom-right corner stays hidden and click-through until the pointer comes near the corner (or it gets keyboard focus).
- gopls runs with `GOTELEMETRY=off` and `GOMEMLIMIT=1GiB` unless you set them yourself.
- The README presents adOmnia as one local workspace for APIs and the code behind them, with a gO Studio screenshot.

### Verified
- Go Studio, nettools and Developer Context Go tests pass, including key encryption opened with the real OpenSSL.
- 760 frontend tests across 169 files, TypeScript, the production build and the startup budget pass.
- Docker compose, Dockerfile Build & Run and Stop still need a manual check with Docker Desktop running.

Full release notes: [v0.9.40](docs/releases/v0.9.40.md).

## [0.9.39] - 2026-09-29

### Added
- **Makefiles and Dockerfiles run in Go Studio:** the gutter ▶ offers *Run 'make target'* on every Makefile target, and *Build image* / *Build & Run container* on every Dockerfile stage. Output goes to the Run console with Stop and Rerun.
  - Build & Run starts `docker run --rm -i` only after a successful build, publishing the `EXPOSE` ports.
  - Stop runs `docker stop` on the container.
  - New Run Configuration types: *Make target*, *Docker build* and *Docker build & run*.
  - *Save as Run Configuration…* prefills Dockerfile `ARG`s and marks sensitive ones secret. Secret build args and container variables pass only through the environment (`--build-arg NAME`, `-e NAME`).
  - make is found on `PATH` (`make`, `gmake`, `mingw32-make`), in GnuWin32, or at a path set in Tool Paths.
- **Islands look for Go Studio:** Project, Editor, Structure and the bottom tool window become rounded islands on a darker ground, with pill tabs, gap resize handles and theme-token dark and light variants.
- **Developer Context and entity router:** a local scan of the Go Studio project. It covers modules, services, compose datasources, masked `.env`, OpenAPI/proto/WSDL, Go routes, env reads, SQL tables and topics. Results feed Ctrl+K *Project* and *Symbols* groups, with actions into the API Client, Mock, Database, Broker, API Docs, gRPC and SOAP studios.
- **New Hub:** an aO → gO ecosystem hero, Go Studio as the featured workspace with a static preview, and the a0 laptop scene.

### Fixed
- Go Studio showed HTML, CSS, JavaScript, Dockerfile, SQL, XML, shell and other non-Go files as plain text. They are now highlighted with Monaco's bundled languages, plus a Makefile tokenizer. Makefiles keep real tabs.
- Developer Context never leaks `.env` passwords (quoted values with comments, PASS/PWD keys, DSN forms), shares the first scan between concurrent requests, and serves only detected contracts.
- Entity handoffs to a panel that is still loading end with a notice instead of being dropped silently.

### Verified
- Go Studio tests pass, including a Makefile end-to-end test with the real `make`.
- 755 frontend tests across 168 files, TypeScript, the production build and the startup budget (592,314 bytes) pass.
- The Docker end-to-end test skips without a running daemon; Build & Run and Stop need a manual check with Docker Desktop running.

Full release notes: [v0.9.39](docs/releases/v0.9.39.md).

## [0.9.38] - 2026-09-29

### Added
- **Fix with AI in Go Studio:** a quick fix (lightbulb, Alt+Enter, error hover) and a Problems button that ask the AI provider configured in Settings to fix a Go error or warning. The file and, for `undefined: pkg.Name`, the local package are sent only on click. The answer may touch only those files and always opens in the change preview, applied all-or-nothing and undoable.
- **Real file icons:** gopher for Go sources with a test marker, the Go logo for `go.mod`/`go.work`/`go.sum`, and brand icons for Docker, Git, GitHub Actions, `.env`, Make, OpenAPI, Markdown, YAML, JSON and more across the tree, tabs, Quick Open, Search Everywhere, Find in Files and Problems. The 45 Simple Icons marks (CC0) are generated by `scripts/generate-brand-icons.mjs` and fall back to the text colour when the brand colour is not readable on the active theme.

### Verified
- 734 frontend tests across 162 files, TypeScript, the production build and the startup budget (584,053 bytes) pass.

Full release notes: [v0.9.38](docs/releases/v0.9.38.md).

## [0.9.37] - 2026-09-29

### Added
- **Go Studio sessions and terminal:** isolated multi-project sessions, restore of tabs, layout and unsaved buffers, persisted run configurations without secrets, a real PTY terminal (ConPTY on Windows) and a file watcher with cross-project conflict detection.
- **Tests and debugging:** structured test runner with Rerun Failed, editor coverage, and a Delve (DAP) debugger with breakpoints, stepping, variables, watches, attach and remote `dlv --headless`.
- **GoLand parity:** gopls refactorings with multi-file preview, implementation markers, navigation history, bookmarks, Search Everywhere, Go Tools menu, local history, TODO window, split tabs and GoLand keymap.
- **Git and adOmnia integration:** Git in the editor (branch, gutter diff with hunk revert, blame, history, commit, branch switch); Git Studio follows the Go Studio project's repository; Project Services for Docker Lab, Database and Broker Studio; "Open in API Client" CodeLens; read-only plugin events.
- **Workspaces and windows:** Go Studio workspaces separate from API workspaces; a project can move to its own window with single-window ownership and guarded close.
- **UI:** JetBrains-style Go Studio chrome.

### Fixed
- Process output lost at exit or split inside UTF-8 characters; concurrent runs exceeding the limit; unordered saves; a corrupt state file blocking Go Studio; case collisions in Linux recovery buffers.
- A data race when starting the debugger.
- Initial JavaScript over the 650 kB startup budget.
- `build.ps1` aborting when its output is redirected under Windows PowerShell 5.1.

### Verified
- 711 frontend tests across 159 files, TypeScript, the production build and the startup budget pass. `go vet`, staticcheck and `go test -race` pass for `internal/goide` and `internal/goidewindow` on Windows with Delve.

Full release notes: [v0.9.37](docs/releases/v0.9.37.md).

## [0.9.36] - 2026-09-28

### Added
- **Go Studio editing:** real project tree, Monaco tabs with atomic saves, external-change handling, Quick Open, pinned tabs, reopen closed tab, split editor and a symbolic breadcrumb. `.go` files show a Go gopher icon.
- **gopls intelligence:** per-project language server using the selected Go SDK, unsaved-buffer diagnostics, completion with auto-imports, hover, signature help, definition, implementation, usages, workspace symbols, previewed multi-file rename, code actions, reformat and optimize imports (also on save), a Structure pane and read-only navigation into Go SDK sources.
- **Linting:** golangci-lint or staticcheck, respecting project configuration, with cancellable runs, optional lint on save and findings in Problems, the gutter and the status bar.
- **Run and test:** Build/Run/Stop/Restart with stdin and clickable output, plus gutter ▶ actions for `func main` and individual tests and benchmarks. Tool windows for Run, Problems, Usages and Find in Files.
- **Toolchain and tools:** official Go SDK install and per-project selection; confirmed installs for gopls, golangci-lint and staticcheck; custom tool paths; dependency management through previewed `go get` and `go mod tidy`.
- **IDE menu bar:** File, Edit, View, Navigate, Code, Go, Run and Help with GoLand-style shortcuts and a Keyboard Shortcuts reference.

### Fixed
- A read-only SDK file could overwrite another file's unsaved buffer when switching tabs.
- Process Stop no longer races with natural exit, and gopls reports its final state as soon as Stop returns.
- Cancelled requests no longer produce unhandled promise rejections.
- Ctrl/Cmd+W inside Go Studio no longer closes a hidden HTTP tab.

### Verified
- 595 frontend tests across 130 files, TypeScript and the production build pass. `go vet` and `go test -race ./internal/goide/...` pass against real gopls, golangci-lint and staticcheck, and the package cross-builds for Windows and macOS.

Full release notes: [v0.9.36](docs/releases/v0.9.36.md).

## [0.9.35] - 2026-09-28

### Added
- **Go Studio foundation:** a dedicated local-first Go IDE domain now owns workspace sessions, documents, toolchain metadata, structured processes, LSP, terminal, debug, tests and versioned persistence behind thin Wails bindings.
- **Go Studio navigation:** the new panel is available from the compact `gO` rail entry, router, command palette, translations and a dedicated Zustand store without changing Git Sync ownership.
- **Safe project opening:** choosing a project records its resolved local root and Go module/workspace metadata without running repository code, scripts, hooks, tests or tools. Tool authorization remains a separate explicit state.
- **Architecture contract:** the Go Studio ADR records gopls/LSP, ConPTY/PTY, Delve/DAP, process limits, lifecycle, persistence and multiwindow decisions. `todo-ide.md` tracks sequential implementation gates and the approved visual references.

### Security
- Project paths are normalized, symlinks are resolved and document access is confined to the real project root.
- Persisted IDE metadata excludes document contents, environment values and credentials; no new network listener is exposed by Go Studio.

### Verified
- 565 frontend tests across 122 files, TypeScript, the production frontend build, `go test ./...`, `go build ./...`, `go vet ./...` and the Go Studio race test pass.
- The Go Studio domain cross-builds for Linux and macOS. Wails beta.25 bindings and the Windows desktop runtime were built and launched with an isolated profile; the rail and command-palette flows were exercised in the local preview.

Full release notes: [v0.9.35](docs/releases/v0.9.35.md).

## [0.9.34] - 2026-09-28

### Added
- **AI product model:** a0 now consults a compact capability map of every adOmnia tool (HTTP collections, Mock Server, Broker Studio, Database Studio, MCP, browser/HAR debuggers and more), so it reasons about the product that actually exists instead of inventing generic API-tool features.
- **AI mock generation:** with Agent actions enabled, a0 can generate local Mock Server endpoints from a natural-language description, convert them into the reviewed persisted shape, and open them for review.
- **AI panel navigation:** a0 can return validated `open-panel` actions to open or switch to a specific tool using an exact panel id from the capability map.
- **Multilingual assistant:** a0 now replies in the same language as the user instead of forcing English.
- **Conversation context:** a bounded slice of the recent conversation is included in the prompt so follow-up requests stay coherent.

### Changed
- **Leaner startup:** the fresh Hub loads about 30.5% less initial JavaScript (823,684 → 572,407 uncompressed bytes). Sidebar, command palette, AI assistant, import parsers and closed environment/hosts editors load only when relevant.
- **AI startup:** an unconfigured assistant no longer loads its provider runtime. A verified assistant mounts after the first stable frame, while early Hub clicks are retained during its asynchronous load. Gateway restoration remains deferred and runs only when enabled.
- **Workspace resume:** persisted API workspaces preload their sidebar alongside the existing request-workspace preload. Workspace restoration, credentials, settings and storage formats are unchanged.
- **Startup regression check:** a production-bundle budget now runs in CI and rejects optional AI, YAML, editor, diagram and PDF modules in the static startup graph. Local timing diagnostics contain only numeric timings and byte counts; no telemetry is added.
- **README:** reorganized the public overview, feature groups, platform installation, AI permissions, CLI workflows, development checks and documentation links.

### Removed
- **Bundled game:** extracted a0: Bug Hunt into a separate local project, including its source, tests, artwork and development references. adOmnia no longer ships game assets, an overlay or chatbot commands that launch it.
- **Game-only UI and documentation:** removed unused game translations, preview entry points and the game backlog from the active product documentation. Historical release notes remain intact.

### Unchanged
- The Hub mascot, a0 AI assistant, workspace actions, API tools, Database Studio and Broker Studio remain available. Workspace data and settings are unchanged; existing local game records are not erased.

### Verified
- 563 frontend tests pass, together with TypeScript and the production frontend build. The production browser smoke check covers the Hub, command palette, API sidebar, environment and hosts editors, and the AI connection gate.
- `go build ./...`, `go test ./...` and the canonical Windows Wails production build pass. The separately extracted game retains its source and artwork outside the app.
- Browser warm-cache first-frame samples remain similar (median 83.8 ms before, 80.9 ms after). These are renderer diagnostics, not a measurement of full native Windows startup; see [the performance guide](docs/PERFORMANCE.md).

Full release notes: [v0.9.34](docs/releases/v0.9.34.md).

## [0.9.33] - 2026-09-27

### Added
- **Agent actions:** AI Engine now has an explicit permission that lets a0 create and update supported workspace items when the user asks for a mutation.
- **Root request creation:** structured `create-request` actions are validated, converted into native adOmnia requests, saved outside user collections and opened automatically for review.

### Changed
- **Useful instead of advisory:** when Agent actions are enabled, a0 is instructed to perform supported explicit requests instead of explaining which UI button the user should click.
- **Refreshed product screenshots:** the dark, light and Git interface artwork used by the public project has been updated.

### Fixed
- **Greeting API command:** English and Italian requests to create a greeting API at workspace root have a deterministic local path, so the action still succeeds if a provider ignores the structured-response schema.
- **Mutation safety:** action URLs, methods, names, headers and bodies are bounded and validated before they can reach the local workspace. Credentials remain excluded from the action protocol.

### Verified
- A live DeepSeek request using the environment credential completed successfully, and DeepSeek returned the expected `create-request` action for the Italian greeting prompt.
- All frontend tests, the production frontend build, `go build ./...` and `go test ./...` pass.

Full release notes: [v0.9.33](docs/releases/v0.9.33.md).

## [0.9.32] - 2026-09-27

### Added
- **Native DeepSeek support:** DeepSeek is now a first-class AI provider with its official OpenAI-compatible endpoint, model discovery and curated V4 Pro and V4.1 Flash choices.
- **Intelligent credential discovery:** adOmnia can resolve the selected provider's exact key from the process environment, saved adOmnia Environments, Vault references and standard workspace `.env` files without exposing or persisting the resolved secret in AI settings.

### Changed
- **AI Engine workspace:** provider selection, model search, connection testing and advanced configuration now use a responsive master-detail layout with cloud/local grouping, optimization presets and a persistent active-configuration footer.
- **Generic English a0:** the assistant opens with a neutral English welcome, answers in English and never assumes or invents the user's name.

### Fixed
- **Credential fallback behavior:** automatic discovery preserves explicit provider settings and existing OpenAI-compatible environment behavior while checking only exact, provider-specific variable names.
- **AI configuration clarity:** automatic credentials show their source rather than a secret value, and Cancel reliably restores the last saved provider configuration.

Full release notes: [v0.9.32](docs/releases/v0.9.32.md).

## [0.9.31] - 2026-09-26

### Added
- **Reactive Hub mascot:** a0 now appears as a complete, uncropped full-body character between the four Hub cards. Each card has its own pose and expression, with smooth cross-fades, restrained motion, keyboard focus support and reduced-motion handling.
- **Terminal Green:** a near-black, WCAG-checked built-in theme with a focused signal-green palette, matching brand artwork treatment and a quick switch in the status bar.
- **Product planning artifacts:** added the accepted direction for controlling a running adOmnia desktop through MCP and an interactive connection-error response sketch with three recovery patterns.

### Changed
- **a0 is the intentional game entrance:** Bug Hunt opens only when the user explicitly asks the chatbot to play in English or Italian. Negative requests and ordinary mentions do not trigger it; spinning the Hub logo is now only a visual fidget.
- **Hub-to-assistant flow:** clicking the mascot opens the compact chatbot when the selected provider/model pair has been verified. Otherwise the Hub explains what is missing and links directly to Settings → AI Engine.
- **Focused Settings:** Themes, Templates and Plugins now live inside Settings instead of occupying a separate Workspace rail group; Git Sync remains the focused Workspace destination.
- **Broker Studio:** the event-broker workspace is organized around saved connections and their event streams, with connection-aware navigation and tests for the connection model.
- **Brick Workshop:** stronger tactile treatment across the rail, tabs, workspace header, editors and active request states while retaining reduced-motion support.

### Fixed
- **Mascot composition:** replaced the cropped mascot and malformed arm treatment with dedicated transparent full-body renders for the resting state and all four Hub reactions.
- **AI/game behavior:** opening a0 from the Hub requires a verified connection, and local intent recognition launches Bug Hunt without sending the play command to an AI provider.
- **Documentation hygiene:** removed obsolete implementation scratch documents and kept current product behavior in the README, changelog, release notes and planning artifacts.

Full release notes: [v0.9.31](docs/releases/v0.9.31.md).

## [0.9.30] - 2026-09-26

### Changed
- **a0, made compact:** the assistant is now a 48 px circular launcher rather than a labelled pill. It disappears while its smaller 320 × 380 px chat is open, and the chat can be expanded when a longer conversation needs room.
- **Focused assistant header:** the header is 44 px high, uses a small avatar and keeps provider/model information in an on-demand menu instead of a persistent technical line.
- **Quieter first conversation:** a0 opens with “Ciao Andrea, cosa facciamo?” and two compact prompts that disappear after the first message.
- **Subtle personality:** opening, idle, thinking and hover movements are intentionally brief and respect the operating-system reduced-motion preference.

### Fixed
- **AI availability:** a0 is no longer shown merely because AI is enabled. It appears only after **Test connection** succeeds for the currently selected provider and model; changing either, or a failed test, hides it again.

Full release notes: [v0.9.30](docs/releases/v0.9.30.md).

## [0.9.29] - 2026-09-26

### Added
- **Quick root requests:** right-click the active workspace header and choose **New Request** to create an immediately visible request at the top of the sidebar, outside every user collection. Quick requests stay local, persist with their workspace and can later be moved into a collection.
- **Brick Workshop skin:** an optional tactile, playful visual skin is available alongside the existing themes without changing the default appearance.
- **a0 AI companion:** when AI is explicitly enabled, a0 appears as an expandable chat companion in the lower-right corner. It can explain the active workspace, draft Flow instructions, route to API Docs, and propose headers for the active request. Header changes remain a visible, one-click review step; it never changes an API request autonomously.

### Changed
- **Denser collection navigation:** Workspace, Environment and Hosts are now three compact controls on one sidebar row. Their management actions remain available in their menus, leaving more room for Collections.
- **Dependency refresh:** Wails and its runtime were updated together to `3.0.0-beta.25`; Sarama and Bart were updated to their compatible current releases.

### Fixed
- **Workspace startup resilience:** incomplete legacy request tabs are repaired during hydration instead of causing a recoverable UI error.
- **Windows executable details:** generated Windows resources now receive the actual release version, description and build metadata instead of unresolved template values.

Full release notes: [v0.9.29](docs/releases/v0.9.29.md).

## [0.9.28] - 2026-09-26

### Fixed
- **Git Sync commit graph:** scrolling through a loaded history and returning to an earlier commit no longer breaks or truncates graph connections. Loaded rows remain mounted while history continues to load incrementally.

Full release notes: [v0.9.28](docs/releases/v0.9.28.md).

## [0.9.23] - 2026-09-24

### Fixed
- Developer Desk pickup shelves stay stable; the final code module rests on the desk.
- Exit visuals now respect the living guard and explain why the exit remains locked.

Full release notes: [v0.9.23](docs/releases/v0.9.23.md).

## [0.9.22] - 2026-09-24

### Changed
- Bug Hunt: removed enemy trajectory and move previews in Developer Desk while keeping actual impacts visible.
- Head stomps damage the attacking Brute and take priority over impact damage.
- Added longer grapple crossings and replaced first-stage rewind, sudo and freeze pickups with shields, ammunition and movement boosts.

Full release notes: [v0.9.22](docs/releases/v0.9.22.md).

## [0.9.21] - 2026-09-24

### Changed
- Bug Hunt: rebuilt Developer Desk opening, code packets, physical power modules and six new enemy silhouettes.
- Clicking outside the game no longer pauses it automatically.

Full release notes: [v0.9.21](docs/releases/v0.9.21.md).

## [0.9.20] - 2026-09-24

### Changed
- Bug Hunt: tuned ground/air movement, C ground slide with momentum-preserving long jump, stronger held stomp and connected book/platform routes.
- Developer Desk: optional roaming Gremlin/Phantom, expanded active Brute finale and distinct common enemy silhouettes.
- Updated IT/EN controls; removed the poorly integrated wrist-weapon overlay.

Full release notes: [v0.9.20](docs/releases/v0.9.20.md).

## [0.9.19] - 2026-09-22

### Added
- **Bug Hunt developer-world campaign:** distinct Dev Desk, Datacenter and Legacy visuals; themed platforms, a collapsing keyboard, rack lifts, fan columns, cycling pods, CPU pressure and an overheating escape.
- **New encounters:** flying dive bugs, aimed Timeout drones, growing Memory Leaks, charging Race Conditions, Deadlocks, zombies, clones and an exit-guarding NullPointer. The extended first stage now has 21 enemies.
- **Three-phase Legacy Monolith:** SOAP/XML/500 volleys, timed rule overrides, falling Java 6 debris and CORE/SESSION/SOAP modules that gate the final hit.

### Fixed
- **Controllable boss gravity:** a three-second warning, five-second inversion, playable ceiling and normal-gravity safe zone beside the boss replace proximity-pinned inversion. Commands expire even outside the arena.

### Changed
- **Campaign progression:** precision, moving infrastructure and rule changes introduce the mechanics reused by the boss. Three lives remain shared across all stages.
- **Records:** developer-world.v5 migrates only audio and reduced-motion settings from previous profiles, preserving old records and workspace compatibility.
- Synchronize desktop and npm manifest/lockfile versions for release packaging.

Full release notes: [v0.9.19](docs/releases/v0.9.19.md).

## [0.9.18] - 2026-09-22

### Added
- **Bug Hunt — a0 has a personality:** the eyes track the nearest enemy or projectile, eyebrows and mouth tense with the danger, landings squash proportionally to the impact, an edge makes a0 wobble for balance, and a checkpoint raises both arms. The hitbox is untouched. Reduced motion keeps the poses but drops the oscillation.
- **Bug Hunt — contextual quips:** IT/EN speech bubbles after a death, at a checkpoint and after a close call, positioned above the popups so nothing overlaps.
- **Bug Hunt — Localhost is a full level:** 3220 px to 4820 px, 8 enemies to 15, extra platforms and grapple anchors, and 21 additional bits (156 across the campaign). Hotfix at x=4590, exit at x=4700. API Gateway and Production keep their geometry.

### Changed
- **Bug Hunt — three lives for the whole campaign:** three hearts in the HUD. A hit or a fall costs one; checkpoints and environment changes do not refill them. At zero the run stops with a campaign restart or exit, and a defeat never writes a victory record.
- **Bug Hunt — records move to `adomnia.bughunt.preferences.three-lives.v4`:** only audio and reduced-motion preferences migrate, from the first existing key among `arcade.v3`, `campaign.v2` and `v1`. The old keys stay in place and the `.adomnia` workspace format is unchanged.

Full release notes: [v0.9.18](docs/releases/v0.9.18.md).

## [0.9.17] - 2026-09-19

### Fixed
- **Bug Hunt — the Legacy Monolith could not be defeated.** An arena slab sat directly above the core, catching the fall that damages it. The slab moved beside the core, and a regression test now fails if anything solid enters the approach band above it.

### Changed
- **Bug Hunt platforms are built, not drawn as rectangles:** every slab now has a lit rail, end caps, etched circuit traces, a recessed glyph window (`>>>`, `</>`, `<   >`, `/ / /`) and a neon accent per role. Ground slabs carry a chassis with vent bays, status lights, bolts, pylons and cabling; floating slabs get pulsing anti-gravity mounts; the arena ceiling is the same slab hung upside down.
- **A clearer start menu:** the dense mission paragraph is replaced by a goal box, a controls grid with real key caps, and a LIVES panel that states the rule. The HUD pill now reads `LIVES ♥♥♥ 3` instead of three bare glyphs, and turns red on the last life.
- **Dependency sweep:** every direct Go module and every npm package updated to its current release — `wails/v3` and `@wailsio/runtime` to 3.0.0-beta.23 (moved together, as the IPC layer requires), `golang.org/x/crypto` 0.57.0, `golang.org/x/net` 0.59.0, `grpc` 1.84.0, `goja`, `nats.go` 1.54.0, `klauspost/compress` 1.20.0, `modernc.org/libc` 1.77.0 and others; `vite` 8.3.0, `vitest` 5.0.1, `postcss` 8.5.28, `lucide-react` 1.47.0, `yaml` 2.9.1.

### Held back
- **mermaid 12.0.0** stays on 11.17.2: it pulls `chevrotain` → `lodash-es` with five high-severity advisories (code injection via `_.template`, prototype pollution in `_.unset`/`_.omit`). 11.17.2 keeps `npm audit` at zero.
- **`digitorus/pkcs7` and `digitorus/timestamp`** stay pinned: their current releases require Go 1.27 and this project targets Go 1.26.5. Raising the toolchain floor is a separate decision — it affects CI and every contributor.

Full release notes: [v0.9.17](docs/releases/v0.9.17.md).

## [0.9.16] - 2026-09-19

### Added
- **WebSocket parallel send:** split the composer with a line containing only `---` and fire every command `N` times concurrently (1–500). `{{$i}}` resolves to the 1-based send index, and the log reports `ok/total` with elapsed milliseconds and the first error.
- **Bug Hunt — debug gun:** hold F to fire debug packets. They close bugs, knock SOAP envelopes out of the air, and armoured bugs take two.
- **Bug Hunt — reactive enemies:** chasers wake within 320 px and charge without leaving solid floor; turrets track a0 within 430 px and return fire every 1.85 s behind a visible aim line and charge pips.
- **Bug Hunt — a boss that rewrites the rules:** the Legacy Monolith announces a command for 1.7 s, then executes it — `sudo reverse gravity` (a0 lands on the arena ceiling and jumps down onto the core), `fork() → 3 clones`, and `systemctl stop platforms`. Every rule is local to the arena and ends with its phase.

### Changed
- **Bug Hunt — the Legacy Monolith** is a full tower: a CRT face that tracks a0, the legacy stack it will not retire, sticky notes, and two fists that lob SOAP envelopes in an arc. The old ground wave is gone.
- **The secret is easier to find:** one full spin of the home-screen logo asks whether you want to play. The three-turn gesture and the 30-second hold are gone, and the invite can be dismissed.
- **Dependencies:** `wails/v3` and `@wailsio/runtime` to 3.0.0-beta.22 (moved together, as the IPC layer requires), React and React DOM to 19.3.0, `tailwind-merge` 3.7.0, `autoprefixer` 10.6.1, `modernc.org/sqlite` 1.59.0, `mongo-driver/v2` 2.9.1, `amqp091-go` 1.15.0.

### Fixed
- **Bug Hunt boss layout:** a duplicated announcement covering the boss's face, the state line printed across the legacy stack, wall graffiti drawn over the checkpoint terminal, and a0's `aO` reading as `90` while upside down.

Full release notes: [v0.9.16](docs/releases/v0.9.16.md).

## [0.9.15] - 2026-09-18

### Added
- **Bug Hunt DELETE wave:** in Production the floor is deleted behind a0. Platforms the wave passes stop being solid, outrunning it to the checkpoint pays 400 points, and stopping costs a life. Four new high ramps offer a faster line and the Breakpoint power freezes the wave.
- **Magnetic grapple:** press E to latch onto the glowing nodes above every main-route gap. The cable swings like a real pendulum, W and S reel it in and out, and releasing it launches a0 and refills the dash, so grapple, launch, dash and bug hits chain without touching the ground.

Full release notes: [v0.9.15](docs/releases/v0.9.15.md).

## [0.9.14] - 2026-09-17

### Added
- **Bug Hunt encounter chains:** successful bug hits recharge the dash; optional aerial enemies give players a route for linking stomps, double jumps and dashes.
- **Bonus Rush:** collect six bits in eight seconds for 500 bonus points in each stage. The challenge is optional and never blocks the campaign.
- **Arcade results:** final S/A/B/C score rank, bonus challenge tally, and boss hit rewards that cannot be farmed through retries.
- **Final boss escalation:** the Legacy Monolith warns and fires a double wave in its last phase.

### Fixed
- **Game framing:** canvas scaling no longer crops the bottom of the level, and hint text no longer covers the player.

Full release notes: [v0.9.14](docs/releases/v0.9.14.md).

## [0.9.13] - 2026-09-17

### Added
- **Bug Hunt campaign:** the hidden hub game now has three stages (Localhost, API Gateway, Production) with moving and crumbling platforms, timed firewalls, hopping Retry bugs and the Legacy Monolith boss, plus stage-clear screens and campaign records.
- **New moves:** double jump, a dash that defeats bugs and crosses firewalls, springs with reward trails and a combo score multiplier.
- **Developer power-ups:** git revert (press R to rewind three seconds), Breakpoint (freezes bugs, firewalls, platforms and the boss), sudo (temporary root immunity that deletes bugs on contact) and Garbage Collector (a shockwave that frees every bug in range), in every stage and in English and Italian.

Full release notes: [v0.9.13](docs/releases/v0.9.13.md).

## [0.9.12] - 2026-09-16

### Added
- **MongoDB Explorer:** a Compass-style workspace with a database/collection tree, collection stats and Documents, Aggregations, Schema, Indexes and Validation tabs. Documents supports mongosh-syntax filters, server-side paging, list/JSON/table views, type-preserving edit, clone, delete, insert, JSON/NDJSON/CSV import, filtered export, explain plans and export to mongosh, Node.js, Python, Go and Java. The previous JSON runner remains available.
- **MongoDB connection options:** URI options (`authSource`, `tls`, `replicaSet`…) and SRV (`mongodb+srv`) connections.
- **a0: Bug Hunt:** a hidden platformer in the hub (spin the logo three times or hold it for 30 seconds). The first level, Localhost, is complete, runs offline, keeps local records and follows the app language.

### Fixed
- **MongoDB authentication:** connections no longer fail with `SCRAM-SHA-1 ... not enabled` when the user lives outside the default `authSource`; adOmnia retries with SCRAM-SHA-256 and the selected database, and explains `authSource` on real failures.
- **Hub logo gesture:** exactly three turns now registers reliably and the logo keeps its momentum before easing upright.
- **UI localization guard:** new hub labels are translated through the shared UI dictionary.

Full release notes: [v0.9.12](docs/releases/v0.9.12.md).

## [0.9.11] - 2026-09-15

### Added
- **Staged Flow Stress:** editable warm-up, steady, spike, recovery and cooldown phases support target VUs, ramp duration and explicit measurement inclusion, with up to 200 local virtual users.
- **Dataset-driven flows:** CSV columns become per-iteration variables with sequential, per-VU or pseudo-random row allocation plus built-in VU, iteration, timestamp and UUID values.
- **Performance diagnostics:** APDEX and its release gate, active-VU timeline, latency histogram, and a persistent 12-run p95/RPS trend join the existing traffic, error, percentile and baseline views.
- **Headless flow stress:** portable CI plans run through `adomnia stress` with data handoffs, retries and error branches plus CLI/JSON/JUnit output, dataset/env overrides and non-zero gate failures.

### Changed
- **Decision-grade reports:** warm-up/cooldown traffic no longer distorts measured RPS or percentiles; CSV marks phase/measurement and offline HTML carries the richer charts.
- **Local history:** recent flow stress summaries survive restart and can be selected as comparison baselines without reopening an export.

Full release notes: [v0.9.11](docs/releases/v0.9.11.md).

## [0.9.10] - 2026-09-15

### Added
- **AI Flow Architect:** natural-language instructions can now describe ordered calls, response-field extraction into `{{variables}}`, success paths and recovery branches for network errors, timeouts and HTTP failures. The preview exposes data handoffs and recovery paths before applying the generated flow.
- **Decision-grade stress tests:** Smoke, Load, Spike and Soak presets join configurable p95, error-rate and throughput release gates, run verdicts, long-tail and bottleneck diagnostics, normalized error fingerprints, aggregate percentiles and data-rate metrics.
- **Log Inspector P3:** reusable parsing profiles, integrity diagnostics for missing data, clock skew, truncation and uncertain correlation, request diffs, metric extraction and a local evidence-grounded AI investigation assistant.

### Changed
- **Richer stress evidence:** HTML and JSON reports now carry release checks, diagnosis, overall p95/p99, status totals and grouped errors while remaining compatible with earlier v1 baselines.
- **Cross-platform acceptance:** the final four-service JSONL/Go/mixed-log investigation journey and its keyboard/resizable-panel contract run in Windows, Linux and macOS CI jobs.
- **Dependency refresh:** Wails and the frontend/Go dependency set were updated together.

### Fixed
- **Variable context menu:** right-click now recognizes `{{variables}}` in wrapped editors and non-JSON request bodies.

Full release notes: [v0.9.10](docs/releases/v0.9.10.md).

## [0.9.9] - 2026-09-11

### Added
- **Flow stress test:** the **Stress** button runs a flow with up to 25 concurrent virtual users (ramp-up, iterations or duration, think time, Stop). Each user keeps its own variables; live per-step p50/p90/p95/p99, errors and throughput.
- **Stress exports and baseline:** per-request CSV log, JSON run file and self-contained HTML report through the native save dialog; load a previous JSON export to see the per-step p95 and throughput change.
- **Variable context menu:** right-click any `{{var}}` in the body, URL, path params, query or headers to edit its value, copy the value or copy the reference — no selection needed.

### Fixed
- **Flow variables flagged unresolved:** a `{{var}}` extracted by another flow step no longer shows red in a step's request editor; the producer step or last run value appears in the tooltip.

Full release notes: [v0.9.9](docs/releases/v0.9.9.md).

## [0.9.8] - 2026-09-10

### Added
- **Complete investigation sessions:** Log Inspector now manages multiple sources, controlled deduplication, service waterfalls, paired payloads, request diffs, surrounding source context and grouped error fingerprints.
- **Structured search and working layouts:** typed `AND`/`OR` expressions with parentheses, numeric comparisons, ranges, null/missing checks and array paths join resizable, reorderable custom columns with per-format presets.
- **Persistent, shareable investigations:** versioned local sessions retain sources, query, layout, selection, bookmarks and notes; redacted evidence packages include timeline, payloads, original rows, provenance, filters and a Markdown summary.
- **From evidence to action:** observed calls can become editable Composer requests, Flow/mock proposals, Browser Debug links, source-mapped stack frames and OpenAPI payload validation.
- **Live and very large logs:** local/container tails feed the same correlation session, while a disk-backed index provides cancellable, paginated access to datasets larger than available RAM.

### Fixed
- **Log drop ownership:** dropping a supported `.log` inside Log Inspector no longer also reaches the global collection importer, eliminating the false “Unsupported file” notification and duplicate native handling.

### Changed
- **Integrated investigation navigation:** Composer, request history, proxy traffic, Browser Debug and Log Inspector share correlation handoffs and preserve the relevant tab state.
- **Documentation and backlog:** the Log Inspector guide, feature catalog and implementation checklist now describe the completed P1/P2 workflow and large-file path.

Full release notes: [v0.9.8](docs/releases/v0.9.8.md).

## [0.9.7] - 2026-09-09

### Added
- **Log Inspector reliability pass:** request analysis now accepts trace-only chains, separates final success from intermediate timeout/retry evidence, marks observed-window durations with `~`, reads request/response bodies from `attributes.http.*`, and keeps source provenance through JSON/JSONL export.

### Changed
- **Multi-file source handling:** homonymous files are labelled distinctly (`app.log #1`, `app.log #2`), `source:` and `sourceName:` filters both work, and large merged batches no longer use a massive spread push.
- **Log Inspector internals split up:** `LogInspectorPanel.tsx` now delegates import, toolbar, status bars and preferences to focused files.
- **CI Linux packaging:** GitHub Actions removes preinstalled Google apt sources before installing Wails native dependencies, avoiding external `Hash Sum mismatch` failures.

Full release notes: [v0.9.7](docs/releases/v0.9.7.md).

## [0.9.6] - 2026-09-09

### Note
- Superseded by `v0.9.7` after the tag workflow hit the same external Ubuntu apt mirror failure before release publication.

### Added
- **Log Inspector reliability pass:** request analysis now accepts trace-only chains, separates final success from intermediate timeout/retry evidence, marks observed-window durations with `~`, reads request/response bodies from `attributes.http.*`, and keeps source provenance through JSON/JSONL export.

### Changed
- **Multi-file source handling:** homonymous files are labelled distinctly (`app.log #1`, `app.log #2`), `source:` and `sourceName:` filters both work, and large merged batches no longer use a massive spread push.
- **Log Inspector internals split up:** `LogInspectorPanel.tsx` now delegates import, toolbar, status bars and preferences to focused files.
- **CI Linux packaging:** GitHub Actions removes the preinstalled Google Chrome apt source before installing Wails native dependencies, avoiding external `Hash Sum mismatch` failures.

Full release notes: [v0.9.6](docs/releases/v0.9.6.md).

## [0.9.5] - 2026-09-09

### Note
- Superseded by `v0.9.6` after the tag workflow hit an external Ubuntu apt mirror failure before release publication.

### Added
- **Log Inspector reliability pass:** request analysis now accepts trace-only chains, separates final success from intermediate timeout/retry evidence, marks observed-window durations with `~`, reads request/response bodies from `attributes.http.*`, and keeps source provenance through JSON/JSONL export.

### Changed
- **Multi-file source handling:** homonymous files are labelled distinctly (`app.log #1`, `app.log #2`), `source:` and `sourceName:` filters both work, and large merged batches no longer use a massive spread push.
- **Log Inspector internals split up:** `LogInspectorPanel.tsx` had grown to 866 lines, past the repo's 800-line limit. The import pipeline moved to a `useLogImport` hook, the toolbar and its popovers to `LogInspectorToolbar.tsx`, the progress/error/summary bars to `StatusBars.tsx`, the shared toolbar primitives to `toolbarControls.tsx`, and the persisted preferences to `prefs.ts`. The panel is now 383 lines and no file in the feature is above 460.
- **Small accessibility additions:** the import progress bar reports `role="progressbar"` with its value, and the search input, retention selector and add-field inputs carry explicit labels.

Full release notes: [v0.9.5](docs/releases/v0.9.5.md).

## [0.9.4] - 2026-09-09

### Added
- **Multi-file investigations:** Open and drag-and-drop accept several log files in one import. Each file is parsed independently, then all events share one timeline and can be filtered or correlated by `correlation_id`, trace ID or request ID across microservices.
- **Request and response payload view:** structured request and response bodies inside `attributes` are retained and shown as two navigable JSON trees in the event detail panel.
- **Source-aware search:** combined imports identify the source file on every event and support queries such as `source:wallet.log`.

### Changed
- **Only useful columns are shown:** columns with no values in the current dataset, including Pod / Container, disappear from the event table and column chooser instead of displaying placeholder dashes. Source file is enabled automatically for multi-file imports.

### Fixed
- **Nested attributes are preserved:** promoting a recognized nested field no longer removes its sibling fields from the payload, so request bodies, response bodies and application attributes remain available for inspection and filtering.

Full release notes: [v0.9.4](docs/releases/v0.9.4.md).

## [0.9.3] - 2026-09-09

### Added
- **Request-level log analysis:** Log Inspector groups JSONL events by `correlation_id`, falling back to `request_id`, and presents each end-to-end request with operation, route, HTTP status, duration, service and downstream clients.
- **Deterministic diagnostics:** requests are classified as success, client error, server error, timeout or retry. `context deadline exceeded` with a latency around 10 seconds produces a concrete client-timeout action, while validation failures such as a missing DEAN are identified as client errors.
- **Enterprise structured-log context:** the detail panel promotes slog/zap/logback fields for layer, operation, client, operation status, latency, error, HTTP, outcome, service version, environment and source location.
- **Sensitive-data findings:** clear-text fiscal codes, IBANs, DEAN identifiers, PANs, phone numbers and secrets are reported by field path and covered by the built-in masking action.

### Fixed
- **Latest import wins:** overlapping file reads, clipboard reads and parses can no longer overwrite the latest input. Clear discards late results, explicit Cancel keeps the partial result, and unmount cancels background work.
- **Large-import rendering:** progressive snapshots are throttled and request analysis waits for parsing to finish, avoiding repeated full analysis while a large file streams in.
- **Complete structured export:** JSON and JSONL exports retain the original parsed payload, source line count and mixed-log prefix.
- **Large correlation chains:** duration calculation no longer spreads every timestamp into a function call, avoiding stack overflow on very large requests.

Full release notes: [v0.9.3](docs/releases/v0.9.3.md).

## [0.9.2] - 2026-09-09

### Added
- **Automatic field discovery:** loading a JSON log now detects every key it contains, nested ones included, with coverage, inferred types and most frequent values. The sidebar lists them; clicking a field shows its values, clicking a value filters by it. High-cardinality fields are marked `id`. A custom application format is searchable with no configuration.
- **Remembered log shapes:** the top-level keys form a signature and the union of every path ever seen for that shape is stored locally under `adomnia.loginspector.schemas` (last 20). Later imports are matched by resemblance rather than an exact key set, and paths known from earlier imports but absent now are still offered.
- **Search any payload key:** a query field that is not one of the modelled fields is now resolved canonically against the event payload, so `merchantId:M-4471` and `http.status:502` work without the field being modelled. The index is built lazily per event and cached.
- **Regular expressions and alternatives:** `/timed ?out/` as a bare term or `pod:/^pay-\d$/` as a field value, always case-insensitive, spaces allowed, degrading to a literal search when malformed; `level:warn|error` for alternatives.
- **Unwrap toggle in the JSON tab:** turns every JSON escaped inside a string into a real subtree — expandable, searchable and pretty-printed. On by default.

### Changed
- **Field aliases are matched canonically:** case, `-` and `_` are ignored, so `correlationId`, `correlation_id`, `correlation-id` and `CORRELATION_ID` resolve to the same field. The alias set now covers ECS, OpenTelemetry, Serilog CLEF, Python `logging`, log4j2, Monolog, GELF, Datadog, Spring MDC, OpenShift `project`/`nodeName` and gateway headers including `X-Correlation-Id`, `X-Request-Id`, `X-B3-TraceId` and `X-Idempotency-Key`.
- **Nested JSON decoding is recursive** and covers more carrier fields (`result`, `error`, `exception`, `detail`, `context`, `params`, `attributes`), capped at six levels.
- **Log Inspector empty state rebuilt full width:** left-aligned header with a `local only` marker, drop zone and editor side by side at equal height, five samples on one row, shortcuts on a single bottom bar. The duplicate clipboard button and the disabled `oc logs` placeholder were removed; the `ctrl v` hint moved next to Analyze.

Full release notes: [v0.9.2](docs/releases/v0.9.2.md).

## [0.9.1] - 2026-09-09

### Changed
- **Log Inspector is a first-class destination:** Power Tools now presents exactly `JSON Studio → Log Inspector → Tool Launcher`. Opening Log Inspector goes directly to its dedicated full-size workspace.
- **Cleaner Tool Launcher:** Log Inspector is no longer duplicated among the launcher utilities, and the command palette opens the standalone destination directly.
- **Release documentation:** the Log Inspector guide is now written as public release notes covering supported sources, parsing, investigation, correlation, privacy and known limitations.

Full release notes: [v0.9.1](docs/releases/v0.9.1.md).

## [0.9.0] - 2026-09-09

### Added
- **Log Inspector:** a local-first Power Studio for JSON, JSON arrays, JSONL/NDJSON, plain and mixed OpenShift logs, CRI prefixes, ANSI output, nested JSON strings, and multiline Java or Go stack traces.
- **Fast investigation workflow:** virtual event list, field/full-text queries, visual filters, facets, time histogram, saved queries, resizable desktop panes, focused narrow layout, JSON tree, raw/message/stack/context detail views, configurable columns and hidden fields.
- **Distributed request correlation:** rebuild a request by correlation, trace or request ID, with chronological list/timeline views, inter-event deltas, services and error counts.
- **Safe local export:** copy or export filtered results as JSON, JSONL or text, with optional masking for built-in and user-configured sensitive fields.

### Changed
- **Large log handling:** parsing runs in a Web Worker with progressive batches, cancellation, configurable 50k–500k retention limits, explicit memory errors, deferred filtering and a virtualized list tested with 100,000 events.

### Fixed
- **Chronological ordering:** ascending sort now orders timestamps even when source records arrive out of order.
- **Narrow Power Tools layout:** filters open as an overlay and event details use the full available width, then close back to the event list.

Full release notes: [v0.9.0](docs/releases/v0.9.0.md).

## [0.8.3] - 2026-09-09

### Changed
- **Fluid flow workspace:** compact nodes, readable arrows, branch-preserving arrangement, free dragging with optional grid snapping, cursor-anchored zoom and keyboard fit/reset controls.
- **Adjustable panels:** inspector, timeline, Mermaid import and AI panels can close, float, move, resize, maximize and dock. Toolbar controls reopen inspector/timeline and toggle canvas focus without reopening panels during execution.
- **Release maintenance:** desktop and npm metadata are aligned to 0.8.3; includes the Go and frontend dependency refresh since v0.8.2.

### Fixed
- **REC save failure:** the local `flows` storage bucket is created automatically. Naming the recording no longer closes the dialog when the name is cleared, and duplicate saves are prevented.
- **Response-to-request data:** recordings infer exact, unambiguous JSON response values reused in later request bodies, parameters or bearer auth. Extractions and references survive save/reopen; replay preserves JSON types and escapes strings correctly.
- **Replay reliability:** transport errors reach the timeline, stop-on-failure halts linear execution, cancellation stops retries, and replay cannot record itself. Fixed nested/array extraction paths, status range assertions, terminal failure detection and Mock Commerce demo startup.
- **Saved graph preservation:** reopening a flow retains its positions and variable mappings. Existing definitions remain compatible; raw response bodies used for matching are not persisted.

Full release notes: [v0.8.3](docs/releases/v0.8.3.md).

## [0.8.2] - 2026-09-01

### Changed
- **Sidebar follows the active tab:** selecting a tab now expands the full collection/folder path of its saved request and scrolls that row into view, so a request nested several folders deep is no longer invisible in the sidebar. An active search filter is intentionally left untouched; the request is revealed again as soon as the search is cleared.
- **Active request is readable at a glance:** the selected row in the collection tree now uses an accent-tinted surface with medium weight instead of a plain surface swap, and exposes `aria-current="page"` for assistive technology.

### Security
- **Dependency refresh:** Go and frontend dependencies were updated to their current releases, clearing all open Dependabot advisories. `github.com/wailsapp/wails/v3` moved from `3.0.0-beta.7` to `3.0.0-beta.16` and `@wailsio/runtime` was bumped in lockstep, preserving the version lock the IPC layer requires. Also updated: `google.golang.org/grpc` 1.83.0 -> 1.83.2, `go.mongodb.org/mongo-driver/v2` 2.8.0 -> 2.8.1, `github.com/IBM/sarama` 1.60.1 -> 1.60.2, `github.com/rabbitmq/amqp091-go` 1.13.0 -> 1.14.0, plus transitive bumps to `golang.org/x/crypto` 0.55.0, `golang.org/x/net` 0.58.0, and `golang.org/x/text` 0.41.0. On the frontend: `lucide-react` 1.38.0, `zustand` 5.0.15, `vitest` 4.1.11, and `rollup-plugin-visualizer` 7.1.1.

## [0.8.1] - 2026-08-30

### Added
- **API Flow recording:** the REST/API Composer now has a local `Record` / `Stop` control. It records every completed Composer send in order — including HTTP failures, timeouts, and user-cancelled requests — and creates an editable, executable Flow with Start, one API Request node per captured call, and Stop.
- **Recorded-flow context:** request snapshots retain the configured method, URL template, path/query parameters, headers, body configuration, authentication references, scripts, assertions, timeout, source request id, environment, sequence, timestamp, and non-secret execution diagnostics.
- **Complete Flow authoring:** New Flow opens an empty Start→Stop canvas; API and condition nodes can be added, and the inspector uses the real Composer to edit URL, method, parameters, headers, body, auth, timeout, retry, scripts, and assertions. Response extractions and condition operators are editable inline.
- **Flow interchange:** exported Flow JSON can now be opened again from the Flow workspace; Mermaid paste/file import remains available.
- **Recorded-flow ordering:** recorded steps are numbered by sequence, retain their canvas position when saved, and can apply a left-to-right canvas order before replay.
- **Flow execution stop:** a running flow can now be stopped from the Flow toolbar; the active request is aborted through the shared execution pipeline.

### Changed
- **API Flows is core navigation:** the Flow workspace is no longer hidden when optional advanced features are disabled.
- **Flow persistence schema v4:** saved flows now carry `schemaVersion: 4`; legacy v3 and step-based flows are normalized and rewritten compatibly on load. JSON export reports the same schema version.

### Security
- **Secret-safe recorder:** direct auth credentials, sensitive headers/cookies, sensitive form values, and recognised sensitive JSON body fields are redacted before a recording is persisted. Variable templates and Vault/secret references are preserved for safe replay.

## [0.7.2] - 2026-08-09

### Changed
- **Sketch Hub preview in the README:** the public project page now shows the redesigned main Hub in its engineering-notebook skin, so the immediately discoverable API, Docs, Git, and Infrastructure workspaces are visible before download.
- **Release metadata aligned:** the Wails desktop configuration and both npm manifests now report `0.7.2`, matching the annotated `v0.7.2` release tag and preventing the About panel, development build, and package metadata from drifting apart.

### Fixed
- **Sketch active body controls:** JSON, Raw, URL Encoded, Form Data, and GraphQL could still show white labels and icons on white paper. The underlying `text-white` utilities had higher cascade precedence than the Sketch highlighter. Active radio controls now force dark ink for both label and icon while retaining the yellow marker swipe.
- **Sketch Git Sync cohesion:** commit history and staged/unstaged file lists no longer render as a stack of disconnected notebook cards. Dense Git data now flows on continuous rails with light separators, and the selected commit receives one controlled marker swipe.

## [0.8.0] - 2026-08-09

### Added
- **The hub is a notebook page:** the home screen was a stack of four collapsing rows that hid every tool behind a chevron. It is now a single readable page — a two-line headline, a search field, four index cards laid out two by two, and the last requests you sent. Nothing needs to be expanded to be seen.
- **Search from the hub:** the shortcut hint on the home screen is a real field. Clicking it opens the same command palette `Ctrl/Cmd + K` opens, so the hub no longer advertises a shortcut you cannot reach with the mouse.
- **Every tool is one click from the hub:** each card lists its tools by name — REST, SOAP, gRPC, Streaming, Browser on the first card, and so on — and each name opens that tool directly. The card's own action opens the studio it belongs to.
- **Recent notes:** the bottom of the hub shows the last three responses with method, path, status and duration, written on torn-off slips. Clicking one opens the history panel. Before you send anything the strip says so instead of showing placeholder rows.
- **Automatic AI credentials:** AI settings gained an *auto* credential mode, now the default. adOmnia uses the machine's environment key when one is set and falls back to the encrypted Vault key when it is not, instead of forcing a choice between the two. Existing Vault-only profiles migrate to this mode and keep their stored key as the fallback; Vault-only mode remains selectable.

### Changed
- **The hub is written in one hand:** in the Sketch skin the home screen now uses the skin's handwriting face throughout. It previously mixed the handwriting headline with monospaced labels, which broke the drawing halfway down the page.
- **Sketch paper details on the hub:** the red margin rule, masking tape, index cards on solid paper with punched rings and a turned-up corner, and hand-drawn section underlines. All of it is scoped to the Sketch skin — every other theme renders the same layout in its own tokens.
- **No binding rings over the navigation rail:** an earlier pass drew the notebook's spiral down the left edge of the window, which sat on top of the rail icons and made the menu hard to read. The rings now appear only on the hub's cards.

### Fixed
- **Unreadable active buttons in the Sketch skin:** selecting JSON, Raw, URL Encoded or any other radio-style toggle left white text on white paper. Those controls mark themselves with `aria-checked`, which the skin's highlighter never matched, so they kept their white label while the skin repainted the accent fill back to paper. Active controls now keep dark ink under a yellow marker swipe, icons included.
- **Missing red margin colour in the Sketch skin:** the `--sk-margin` token had been dropped while stylesheet rules still referenced it, so the margin rule rendered as nothing. It is defined again.

## [0.7.0] - 2026-08-09

### Added
- **Sketch skin:** a hand-drawn engineering-notebook appearance — ruled paper running under the whole layout, drawn borders, a highlighter swipe for active states, and a hand-drawn app mark that spins while a request is in flight. Typography is Architects Daughter for the interface and Monaspace Radon for code; the code face stays monospaced because the editor measures fixed character cells, and a proportional hand would put the caret in the wrong place.
- **Skin support in the theme system:** themes may declare `meta.skin`, which the renderer exposes as `data-skin` on the document root so a stylesheet can add surface treatment that colour tokens cannot express — paper, ruling, drawn edges. Skins also publish `--skin-font-ui` and `--skin-font-mono`, which take precedence over the UI Font setting; leaving the skin restores that setting.
- **Quick appearance switcher:** the status bar now offers dark, light, and Sketch as three explicit buttons instead of a two-state toggle, and `Ctrl+Shift+L` cycles all three. Switching between dark and light prefers the opposite theme in the same family, so changing mode no longer discards the chosen palette.
- **AI-generated request scripts:** Pre-request, Post-response, and Tests each gained a *Generate with AI* action. The prompt carries the request method, URL, active headers, and body, and attaches the collection's OpenAPI specification when the collection was imported from one. Generated code is appended rather than replacing existing work.
- **Tools as workspace tabs:** JSON Studio and API Docs can be opened in a request tab from the navigation menu's context menu, sitting alongside requests instead of replacing the whole main area. Reopening a tool focuses its existing tab rather than stacking duplicates.
- **Liquid-glass Send button:** the send action is rendered as layered glass with distinct hover, active, and disabled states, tinted from the active theme's accent. Built from `backdrop-filter` and gradients only — the SVG displacement approach does not render in WKWebView or WebKitGTK, and would have degraded on two of the three platforms.
- **Executable JavaScript plugins:** installed plugins can now load their declared entry point, run through request lifecycle hooks, surface notifications, and contribute to real request workflows within the local plugin runtime.
- **Keyboard-accessible core workflows:** interactive cards, rows, tabs, trees, graphs, annotations, and dialogs now support semantic keyboard activation, contextual actions, predictable focus trapping, and focus restoration.
- **Detached API workflows:** a request tab can leave the hub in its own native window without creating a second copy of the request. Its request, response, editor state, and active environment stay local and synchronised when the tab returns.
- **Split Request + Response pop-out:** the third layout action opens two native windows for the current request: a focused composer window and an independent response viewer. They share one live session, so sending or editing in Request immediately updates Response; closing either reunites the workflow in the main hub.
- **Detached Swagger editor:** OpenAPI authoring can now be opened in a dedicated native window, enabling API request/response work and specification editing side by side.

### Changed
- **Wails 3 desktop runtime:** the desktop shell moved from Wails 2 to Wails 3 (`v3.0.0-beta.5`). Backend bindings are now registered as Wails services and exposed through generated TypeScript in `frontend/bindings/`; the `@wailsio/runtime` package replaces the old `wailsjs/runtime` shim and is version-locked to the Go side.
- **Task-based build system:** `wails.json` is replaced by `Taskfile.yml` plus per-platform task files under `build/`. Production builds run through `wails3 task build`, and release metadata (`VERSION`, `BUILD_DATE`, `GIT_COMMIT`) is injected via environment variables.
- **Go 1.26.5 toolchain:** the minimum Go version moved from 1.25.0 to 1.26.5 across `go.mod`, both Docker build images, and all CI jobs (which resolve it from `go.mod`).
- **Linux target consolidated on GTK 3 / WebKitGTK 4.1:** Wails 3 removed WebKitGTK 4.0 support, so the dual-variant Linux release is replaced by a single `gtk3-webkitgtk-4.1` tarball built with the `gtk3` build tag. Release asset names change accordingly.
- **macOS packaging rebuilt for Wails 3:** the `.app` bundle is assembled from an explicit `Info.plist` and a generated icon set, replacing the Wails 2 templating that referenced the removed `wails.json`.
- **Themes own their accent colour:** the runtime previously discarded every theme's accent and repainted it with a fixed purple, which silently gutted accent-defined themes and left the accent fields in the advanced theme editor decorative. adOmnia's purple now lives where it belongs — in the default theme's own definition.
- **The welcome screen follows the active theme:** its palette was hardcoded — a violet wash, slate greys, fixed card accents — and ignored the design tokens, so every theme rendered the same purple page. All of its colours now resolve through the tokens.
- **Dependencies refreshed:** all Go modules updated to their latest compatible releases. `github.com/digitorus/pdf` is deliberately held at `v0.1.2` — `v0.2.0` unexports `Reader.Resolve`, which `pdfsign v0.9.0` still calls.
- **Explicit update checks:** update lookups now run only after a user action, removing automatic network requests during application startup.
- **Complete core-workflow localization:** the primary product workflows now provide consistent English and Italian copy, including dialogs, feedback, errors, and accessibility labels.
- **Modern request tabs:** tabs now use Radix UI's accessible tab primitive, retain drag/pin/close actions, respond to arrow-key navigation, and use softer rounded geometry with a clearer active focus state.

### Fixed
- **Desktop backend reported as unavailable:** fourteen modules detected the backend by probing the Wails 2 `window.go` global, which does not exist in Wails 3. Persistence, flow storage, Markdown, Git Sync, MCP, Docker Lab, browser debugging, the folder picker, and the collection filesystem all reported the backend as missing or quietly fell back to browser storage. Detection now uses the Wails 3 runtime marker, and calls go through the generated bindings.
- **Wrong version number in builds:** the frontend read its version from `wails.json`, removed during the Wails 3 migration, and silently fell back to `1.0.0`. It now reads `build/config.yml` and fails the build when the version is missing, rather than shipping a build labelled with the wrong number.
- **File drag and drop:** the Wails 2 drop configuration was lost in the migration while the renderer still listened for the removed `runtime.OnFileDrop` callback, so dropped files were never read. The window now enables file drop and the renderer listens for the Wails 3 event.
- **UI Font setting had no visible effect:** activating any theme overwrote the monospace font variable, reverting the chosen font across the monospace interface — which is most of the application.
- **Duplicated themes in the theme editor:** built-in themes appeared twice, once under *Built-in* and again under *Custom*, because the custom list rendered the full deduplicated catalogue instead of subtracting the built-ins.
- **Default theme accent:** the default dark theme defined a cyan accent that was hidden by the runtime's fixed purple. It now carries adOmnia purple in its own definition, matching the CSS defaults.
- **Incomplete built-in themes:** all six core themes were missing the required `surface-4` and `border-3` tokens, leaving those surfaces at whatever the previously active theme had set. A test now validates every built-in theme against the schema and checks the Sketch palette against WCAG AA.
- **Menus unreadable in the Sketch skin:** floating surfaces inherited the transparency that lets ruled paper show through the layout, leaving menus, popovers, and dialogs see-through. They now keep a solid surface with a drawn edge and shadow.

### Security
- **Vault-backed persisted credentials:** database and broker connection profiles now persist Vault references instead of plaintext secrets, preserve existing profiles during migration, and redact sensitive values from stored or displayed data.

## [0.6.10] - 2026-08-06

### Fixed
- **Environment variables in JSON requests:** extracting a selected JSON value now preserves its type when the request is sent. Numbers, booleans, and `null` remain unquoted; strings retain valid JSON quotes even when the whole quoted value was selected. The editor also recognises `{{VARIABLE}}` placeholders as valid JSON values while editing, without hiding genuine syntax errors.

## [0.6.9] - 2026-08-06

### Added
- **Extract JSON values into environment variables:** select a value in a JSON editor, right-click, and choose the adOmnia context-menu action to store it in the active environment and replace it with `{{VARIABLE_NAME}}`. Variable names are inferred from the enclosing JSON property and stay unique; a local Development environment is created only when needed.
- **Contextual header-value presets:** focusing a request header value now offers compatible choices for the selected header. Content-Type and Accept include common API media types such as JSON, XML, form data, multipart, Server-Sent Events, NDJSON, JSON:API, GraphQL, SOAP, YAML, CBOR, MessagePack, PDF, and binary payloads.
- **Expanded header preset catalog:** the Headers panel now groups and filters practical presets for content and encoding, authentication/API keys, cache and conditional requests, browser/CORS/proxy work, tracing, webhooks, GraphQL/SOAP, and PSD2/Berlin Group.
- **Request/Response layout switcher:** choose side-by-side panels or stack Request above Response. Both layout and independently resized panel dimensions are saved locally.
- **JavaScript script editor:** Pre-request, Post-response, and Tests now use a local Monaco editor with JavaScript syntax colors, line numbers, bracket matching, completion, and inline syntax errors with line and column details. The dynamic `pm.*` API does not produce false validation errors.
- **Interactive request-body JSON Graph:** nested nodes are joined by clear, colored arrowed connections. Matching `{ n }` references, destination nodes, and arrows share a depth color, and values can be edited inline directly from the graph.

### Changed
- **Coherent request workspace:** the request editor now has a matching `Request` header alongside `Response`, with the layout controls placed directly where they are needed.
- **Clearer empty response state:** the response pane now says "Ready for the response." while retaining the Ctrl+Enter send shortcut.

- **Readable request notes:** the Notes description editor now opens at a practical multi-line height and remains vertically resizable.
- **Monaco 0.56 compatibility:** OpenAPI and script editors now load all local editor workers through the current public Monaco entry points; the script editor is loaded only when its tab is opened.
- **Dependency maintenance:** upgraded `github.com/gabriel-vasile/mimetype` to 1.4.15, `github.com/gaissmai/bart` to 0.29.0, `github.com/rabbitmq/amqp091-go` to 1.13.0, and `monaco-editor` to 0.56.0.
- **Codebase cleanup:** removed obsolete assertion UI and unused client, demo, storage, mock, proxy, and binding paths so the shipped code follows the active product surface.

## [0.6.7] - 2026-07-31

### Fixed
- **Path template preservation:** changing only query parameters or a fragment in the resolved top request bar no longer replaces a `{pathParam}` template with its current literal value.
- **OpenAPI component schemas:** Contract validation now resolves local `$ref` component schemas, so Mock Server and response checks validate the common `#/components/schemas/...` shape correctly.
- **Mock collection isolation:** endpoints imported from another collection are no longer checked against the selected collection's OpenAPI contract.
- **MCP hydration race:** a slow local-storage read cannot overwrite a configuration edited while the MCP Control Room is opening.
- **Dependency security:** upgraded transitive `fast-uri` and `dompurify` versions; `npm audit --omit=dev` now reports zero vulnerabilities.

## [0.6.6] - 2026-07-31

### Added
- **Mock Server contract checks:** the Control Room now validates every active mock response against the selected collection's OpenAPI specification before consumers hit it. It reports undocumented status codes, Content-Type and required-header mismatches, and JSON-schema failures locally and inline.

### Changed
- **Single request URL synchronizer:** the composer and the top request bar now use the same URL update path. Editing a URL keeps query rows and path-parameter keys together, including parameter renames.
- **MCP desktop persistence:** saved MCP server configurations now hydrate from adOmnia's local bbolt storage. Existing browser-only configurations are copied forward automatically and remain available during the migration.
- **Release metadata alignment:** the application and frontend package now share version `0.6.6`.

### Fixed
- **Live path-parameter regression coverage:** URL templates, inline defaults, renamed placeholders, query rows, and rendered path values are covered by automated tests.
- **Path-param helper copy:** the Params panel hint no longer renders a broken text-encoding sequence.

## [0.6.5] - 2026-07-31

### Fixed
- **Live path parameters:** `{id:value}` is resolved as path key `id` with value `value`, and changing a Path Params value updates the visible request URL immediately.

## [0.6.0] - 2026-07-22

### Added
- **Swagger Editor workspace redesign:** the section now opens straight into a live editor/preview split (no landing card), powered by the Monaco editor with offline workers — syntax highlighting, folding, find/replace, format, cursor position, and inline error markers on the offending line.
- **Schema-aware OpenAPI IntelliSense:** completion and hover for YAML (`monaco-yaml`) and JSON (native) against the OpenAPI 3.0 meta-schema, plus `$ref` completion of the document's own component names.
- **Swagger preview parity (dark):** rendered markdown in descriptions with external links, an OpenAPI version badge (e.g. `OAS 3.2`), per-tag "Find out more" external-docs links, a switchable media-type dropdown for request/response bodies, JSON example syntax highlighting, and endpoint search/filter — all on the adOmnia design system.
- **Mock this tab in context:** opens the Mock Server on the Endpoints view with the chosen request selected and a focused request scope, applied live without changing the port or restarting.
- **Mock Server Control Room:** Overview / Endpoints / Traffic / Contract views, an endpoint explorer with inspect/edit, manual endpoint creation, and explicit (no longer automatic) collection import that preserves the source collection.
- **Mock traffic diagnostics:** each request shows the mock's decision (selected endpoint, chosen response, or error reason), rows link to the endpoint involved, and Clear now empties the backend log.
- **Live mock runtime updates:** a runtime configuration endpoint atomically swaps mock endpoints while the server runs (port stays fixed).
- **AI system-environment credentials:** a "Use system environment credentials" mode in Settings > AI Engine that bypasses the Vault entirely and reads the key only from the machine environment (`OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY`/`GOOGLE_API_KEY`, `HUGGINGFACE_API_KEY`/`HF_TOKEN`, `OPENAI_COMPATIBLE_API_KEY`, and the `ADOMNIA_AI_API_KEY` fallback).

### Changed
- **OpenAPI 3.2 QUERY:** the QUERY method is parsed and rendered as a first-class operation in the Swagger preview.
- Optional provenance metadata (`sourceCollectionId`, `sourceRequestId`) is stored on saved mock endpoints; existing configurations remain valid.

## [0.5.9] - 2026-07-19

### Added
- **Swagger Try it out to API Core:** API Docs operations now open directly in API Core collections for immediate request testing from the Swagger-style preview.
- **Pinned tab protection:** pinned request tabs are compact and cannot be closed by single close, close-left/right, close-all, or request deletion tab cleanup.
- **Modern desktop UI polish:** command palette/drop overlays, tab save feedback, resize handles, response diff flashes, network mini-timeline, and compact Raycast-style toasts now share a cohesive interaction layer.

## [0.5.8] - 2026-07-19

### Changed
- **Swagger Editor preview fidelity:** API Docs now renders operations closer to Swagger UI, with light preview styling, method-colored endpoint cards, visible parameters/request body/response sections, generated JSON examples from schemas, and a response table layout.

### Fixed
- **OpenAPI YAML fallback validation:** lenient YAML parsing now rejects structurally broken documents instead of silently treating them as valid specs.

## [0.5.7] - 2026-07-18

### Changed
- **Swagger Editor in API Core:** API Docs is now a Swagger Editor-style workspace with YAML/JSON editing, live preview, a split editor/preview layout, preview-only mode, adjustable pane width, and quick conversion between OpenAPI/Swagger specs and API Core collections.

## [0.5.6] - 2026-07-18

### Added
- **HTTP QUERY method support:** adOmnia now supports the new HTTP `QUERY` method standardized by RFC 10008. `QUERY` sits between `GET` and `POST`: it allows a complex read-only search to be sent in the request body while preserving safe and idempotent semantics.
- **QUERY across the API workspace:** `QUERY` is available in the request composer, top request bar, tab labels, collection tree, request import/export, API Docs parsing, HAR/browser debug views, load testing, Net Tools CORS checks, Mock Server endpoints, and generated client snippets.
- **QUERY-aware code generation:** generated examples now use generic request APIs where a language or library has no native `query()` helper, including Python `requests.request("QUERY", ...)`, C# `new HttpMethod("QUERY")`, Java OkHttp `builder.method("QUERY", body)`, Ruby `Net::HTTPGenericRequest`, and Rust `reqwest::Method::from_bytes`.
- **Mock Server QUERY examples:** mock presets and tab-to-mock actions can create `QUERY` endpoints with JSON search responses, and mock CORS headers advertise `QUERY`.

### Changed
- **Lean default product surface:** adOmnia now starts lighter around API Core, Protocols, Document Studio, and Power Tools, while heavier areas such as Browser Debug, Database Studio, and Git Sync are treated as advanced features.
- **API Core placement:** Mock Server and Proxy Interceptor now live under API Core so API authoring, mocking, and interception stay close together.
- **JSON Studio placement:** JSON Studio is promoted ahead of Notes/Markdown so JSON payload work is immediately available from the primary workspace.
- **URL input cleanup:** pasted API URLs are normalized by trimming surrounding spaces and removing line breaks/tabs that would otherwise produce malformed requests.

### Fixed
- **Release test fixture restored:** the collection contract freeze fixture is present again so backend collection filesystem tests can run during release checks.

### QUERY Usage Notes
Use `GET` when the request is simple and naturally fits in the URL:

```http
GET /transactions?status=COMPLETED&from=2026-01-01&limit=100
```

Use `QUERY` when the search is read-only but too complex for a query string:

```http
QUERY /transactions
Content-Type: application/json

{
  "statuses": ["COMPLETED", "PENDING"],
  "dateRange": {
    "from": "2026-01-01",
    "to": "2026-06-30"
  },
  "accountIds": ["ACC-100", "ACC-200", "ACC-300"],
  "sort": [
    {
      "field": "bookingDate",
      "direction": "DESC"
    }
  ]
}
```

`QUERY` is useful for advanced transaction searches, account movement filters, dynamic reporting, search engines, complex catalog filters, long identifier lists, nested `AND`/`OR` conditions, aggregations, grouping, SQL-like queries, or proprietary read-only DSLs.

Continue using `GET` for simple reads such as:

```http
GET /transactions/123
GET /transactions?status=PENDING&page=0&size=20
GET /accounts/456/balance
```

Do not use `QUERY` for commands or mutations:

```http
POST /payments
POST /transfers
POST /accounts/123/block
```

Rule of thumb: simple filter and reasonable URL -> `GET`; complex read-only search with body -> `QUERY`; creation or data mutation -> `POST`, `PUT`, or `PATCH`.

| Aspect | GET | QUERY |
| --- | --- | --- |
| Search data | URL/query string | Request body |
| Body semantics | Not defined | Expected and meaningful |
| Modifies data | No | No |
| Idempotent | Yes | Yes |
| Automatic retry | Safe | Safe |
| Bookmark/share URL | Yes | Not directly |
| Cache | Simple and widespread | Possible, but the cache key must include body and request metadata |

For `QUERY`, the body and its `Content-Type` formally define the search. Servers should reject requests with missing or inconsistent `Content-Type`. `QUERY` responses are formally cacheable, but caches must consider the request body and metadata, so support is more complex than for `GET`.

## [0.5.5] - 2026-07-17

### Added
- **Standalone JSON Studio:** the left rail now exposes a dedicated JSON workspace with Raw as the first/default view, formatted tree inspection, graph view, fullscreen mode, file/drop loading, search, copy, clear, minify, and persisted local session state.
- **Two-pane JSON comparison:** JSON Studio can open a second JSON document on the right, keep both panes fullscreen side by side, sort object keys A-Z, and show path-level differences.
- **Lossless JSON utilities:** JSON formatting, sorting, minifying, and diffing preserve long numeric tokens without rounding or rewriting their original spelling.
- **Feature Surface settings:** Settings now includes switches for advanced features, lab features, Plugins, and Daily Scenarios so the product surface can stay cleaner by default.

### Changed
- **Cleaner product taxonomy:** the rail is now driven by a central feature registry and grouped around API, Protocols, Infrastructure, Browser Debug, Local Data, Tools, Docs, and Workspace.
- **Command palette alignment:** the command palette now uses the same feature registry and respects advanced/lab visibility settings.
- **Focused Welcome hub:** the first screen now emphasizes API-first workflows and payload/document work instead of presenting every module with equal weight.
- **Document Studio cleanup:** advanced document tools can be hidden behind feature flags instead of crowding the primary rail.
- **Net Tools consolidation:** Net Tools now route through Browser Debug, keeping network inspection in one coherent workspace.
- **Power Tools split:** Base64, Hash, JWT, Password, and UUID utilities were moved into focused tool components with a shared utility registry.

### Removed
- **Duplicate legacy JSON Tools panel:** JSON workflows now live in the dedicated JSON Studio instead of the old Utils-embedded panel.
- **Public legacy rail aliases:** `jsontools`, `utils`, `nettools`, and `kafka` were removed from the active rail type surface; startup normalization still maps old saved values to the new destinations.

### Fixed
- **Browser-safe Wails fallbacks:** local preview can render the new frontend routes without crashing on missing desktop bindings.
- **Rail visibility regressions:** advanced/lab filtering is now applied consistently to the rail and command palette.

### Fixed
- **Reliable gRPC Studio execution:** load tests now classify the actual gRPC status instead of treating every HTTP 200 as success, and they carry metadata, TLS, custom CA, mTLS certificates, and request timeout settings into every invocation.
- **Honest descriptor and connection state:** imported proto/protoset descriptors remain available for offline request authoring without pretending a live server connection; changing endpoint, TLS, certificates, or profile invalidates the previous connection state.
- **Reproducible gRPC history:** call history now preserves and restores metadata, TLS/mTLS paths, and timeout settings for accurate reruns.
- **Safe request defaults:** new gRPC sessions no longer send demonstration authorization metadata automatically.

### Added
- **Live cancellable gRPC streaming:** server and bidirectional stream messages are delivered incrementally through the local sidecar, with an in-place Cancel action, configurable timeout, response headers, and trailers.

## [0.5.1] - 2026-06-27

### Added
- **Versionable collection folders:** collections can now be exported as deterministic, diff-friendly folders with stable metadata, folder/request JSON files, Windows-safe names, and a sync manifest. The importer reconstructs the collection tree from disk and round-trips the exported structure deterministically.
- **Collection folder workflow in Git Sync:** the Git Sync panel includes a `Collection Folder` section for exporting the selected collection, importing a folder-backed collection, and checking drift between the in-app collection and the folder projection.
- **Headless collection runner foundation:** the desktop executable now supports `adomnia run <collection-folder>` without opening the Wails UI. The runner imports folder-backed collections, executes supported HTTP requests through the Go transport, supports CLI/JSON reports, `--out`, `--bail`, `--env`, and `--env-var KEY=VALUE`.
- **CI-ready runner output:** the headless runner now supports `--folder` for focused folder runs and `--reporter junit` for pipeline-readable XML reports.
- **Shared request execution contract:** GUI and headless execution now share a stable request-resolution layer for variables, path params, query/header/body resolution, simple auth, and assertion evaluation.
- **OpenAPI governance lint engine:** added the local `internal/oaslint` engine with built-in rules for operation IDs, descriptions, response coverage, JSON response schemas, tags, security requirements, path naming, duplicate operation IDs, local ruleset overrides, and structured JSON/text reporting.
- **CI-ready OpenAPI lint CLI:** the desktop executable now supports `adomnia lint <openapi.json|openapi.yaml|collection-folder>` with `--ruleset`, `--reporter text|json`, `--out`, and `--fail-on-warn`, returning non-zero exit codes for blocking governance errors.
- **Collection and folder inheritance foundation:** folder-backed collections can now carry shared auth, headers, variables, and scripts, with a single resolver applying top-down inheritance to headless runner requests. Collection bearer auth, folder headers, request overrides, and disabled inherited headers are covered by backend tests.
- **Git-safe environment workflow:** the headless runner loads a collection-local `.env` with deterministic precedence below named environments and CLI overrides. The environment editor can mark an environment private; private environments stay in local bbolt storage and are excluded from collection-folder and workspace-file exports. Public secret variables are exported as empty placeholders, and stale environment files are removed when an environment becomes private.
- **OpenAPI governance in API Docs:** API Docs now includes an integrated Governance view powered by the same local lint engine as the CLI, with severity badges, searchable/filterable findings, local ruleset overrides, and navigation from a violation to its documented operation.
- **Advanced headless runtime parity:** `adomnia run` now supports non-interactive OAuth2 grants, AWS Signature v4, explicit Vault values from CI environment variables, a run-scoped cookie jar, multipart fields/file uploads, sandboxed pre/post/test scripts, and OpenAPI response-contract validation.
- **Single-request collection export:** Git Sync can update only the active request in an existing collection-folder projection, preserving its path and sequence so a request edit produces a one-file Git diff.

### Changed
- **Request sending now records a resolved request contract before transport:** the existing GUI send path still calls the same backend transport, but the resolved request shape is now explicit and covered by tests.

### Notes
- Interactive OAuth authorization-code/PKCE remains a desktop browser flow. Headless automation uses client credentials, password, or refresh-token grants, and injects Vault-backed values through explicit process environment variables without exposing ciphertext or plaintext in reports.

## [0.4.8] - 2026-06-25

### Added
- **Save a response value as an environment variable:** right-click any value in the response Body (or a Headers value) and choose *Save as environment variable…* — pick the name (the JSON key is suggested automatically) and the target environment. Perfect for capturing a token from a getToken-style response straight into `{{access_token}}`. A *Copy value* action is included in the same menu.

### Changed
- **System titlebar is now the real default:** existing installs that still carried the legacy in-app titlebar are migrated to the native system titlebar on launch (explicit choices are preserved). New installs already defaulted to it.

### Fixed
- **Welcome hub search hint readability:** the "Press Ctrl/Cmd + F to search any feature" badge was nearly invisible on the light theme — it now uses theme-aware contrast.
- **PSD2 / Berlin Group header presets visibility:** the quick-add presets area is taller so the Berlin Group section is no longer hidden below the Common headers.

## [0.4.7] - 2026-06-25

### Added
- **PSD2 / Berlin Group header presets:** the request Headers tab now offers the NextGenPSD2 (XS2A) standard headers — `Consent-ID`, `PSU-ID`, `PSU-IP-Address`, `TPP-Redirect-URI`, `Digest`, `Signature`, `TPP-Signature-Certificate`, `Aspsp-Sca-Approach`, and more — as one-click chips, grouped separately from the common headers.

### Changed
- **Environments & Hosts moved into the sidebar (more vertical room):** the Env and Hosts switchers no longer sit in a strip above the request — they live in the left sidebar under the Workspace selector, right above Collections. Switching, adding, renaming, and editing environments/hosts all happen from there. The request method + URL bar now sits higher, giving the Body/Response area more space.
- **Workspace name in the panel header:** the API Workspace header shows the active workspace name (live — rename it in the sidebar and the header updates) instead of a static "API Workspace" label.
- **Clearer header presets and labels:** preset chips that share a value (e.g. `application/json` for both Accept and Content-Type) now show the full `Header: value` so they are no longer ambiguous duplicates, and the Headers tab columns read **Header name / Header value** for consistency with the Cookies tab.

### Added
- **GitHub host integration (Pull Requests):** connect with a Personal Access Token, list open pull requests for the origin repository, and open a PR from the current branch — without leaving adOmnia. Available in the Git "Actions" tab.
- **Multi-host Git collaboration accounts:** save multiple GitHub, GitLab, Bitbucket, and Azure DevOps identities, auto-select them from the repository remote, and protect access tokens with local Vault references. Self-hosted API base URLs are supported.
- **AI pull request drafts:** generate a reviewable PR title and Markdown description from the actual base-to-branch diff using the AI provider configured in adOmnia.
- **Repository terminal:** run shell and Git commands with the active repository as CWD, inspect output and exit status, and refresh the Git graph/status immediately after every command.

### Changed
- **Request editor hierarchy:** primary request sections now use full active tabs, body examples use selectable tab-cards with rename/duplicate/delete actions, and payload formats use a distinct segmented control with clearer labels and keyboard focus states.

## [0.4.6] - 2026-06-25

### Added
- **Cancel in-flight requests:** while a request is running the **Send** button turns into a red **Cancel** button, so a slow or hung request can be aborted immediately. Cancellation is wired end-to-end — the Go backend registers each request by id and aborts the underlying connection (both the native HTTP path and the browser-fetch upload path). Cancelled requests report a clean `CANCELED` status instead of a misleading error.
- **Close All tabs:** new **Close All** action in the tab context menu, alongside Close / Close to the Right / Close to the Left. Honors the unsaved-changes confirmation dialog.
- **Create an environment straight from the URL bar:** right-clicking an `{{variable}}` token in the URL when no environment exists now creates one on the spot and opens the inline value editor, so the variable can be given a value without leaving the request.

### Changed
- **Collapsible API Tools bar (cleaner, more minimal layout):** the API Tools row (Follow redirects, Load test, Timeout, URL Encode, Query String, Import cURL, HTTP Status) is now hidden by default and toggled with a small control next to **Send**. Collapsing it gives the Body/Response area more vertical room; the open/closed state is remembered between sessions.

### Removed
- **Settings → Features section:** removed the non-functional "Plugins (experimental)" and "Daily Scenarios (experimental)" toggles and their navigation entry.

### Notes
- adOmnia has request timeouts: a per-request **Timeout (ms)** field (`0` = no timeout) plus a global default in **Settings → Requests**. Requests exceeding the timeout fail with a `TIMEOUT` status — the same model used by Postman/Bruno.

## [0.4.0] - 2026-06-20

### Added
- **Git client overhaul — professional, single-repo workflow now substantially complete (34/40 GitKraken-class features):**
  - Granular staging: separate Staged/Unstaged sections, per-file and per-hunk/per-line stage/unstage, and partial commits (`CommitPaths`).
  - Full branch management: checkout of local and remote (tracking) branches, delete local/remote, and set-upstream.
  - Complete stash workflow: apply/show/drop per stash entry plus stash of selected files only.
  - Three-way conflict editor: Base/Ours/Theirs side by side with an editable merged result, saved and staged in-app.
  - Generic undo via reflog: restore to an earlier recovery point (soft/mixed/hard) beyond the last commit.
  - Visual blame and file history: per-line gutter and a navigable per-revision diff timeline.
  - AI assistance on staged changes, working changes, and branch level (commit message generation, explanation, risk scan).
  - Named Git profiles with per-host auto-switch, plus persistent repo/branch pins.
  - Advanced repository support: worktrees, submodules, and sparse checkout with UI.
  - Virtualized/lazy commit graph and extended drag & drop (branch→branch, commit→branch, file→stage).
  - Azure DevOps deep-links (commit/compare) for HTTPS, SSH `v3`, and Visual Studio hosts.
- Advanced HTTP load-test workflows in the Composer drawer: named scenarios, persisted results, baseline comparisons, and Markdown/HTML reports.
- gRPC load testing directly from gRPC Studio.
- Full bbolt snapshot export/restore and legacy localStorage migration controls in Storage Explorer.
- Active-session administration for WebSocket and SSE clients, plus configurable Proxy breakpoint patterns.
- Backend-powered RFC 6902 JSON patches and X.509 certificate inspection in Power Tools.

### Fixed
- `Push`/`Pull` no longer fall back to a hardcoded `main`/`master` when no branch is passed: the checked-out branch is resolved via `symbolic-ref`, with an explicit error on detached HEAD.
- `git status --porcelain` parsing no longer corrupts the first entry (column-0 space is preserved).

### Removed
- Orphaned Scheduler frontend bindings and the misleading RabbitMQ exchange-info endpoint, which only performed a connection check.

## [0.2.2] - 2026-06-14

### Added
- **PDF Editor** panel: view, annotate (free text, highlight, shapes, ink), fill
  AcroForm fields, place a visible signature, and export a flattened PDF. Projects
  are re-editable and persisted locally (bbolt). Open via drag-drop, file picker, or
  the "Open in PDF Editor" action on `application/pdf` API responses.
- **Cryptographic PDF signing** with `digitorus/pdfsign` (real ByteRange/CMS
  signatures), including signature verification from the toolbar.
- **Enterprise signing tier:**
  - Import **PKCS#12 (`.p12`/`.pfx`) and JKS** keystores directly in the signing
    dialog (pure-Go, no `keytool`/`openssl`); the private key is extracted in the
    backend and never reaches the frontend.
  - **Inspect certificate** before signing — shows subject, issuer, validity, and
    chain length without exposing the private key.
  - **RFC 3161 timestamping** via a configurable TSA URL (optional basic auth; URL
    can be remembered, credentials never stored).
  - **Long-term validation (LTV)** — embeds the certificate chain plus OCSP/CRL
    revocation data into the document DSS.
- Read-only **API Docs / Swagger viewer** (OpenAPI 3 and Swagger 2.0).
- GitHub Actions desktop artifact pipeline for Windows, Linux, and macOS.
- Layered hub layout for the main desktop workspace.
- Runtime support for request scripts and test/post-response execution.

### Changed
- Improved Markdown layout and Git diff workflow.
- README download instructions now point users to GitHub Releases and Actions artifacts.

### Fixed
- OpenAPI import now also accepts PDF-sourced specs.
- Linux Docker artifact export no longer creates a container from a scratch image.

### Out of scope
- PKCS#11 / HSM / smart-card signing (requires native OS drivers; conflicts with the
  single portable executable) and PAdES B-LTA archive-timestamp refresh.

## [0.1.0] - unreleased

Initial public packaging target.

### Included
- Wails 2 desktop shell with Go backend and React/TypeScript frontend.
- API workspace, environments, scripts, assertions, response viewer, and import tooling.
- SOAP, gRPC, WebSocket/SSE, brokers, mock server, proxy, browser debugging, database tools, vault, and utilities.

## Go Studio reference audit — 2026-10-11

Removed obsolete duplicate graph/impact/runtime AI/drift/AI debugging roadmap entries after code/test verification. Added repeatable offline backend open/search benchmarks for 10/100/1000 files; recovery kill/snapshot tests rerun. Native acceptance and real-world performance gates remain open; see docs/GO-STUDIO-ACCEPTANCE-2026-10-11.md.
