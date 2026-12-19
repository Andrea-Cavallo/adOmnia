<p align="center">
  <a href="https://github.com/sponsors/Andrea-Cavallo"><img alt="Sponsor Andrea-Cavallo" src="https://img.shields.io/static/v1?label=Sponsor&message=%E2%9D%A4&logo=GitHub&color=%23fe8e86"></a>
</p>

<p align="center">
  <img src="assets/images/banner.png" alt="adOmnia" width="100%">
</p>

<p align="center">
  <strong>A local-first desktop IDE to run, test and debug the code your AI agent writes.</strong><br>
  Routes, API client, debugger, database and brokers in one window. No account, no cloud, no telemetry.<br>
  <sub><b>Run, test and debug:</b> Go · Java · Python · TypeScript/JavaScript · Rust · C/C++ · C# · F# · PHP · Swift<br>
  <b>Run and debug:</b> Dart · Zig · Objective-C &nbsp;—&nbsp; <b>Run:</b> Ruby · Elixir · Lua · Perl · R · Julia · PowerShell<br>
  <b>45 languages in all</b> — the ones above plus Kotlin, Scala, Haskell, Clojure, OCaml, Erlang, Shell, SQL, YAML, TOML, Dockerfile, Terraform, Vue, Svelte, GraphQL, Protobuf, Markdown, LaTeX, Nix and CMake — each with an editor and its language server.</sub>
</p>

<p align="center">
  <a href="https://github.com/Andrea-Cavallo/adOmnia/releases/latest"><img alt="Release" src="https://img.shields.io/github/v/release/Andrea-Cavallo/adOmnia"></a>
  <a href="LICENSE"><img alt="License: MIT" src="https://img.shields.io/badge/License-MIT-blue.svg"></a>
  <img alt="Go 1.27" src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white">
  <img alt="Platforms: Windows, macOS, Linux" src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-lightgrey">
  <a href="https://github.com/Andrea-Cavallo/adOmnia"><img alt="Stars" src="https://img.shields.io/github/stars/Andrea-Cavallo/adOmnia?style=flat"></a>
  <a href="https://github.com/Andrea-Cavallo/adOmnia/releases"><img alt="Downloads" src="https://img.shields.io/github/downloads/Andrea-Cavallo/adOmnia/total"></a>
</p>

<p align="center">
  <a href="https://github.com/Andrea-Cavallo/adOmnia/actions/workflows/build.yml"><img alt="Build and tests" src="https://img.shields.io/github/actions/workflow/status/Andrea-Cavallo/adOmnia/build.yml?branch=main&label=build%20%26%20tests"></a>
  <a href="https://codecov.io/gh/Andrea-Cavallo/adOmnia"><img alt="Go coverage" src="https://codecov.io/gh/Andrea-Cavallo/adOmnia/graph/badge.svg?flag=go"></a>
  <a href="https://github.com/Andrea-Cavallo/adOmnia/actions/workflows/quality.yml"><img alt="Lint and security scans" src="https://img.shields.io/github/actions/workflow/status/Andrea-Cavallo/adOmnia/quality.yml?branch=main&label=lint%20%26%20security"></a>
  <a href="https://github.com/Andrea-Cavallo/adOmnia/actions/workflows/codeql.yml"><img alt="CodeQL" src="https://img.shields.io/github/actions/workflow/status/Andrea-Cavallo/adOmnia/codeql.yml?branch=main&label=CodeQL"></a>
  <a href="https://securityscorecards.dev/viewer/?uri=github.com/Andrea-Cavallo/adOmnia"><img alt="OpenSSF Scorecard" src="https://api.securityscorecards.dev/projects/github.com/Andrea-Cavallo/adOmnia/badge"></a>
  <a href=".github/dependabot.yml"><img alt="Dependabot enabled" src="https://img.shields.io/badge/dependabot-enabled-025e8c?logo=dependabot&logoColor=white"></a>
  <br>
  <a href="https://myslop.shop/a/adomnia"><img alt="Featured on My Slop" src="https://myslop.shop/badge/adomnia.svg"></a>
</p>

<p align="center">
  <sub>Listed in <a href="https://github.com/Andrea-Cavallo/awesome-wails">awesome-wails</a> and <a href="https://github.com/Andrea-Cavallo/awesome-api-clients">awesome-api-clients</a>.</sub>
</p>

<p align="center">
  <a href="https://github.com/Andrea-Cavallo/adOmnia/releases/latest"><strong>Download for Windows (installer)</strong></a> ·
  <a href="https://github.com/Andrea-Cavallo/adOmnia/releases/latest"><strong>Download for macOS (.dmg)</strong></a> ·
  <a href="https://github.com/Andrea-Cavallo/adOmnia/releases/latest"><strong>Download for Linux (.tar.gz)</strong></a>
</p>

<p align="center">
  <a href="https://www.youtube.com/watch?v=tefwLUadRr8">Watch the demo</a> ·
  <a href="docs/GETTING-STARTED.md">Getting started</a> ·
  <a href="docs/QUICKSTART.it.md">Guida in italiano</a>
</p>

<p align="center">
  <strong>English</strong> · <a href="README.es-ES.md">Español</a> · <a href="README.ja.md">日本語</a> · <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center"><sub>Star the repository and choose Watch → Releases to follow progress.</sub></p>

## What's new in v1.0.34

- **[Hub](#workspace-hub)** brings service status, build results and recent work together. You can reopen a response without repeating a request.
- **[Code Studio](#code-studio-with-go)** adds Go module rename previews and WSL support for `gopls`. [Quarkus projects](#code-studio-with-java) get profile-aware configuration hints and native builds.
- **[API Core](#api-workspace)** gives JSON more space with slimmer tabs and a request editor that adapts to narrow windows.

[Read the full v1.0.34 release notes](docs/releases/v1.0.34.md)

## The problem

AI agents now write a large share of backend code. Checking it is the slow part: start the service, find the port, open an API client, attach a debugger, inspect the database. Each step lives in a different tool, and none of them knows about the others.

adOmnia puts that loop in one window. It reads your routes from the code, so the API client and the debugger already know which service and handler a request belongs to.

## Opening a large project: adOmnia vs IntelliJ IDEA

On **2026-11-02**, adOmnia and IntelliJ IDEA 2026.2.4 each opened the adOmnia repository five times: **45,958 files** (3.3 GB) in 3,409 folders, of which 3,803 are tracked by Git (1,458 `.go`, 1,836 `.ts`/`.tsx`) and 27,980 are in `node_modules`. Same machine (i7-14700KF, 64 GB, Windows 11), same script, whole process tree measured. End state for both: project open, file tree visible, no file open.

| Median of 5 | adOmnia | IntelliJ IDEA | |
| --- | ---: | ---: | --- |
| Window visible | **477 ms** | 608 ms | 1.3× faster |
| Ready (tree CPU < 5 % for 1 s) | **8.3 s** | 19.9 s | 2.4× faster |
| CPU spent to get there | **5.7 s** | 51.5 s | 9× less |
| RAM, whole tree | **477 MB** | 2.0 GB | 4.2× less |
| Idle CPU after ready | **1.8 %** | 4.3 % | |
| Close | **63 ms** | 3.1 s | 50× faster |

IntelliJ indexes the whole project, `node_modules` included, for search and refactoring across languages. adOmnia relies on the language servers instead. The comparison is about what you wait for and what it costs to get a project ready, not about matching features. Per-run numbers, method and notes: [vs-intellij-2026-11-02.md](docs/performance/vs-intellij-2026-11-02.md).

## Try it in 2 minutes

<p align="center">
  <img src="assets/images/adomnia-demo.gif" alt="adOmnia demo" width="100%">
</p>

1. **Download and open it.** See [Download and install](#download-and-install) for the SmartScreen / Gatekeeper prompt on first launch.
2. In **Code Studio**, choose **File → Open Project** and pick a Go service. Trust the folder when asked.
3. Press `Ctrl+K` and search for one of your routes.
4. Choose **Debug Request** and set a breakpoint in the handler.
5. The service starts under Delve, the request is sent, and execution stops on your breakpoint.

A step-by-step version is in [Getting started](docs/GETTING-STARTED.md).

## What you get

- **Endpoints discovered from the code.** Opening a project builds a local map of modules, services, datasources, `.env` variables, OpenAPI/proto/WSDL contracts and HTTP routes (net/http, gin, echo, chi, gorilla; Spring MVC; FastAPI, Flask, Django). `Ctrl+K` jumps to a route, table, topic or service and acts on it: send it, open its handler, mock it, query it.
- **Request-level debugging.** *Debug Request* starts your service under Delve, waits for the port, sends the request and stops on the breakpoint that handles it. Requests can target a service by name, resolved to your local run, a Compose port or a remote URL, and show the SQL and Kafka traffic they cause.
- **A full IDE for Go, Java and the web.** gopls completion, diagnostics and refactoring; run, test and debug from the gutter; pprof and escape-analysis workbenches; a Git workbench with hunk staging; several isolated projects open at once. Java/Spring, TypeScript/JavaScript and Python follow the same run, test and debug interface.
- **Data and messaging beside the request.** Database Studio (PostgreSQL, MySQL/MariaDB, MongoDB, Redis), Broker Studio, Docker Lab, Mock Server, Proxy, Browser Debugging, load testing and WebSocket/SSE/gRPC/SOAP clients. Opening a tool from a detected service arrives already configured.
- **Diagrams next to the code.** Diagram Studio is a Lucidchart-style editor on an infinite canvas: basic, flowchart, architecture, UML and swimlane shapes, connectors that attach to the shape you release them on or grow a new connected shape on the empty canvas, auto-layout, multiple pages, legends and sticky notes, 783 AWS architecture icons, UML sequence diagrams (lifelines, activation bars, loop/alt/opt) drawn from text, diagrams generated from Markdown (also by AI agents over MCP), and PNG, SVG, draw.io or JSON export and import. Presets include a hexagonal checkout and a resilient cache-aside catalog, each with a colored architecture view and a complex sequence with success, failure and recovery paths. Diagrams autosave locally. **Generate from Workspace** draws the project open in Code Studio (services, endpoints, handlers, topics, tables, OSGi flows); a node opens its source in a split beside the diagram, and *Show in Diagram Studio* goes back from the code.
- **Enterprise protocols.** SOAP/WSDL, WS-Security, mTLS, JKS and certificate tools sit in the same workspace as modern HTTP APIs.
- **Dependency security.** Security Center scans `pom.xml`, `go.mod` and Python manifests, separates severity from exploitation signals, and previews the impact of an upgrade. Fixes show the diff and apply only after review.
- **Local-first and extensible.** No cloud, no account, no telemetry. Project tools run only after you trust a project, and every tool install shows its exact command first. Light and dark themes, importable skins, a JavaScript plugin system, shareable templates and Git-friendly workspaces. One portable executable.

<p align="center">
  <img src="assets/images/loop.svg" alt="Code Studio starts the service under Delve, API Workspace sends the request, and Debug Request stops at the handler breakpoint, with variables, logs, SQL and messages captured for the same request." width="100%">
</p>

## Tour of adOmnia

Most screenshots below follow one sample project, **adomnia-logistics**: a Go `shipment-legacy` service on PostgreSQL, a Java `tracking-service` built with Apache Camel on MongoDB, a Python `ops-analytics` module and a Kafka topic fed by change data capture from the shipments table. One folder, three languages, two databases and a broker, all opened, run and inspected from the same app. Click the adOmnia logo to expand or collapse the sidebar.

### Workspace Hub

The Hub is the start page. Four cards lead to **Code Studio**, **API Core**, **Database** and **Messaging**. Below them, the **current project** card shows the path of `adomnia-logistics`, how many of its services are running (here 2 of 3: `shipment-legacy` and the Docker stack), how many requests you sent today, the last build and the last commit.

**Recent files** reopen the file and restore its project, across languages (`ShipmentRoute.java` next to `handlers.go`). **Recent requests** show method, URL with its `{{variables}}`, status and age: select one to inspect its saved response without sending it again. The status bar keeps the running service and its port in view (`adomnia-logistics :8081 RUNNING`, with a stop button), plus RAM, CPU, the number of servers and the theme switcher. Drop a Markdown file onto the Hub to read it in preview.

<p align="center">
  <img src="assets/screenshots/hub.png" alt="Workspace Hub for the adomnia-logistics project: module cards, running services, requests today, recent Java and Go files and recent requests" width="100%">
</p>

### Custom Hub: your own colors

Pick one accent color and a dark base from **Settings → Appearance**, or start from a preset (**Anthracite**, Black/White, White/Black). The whole app follows, from the rail to the hub and every studio. Shades adapt so text stays readable in Dark and White.

<p align="center">
  <img src="assets/screenshots/hub-custom-theme.png" alt="Hub with the sidebar expanded and a custom gold accent" width="100%">
</p>

### Code Studio with Go

**First time opening a project?** Choose **Trust Folder** if you know the code and want to run tools such as `gopls`, tests and the debugger. **Browse Only** lets you read and edit files without running project tools.

Open a route directly from Go code with **Open in API Workspace**. Here, the orders service registers GET and POST handlers for the same path. You can try either route without copying its URL.

When you rename a Go module, Code Studio previews changes to local imports, `go.mod` and `go.work` before applying them. On Windows, trusted WSL projects can run `gopls` inside their Linux distribution.

<p align="center">
  <img src="assets/screenshots/code-studio-go.png" alt="Go handlers for GET and POST /api/orders with shortcuts to the API workspace" width="100%">
</p>

### Code Studio with Java, Go and Python in one project

`adomnia-logistics` mixes languages in one folder, and Code Studio recognizes each unit on its own: the tree tags `ops-analytics` as **Python**, `shipment-legacy` as **Go** and `tracking-service` as **Java**, and **External Libraries** lists the dependencies of each one (Go modules, Maven, the Python environment). The workspace bar shows every running service with its port (`:8080`, `:8081`), with **Open API**, **Open logs** and **Snapshot** one click away.

The editor shows `ShipmentRoute.java`, an Apache Camel route that reads CDC events from Kafka, logs them, stores the shipment and publishes an alert for late deliveries. Code lenses above each method show usages, callers and callees, and the Camel route itself (`route1`) is recognized with its generated id. Tabs keep the Go `main.go`, the `docker-compose.yml` and the `.adomnia` workspace file open side by side.

The **Run** panel below follows every process of the project in its own tab (the Python module, the Go service, the Java service, Docker Compose). Here `shipment-legacy` runs as PID 30812 and its structured JSON logs stream in with wrapping and search; **Logs only** hides the rest. In Java projects you can also hover a setting in `application.properties` to see which profile value wins, and review the `pom.xml` diff before adding a Maven extension.

<p align="center">
  <img src="assets/screenshots/code-studio-java.png" alt="Code Studio with the adomnia-logistics project: Python, Go and Java units in the tree, an Apache Camel route in ShipmentRoute.java, and the Run panel streaming JSON logs from the Go service" width="100%">
</p>

### How Code Studio is built

The UI calls one stable Wails service (`GoIDE`). The host in `internal/codestudio` keeps the sessions and the trust check and wires a language-agnostic IDE core (`internal/ide/*`). Each language plugs into that core as an adapter (`internal/languages/*`) and publishes its routes to Developer Context, so API Workspace, Mock and Live Session see them. Language servers, debuggers and toolchains start as child processes only for trusted projects, and events come back to the UI by session. Details: [Code Studio technical reference](docs/CODE-STUDIO-REFERENCE.md).

<p align="center">
  <img src="assets/images/code-studio-interactions.svg" alt="Code Studio architecture: React UI, Wails GoIDE service, codestudio host, IDE core, language adapters, language servers, debuggers and toolchains, local state and Developer Context" width="100%">
</p>

### Debugger

Stop on a breakpoint and inspect goroutines, call stack, locals and globals, with inline values in the editor, breakpoints, memory, disassembly and an evaluate console.

<p align="center">
  <img src="assets/screenshots/go-debugger.png" alt="Go debug session paused at a breakpoint with goroutines and variables" width="100%">
</p>

### AI Assistant

Ask Copilot, milk, Claude Code or Pi without leaving the editor. The assistant sees your project rules and the open file, and answers beside the code.

The built-in MCP server can also control the running IDE: open a source location, start tests, use installed debuggers, read recent execution logs and query saved SQL connections in a read-only transaction. Project AI policy and tooling authorization apply; execution and database tools require `--write`.

**Review agent changes** compares edits with the snapshot from before the turn. Accept or reject individual lines, selected ranges, language-server function ranges, change blocks or files; neighboring edits remain pending. External agents use `ide_review_begin` / `ide_review_end` to capture their turn. Reviews stay in memory until the app closes. [Setup, tools and verification limits](docs/AGENT-IDE-CONTROL.md).

<p align="center">
  <img src="assets/screenshots/ai-assistant.png" alt="AI Assistant panel next to a Go file, with a Git panel below" width="100%">
</p>

### Dependency vulnerabilities in `go.mod`

Every requirement shows inline actions (update, browse files, replace with local, remove). Known vulnerabilities appear as problems on the exact line, with the advisory ID.

<p align="center">
  <img src="assets/screenshots/gomod-vulnerabilities.png" alt="go.mod with a vulnerability warning and the Git commit history below" width="100%">
</p>

### Live Preview

Run a dev server and see the result inside Code Studio, next to the code, with navigation, device modes and the dev-server status in the footer. React dev-server previews with the bridge enabled also expose **Design Mode** for source-aware visual editing, with style/text controls, layers and undo/redo. [Usage and verification limits](docs/DESIGN-MODE.md).

<p align="center">
  <img src="assets/screenshots/live-preview.png" alt="Live Preview of a running app below the editor" width="100%">
</p>

### API Workspace

**API Core** opens the collection of `adomnia-logistics`, grouped by service: `shipment-legacy · Go · Postgres` and `tracking-service · Java · MongoDB`, plus a demo script to run in order. The sidebar also counts the **486 endpoints** detected in the code and keeps environments (`local-debug`, 17 variables) and hosts at hand.

Here `POST {{goBase}}/shipments` creates a shipment: the JSON body on the left, the `200 OK` response on the right, validated as JSON, with time, size and a passing test. Because the request is **linked to the running service**, the response also shows what happened inside it for that call: database queries, events, log lines and breakpoints hit, with tabs for Logs, Debug, Timeline, DB, Kafka and Goroutines. The bar names the handler (`handlers.go:68`) and **Open in Code Studio** jumps to it; **Mock this response** turns it into a mock in one click.

The compact request bar leaves more room for the body and response. When the editing area drops below 660 pixels, the response moves below the request. Widen the window to return to your saved split.

<p align="center">
  <img src="assets/screenshots/api-workspace.png" alt="API Core creating a shipment with POST /shipments on the Go service, the 200 OK JSON response and the linked handler" width="100%">
</p>

### Database Studio

One studio for SQL and NoSQL. With **MongoDB**, the `logistics.shipments` collection of the tracking service opens with its document count, storage, average document size and index stats. **Search documents** builds a filter without writing JSON: pick a field (dot notation works), an operator and a value, and combine conditions with AND or OR. The table shows each field with its detected type (`string`, `date`, `boolean`) and nested objects you can expand. Tabs cover aggregations, schema, indexes, validation and performance; **Explain**, **Export** and **To code** work on the current query, and **Advanced JSON** or the **JSON runner** take over when you want the raw filter.

<p align="center">
  <img src="assets/screenshots/database-studio-mongodb.png" alt="Database Studio on MongoDB: the logistics.shipments collection with a filter builder and typed document columns" width="100%">
</p>

With **PostgreSQL**, the same shipments live in the `tms` database of the Go service. The SQL editor explains what the query does (*Reads from `shipments`*) and offers quick actions such as **Add WHERE** or **Count rows**. Results come back as a typed table, tree or JSON, with row filtering and paging. **Explain**, **Analyze**, the console, **Ask AI** and the project variables sit above the editor, with an automatic row limit and a timeout.

<p align="center">
  <img src="assets/screenshots/database-studio-postgres.png" alt="Database Studio on PostgreSQL: a SELECT on the shipments table with typed result columns" width="100%">
</p>

### Broker Studio with Kafka

**Broker Studio** connects to Kafka (here `localhost:29092`) and covers messages, publishing, topics, consumer groups, the cluster and a load test. In `adomnia-logistics`, every change to the PostgreSQL `shipments` table lands on the `tms.public.shipments` topic as a CDC event. **Inspect** reads them without joining a consumer group, **Consume with group** reads them as a real consumer; read options choose partitions, count and timeout, and filters narrow the list. Each row shows key, payload, partition, offset and size. Open one to read the formatted payload, the raw bytes or the metadata, including the CDC operation (`__op`) and the source timestamp. These are the events the Camel route in Code Studio consumes.

<p align="center">
  <img src="assets/screenshots/broker-studio-kafka.png" alt="Broker Studio reading CDC events from the tms.public.shipments Kafka topic, with the selected message payload formatted as JSON" width="100%">
</p>

### Log Inspector

Open or paste logs, or follow them live. Search with filters, see fields detected automatically, group by request, and read each event as JSON, message, stack trace or context.

<p align="center">
  <img src="assets/screenshots/log-inspector.png" alt="Log Inspector with filters, timeline and JSON event view" width="100%">
</p>

### Diagram Studio

Open it from **Diagram Studio** in the rail. **New** opens one of the presets — an event-driven system on Kafka, streaming analytics, microservices on Kubernetes and CQRS drawn with technology icons, the worked Saga, the same saga as a sequence, a request followed from the API client into the debugger, a Kafka retry with DLQ, a service platform, a request across five swimlanes — or generates a diagram from Markdown or from sequence text. Drag a shape from the searchable library, double-click to write in it, and drag from one of its points to draw a connector: released on another shape it attaches to the facing side, released on the empty canvas it adds a connected shape of the same kind, ready to be typed in. Resize, rotate, group, align, undo and auto-layout are one click away. **New → From Markdown** and **New → Sequence diagram from text** generate diagrams you keep editing; the *Icons* tab places AWS architecture icons; pictures dropped on the canvas become resizable images. Diagrams save by themselves in the local store, have several pages, and export to PNG, SVG, draw.io or JSON (draw.io and adOmnia SVG files import back, editable). **Generate from Workspace** reads the project selected in Code Studio and draws it at five levels (System Architecture, Service Flow, Function / Call Flow, Endpoint Flow, OSGi / Legacy Flow); right-click a node for **Open in Code Studio (Split Right)**, callers and callees, or the API, Database and Broker tools; **Refresh from Code** updates the diagram and keeps your layout and manual edits.

<p align="center">
  <img src="assets/images/diagram-studio.gif" alt="Diagram Studio on an infinite canvas: the shape library with languages and frameworks, and an orchestrated saga diagram with connectors, labels and grouped nodes" width="100%">
</p>

### Power Tools

19 utilities in one place: HAR Viewer, XML Tools, Observability, Secret Scanner, Docker Lab, Base64, hashes, HMAC, JWT decoder, PEM/JKS, Java decompiler and more.

<p align="center">
  <img src="assets/screenshots/power-tools.png" alt="Power Tools with the HAR Viewer open" width="100%">
</p>


## Start with your API

1. Open **API Workspace** and create a collection and request.
2. Choose a method and URL. Configure **Body**, **Headers**, **Params** and authentication.
3. Choose an environment for reusable values such as `{{baseUrl}}`.
4. Press **SEND**. Inspect the status, timing, response body, headers and test results.
5. Save the request to rerun it or share an export.

The API tools work without opening a project.

## Follow a request into Go code

1. Open the service in **Code Studio → File → Open Project**.
2. Trust the folder to enable Go tools. Configure the SDK and Run/Debug configuration.
3. Set a handler breakpoint and start debugging, or use **Debug Request** from the API request actions.
4. Send the matching request. For a recognized route, the **HANDLER** strip links to its source with **OPEN IN GO IDE**.
5. Inspect the paused frame, variables, stack and goroutines. Step or continue, then return to the response.

See [the walkthrough](docs/GETTING-STARTED.md) for a first setup, [Code Studio](docs/CODE-STUDIO.md) for the IDE guide and [the technical reference](docs/CODE-STUDIO-REFERENCE.md) for the platform internals.

> **Upgrading to Go 1.27?** Reinstall the Go tools you already have (golangci-lint, staticcheck, gopls, Delve). Tools built with an older Go cannot read Go 1.27 packages and report errors such as `export data version 5 is greater than maximum supported version 2`. Rebuild each with `go install <tool>@latest`; Code Studio's own installs already do.

## Download and install

Get adOmnia from **[GitHub Releases](https://github.com/Andrea-Cavallo/adOmnia/releases/latest)**.

| Platform | Download | Setup |
| --- | --- | --- |
| Windows x64 | [`adomnia-<version>-windows-amd64-setup.exe`](https://github.com/Andrea-Cavallo/adOmnia/releases/latest) | Per-user installer: no admin rights, Start menu entry, uninstaller, in-app updates. Requires WebView2 |
| Windows x64 (portable) | [`adomnia-<version>-windows-amd64.exe`](https://github.com/Andrea-Cavallo/adOmnia/releases/latest) | Single executable, run it from any folder you can write to |
| macOS Intel / Apple Silicon | [`adomnia-<version>-macos-universal.dmg`](https://github.com/Andrea-Cavallo/adOmnia/releases/latest) | Install from the DMG |
| Linux x64 | [`adomnia-<version>-linux-amd64-gtk3-webkitgtk-4.1.tar.gz`](https://github.com/Andrea-Cavallo/adOmnia/releases/latest) | Requires GTK 3 and WebKitGTK 4.1 |

Verify a download against `SHA256SUMS.txt` on the release page.

**First launch, unsigned binaries**

- **Windows:** SmartScreen shows "Windows protected your PC". Choose **More info → Run anyway**.
- **macOS:** right-click the app and choose **Open** the first time, or run `xattr -dr com.apple.quarantine /Applications/adomnia.app`.

Binaries are not OS-code-signed yet. The in-app updater (**Settings → Check for updates**) verifies its own publisher signature and checksum and asks for confirmation before installing.

[Installation and updates](docs/INSTALL.md) · [Release notes and support limits](docs/releases/v1.0.0.md)

## Connect Claude (or any MCP client) to adOmnia

adOmnia ships a local [MCP](https://modelcontextprotocol.io) server over stdio: `adomnia mcp [collection-folder]`. No port, no account, nothing leaves your machine. The agent can read, create and update collections, discover API routes in a Code Studio project, run requests and drive the mock server.

Register it in Claude Code (use the full path of the adOmnia executable). The optional last argument is the default collection folder: use an existing folder exported with **Export**, or a new destination for a collection generated by the agent:

```bash
claude mcp add adomnia -- "C:\path\to\adomnia.exe" mcp "C:\path\to\my-collection"
```

Claude Desktop, Cursor and other clients take the same command in their JSON config:

```json
{
  "mcpServers": {
    "adomnia": {
      "command": "C:\\path\\to\\adomnia.exe",
      "args": ["mcp", "C:\\path\\to\\my-collection"]
    }
  }
}
```

| Tool | What it does |
| --- | --- |
| `project_list_routes` | Statically discover HTTP routes in a Code Studio project, with method, path, source file and scan warnings |
| `collection_create_from_code` | Create a collection from project routes, or synchronize its generated requests on a later run |
| `collection_list_requests` | List requests (id, name, method, URL and folder) |
| `collection_get_request` | Read one complete request by id: headers, params, bodies, auth, assertions and scripts |
| `collection_upsert_request` | Create or replace a complete request, optionally inside a slash-separated folder path |
| `collection_delete_request` | Delete a request by id |
| `collection_list_environments` | List environments and variables, masking secret values and secret-looking names |
| `collection_upsert_environment` | Create or replace an environment; with `merge: true`, update only supplied variables and preserve the others |
| `collection_delete_environment` | Delete an environment and all its variables by name |
| `collection_run` | Run requests and their tests against real endpoints; filter by `folder`, `env`, `vars` |
| `collection_benchmark` | Repeat a collection 1–20 times and report latency percentiles and per-request failure rates |
| `mock_start` / `mock_stop` / `mock_status` | Start the local mock server from a config (`port`, `endpoints`), stop it, check it |
| `mock_hits` / `mock_clear_hits` | See what your code actually sent to the mock, or reset the log |
| `loadtest_prepare` | Write one `.adomnia/loadtests/*.loadtest.json` scenario per HTTP request of a collection or folder (variables kept, no secrets), with workload and gates |
| `loadtest_list` | List the collection's load test scenario files |
| `stress_run` | Run a `.loadtest.json` scenario or `.stress.json` plan with the collection's environment; returns percentiles, gate pass/fail, the run manifest and an optional HTML/Markdown/JUnit/CSV report |
| `kafka_topics` / `kafka_produce` / `kafka_browse` / `kafka_load_test` | List topics, send a record with key, headers and a JSON payload, read records back with filters, and load test a topic |
| `app_startup_time` | Measure cold-start latency of a fresh `adomnia mcp` process |
| `performance_report` | Build a Markdown performance report from startup, collection and stress measurements |

Every tool carries a title and read-only / destructive / open-world hints, so clients can auto-approve the safe ones and ask before writes, deletes or network calls.

### Create an API collection from Code Studio

Route discovery reuses the Developer Context detectors already used by Code Studio. It currently covers Go, Java/Spring, Python, Rust, ASP.NET (minimal APIs and controllers), Laravel, Symfony, Rails, Sinatra, Phoenix, Vapor and OpenAPI contracts. The scan is static: it does not execute the project, start language servers or return `.env` values.

Ask the agent, replacing both paths with real folders:

> Read the routes in `C:\src\my-service`, create an adOmnia collection named `My Service API` in `C:\collections\my-service`, and use `{{baseUrl}}` as the base URL. Then list the requests you created.

The agent uses `project_list_routes` first and `collection_create_from_code` second. Generated IDs are deterministic, so repeating the command updates the generated routes without creating duplicates. Custom requests and environments are preserved; generated routes that disappear from the source are removed on the next synchronization. Request bodies, assertions and credentials are not invented from route declarations: add them explicitly with `collection_upsert_request`, then run the collection with `collection_run`.

The destination is a normal `adomnia.collection.v1` folder. In adOmnia, use **Import** in the collection-folder section to import it, or **Export** an existing collection first if the agent should edit that collection in place. No desktop app connection or cloud synchronization is required.

### Create environments and variables from Claude

You can include the environment in the same request:

> Read the routes in `C:\src\my-service` and write the collection to `C:\collections\my-service`. Create the `dev` environment with `baseUrl=http://localhost:8080` and `tenant=demo`, add `apiToken` as a secret variable, then run the collection with `dev`.

The agent calls `collection_upsert_environment` with a `variables` array containing `key`, `value`, `enabled` and optional `secret`. When changing an existing environment, `merge: true` updates only the supplied keys and preserves every other variable and secret. `collection_delete_environment` removes the whole environment by name.

Secret values are stored in the selected local environment JSON so `collection_run` can use them, but MCP responses always replace them with `***`, including secrets whose variable name is not obviously sensitive. Use a local folder that you do not intend to publish for real credentials. A normal adOmnia export still blanks secret values; the MCP's preserve-secret behavior is only for local editing. Private app-only environments are not written into shared folder collections.

**Resources.** The collection is also readable without calling a tool: `adomnia://collection` (summary), `adomnia://collection/request/{id}` and `adomnia://collection/environment/{name}`, listed by `resources/list` and described by templates.

**Prompts.** `create_collection_from_code` guides the route-scan and collection-write workflow. `configure_environment` covers variables, secrets, incremental updates and running with the saved environment. `test_endpoint`, `run_collection_report` and `mock_dependency` cover request testing, collection reports and upstream mocks.

**Secrets stay home.** Passwords, tokens, API keys, `Authorization` headers and cookies are masked (`***`) in everything the server returns, in requests and in environments. `collection_run` still uses the real values to call your endpoints. Write tools only change the local collection folder you select.

**Protocol.** MCP `2025-06-18`, `2025-03-26` and `2024-11-05` (the client's version is echoed); standard JSON-RPC errors (`-32700` parse, `-32601` unknown method, `-32602` bad params, `-32002` resource not found); `ping` and `logging/setLevel` answered.

Try it: ask Claude *"create this API collection by reading the code in `C:\src\my-service` and writing it to `C:\collections\my-service`"*, *"add a POST request to the `auth` folder"*, or *"run the collection and explain every failing assertion"*. Check the connection with `claude mcp list`.

### Generate an MCP server

The **MCP Server Generator** exports collection endpoints as a local TypeScript MCP server. The standalone MCP client has been removed; the built-in `adomnia mcp` server and MCP integrations for agents remain available.

## Performance

Measured on **2026-10-24** on the release build for Windows (`wails3 task build`, 115 MB, Go 1.27.3) with **adOmnia's own repository as the project**: 1,281 `.go` files in 126 package folders. Figures come from outside the process (`Stopwatch` on the window handle, `Win32_Process` for the tree, a real gopls over LSP), not from in-app clocks.

| What | Result |
| --- | --- |
| App window visible | **432–477 ms** warm · 2.5 s cold (first run after a forced kill) |
| First WebView2 child process | 332–424 ms |
| `adomnia mcp` cold start (25 spawns, 2026-10-25) | p50 **42 ms** · 39 ms with the desktop app open · 0 failures |
| gopls on a 1,281-file Go repo | `initialize` 53–84 ms · workspace ready **5.1–5.6 s** |
| Idle with a project open (2 min) | CPU **0.02 %** of a 28-thread machine · app process 111–151 MB |
| Memory, whole process tree, Go project open (2026-10-25) | **≈1.1 GB** across 10 processes: gopls ≈570 MB, WebView2 ≈425 MB, app ≈100 MB. Projects restored in the background start no language server |
| Load test, 20 virtual users × 30 s | **943 req/s** · 28,331 requests · 0 errors · p95 **2 ms** · APDEX 1.000 |
| 5.6 MB response bodies | 20 downloads (112 MB) in 434 ms · p95 13 ms |
| MCP server, 30 parallel `collection_run` calls | 91 ms total (**330 calls/s**), every reply matched to its call |
| Shutdown | 0 orphan processes out of 13 |

Reproduce the CLI side with any `.stress.json` exported from **Flow Builder**:

```bash
adomnia.exe stress checkout.stress.json --reporter json   # machine-readable result
adomnia.exe stress checkout.stress.json                  # summary, APDEX and release-gate verdict
```

Failed requests are grouped with their real reason (`error ×20: dial tcp … connection refused`) and count as *frustrated* in APDEX, so a run that fails every request reports **APDEX 0.000** instead of a misleading 1.000. Full method, artifacts and the raw transcripts: [startup, idle and stress results](docs/performance/stress-2026-10-24.md) · [runtime memory and CLI cold start](docs/performance/runtime-2026-10-25.md).

## Questions you'll have

- **Is it safe to run an unsigned binary?** The code is open and each release ships `SHA256SUMS.txt` so you can check the download. The in-app updater verifies its own signature and checksum. OS code signing is not in place yet.
- **Does it send my code anywhere?** No telemetry and no account. AI features are optional and talk only to the provider you configure.
- **Which frameworks does route discovery cover?** net/http, gin, echo, chi and gorilla for Go; Spring MVC for Java; FastAPI, Flask and Django for Python.
- **How is it different from Postman, GoLand or VS Code?** adOmnia reads your routes from the code, so the API client and the debugger already know which service and handler a request belongs to.
- **Is it production-ready?** No, it is early. See [What is experimental](#what-is-experimental) and the limits below.

## Known limits

| Area | Limit today |
| --- | --- |
| Code signing | Windows and macOS binaries are not OS-signed |
| Python | Desktop acceptance pending; notebooks and remote debugging not available |
| Request capture | SQL, broker and log capture must be configured per service |
| LAN collaboration | Beta, opt-in |

## What is experimental

LAN collaboration is **beta and opt-in**. Standalone LaTeX, Kubernetes/OpenShift and plugin marketplace are hidden from v1 navigation. Imported PDFs still open the complete PDF editor, but platform support is limited by the underlying OS and toolchain.

## Documentation

| Start here | What it helps you do |
| --- | --- |
| [Getting started](docs/GETTING-STARTED.md) · [Italian guide](docs/QUICKSTART.it.md) | Send requests, connect a Go project and debug a handler |
| [Installation](docs/INSTALL.md) | Install, update and check platform requirements |
| [Code Studio](docs/CODE-STUDIO.md) | Configure projects, tools, tests, debugger and editor |
| [AI agent IDE control and change review](docs/AGENT-IDE-CONTROL.md) | Connect an MCP client to the running IDE and review AI edits selectively |
| [Code Studio technical reference](docs/CODE-STUDIO-REFERENCE.md) | Understand the IDE platform: architecture, modules, language adapters, UI and bindings |
| [Diagram Studio](docs/DIAGRAM-STUDIO.md) | Draw flowcharts, architectures and UML: shapes, connectors, layout, export and file format |
| [Vault and local credentials](docs/VAULT.md) | Understand age+scrypt, the in-memory key, auto-lock, DPAPI/keychain seals and the threat model |
| [Live sessions](docs/LIVE-SESSION.md) | Connect requests with code, logs, SQL and messages |
| [Feature reference](docs/adomnia-feature-catalog.en.md) | Explore the supporting studios |
| [Python, run configurations and AI chat](docs/CODE-STUDIO.md#python) | Language details moved out of this page |
| [Troubleshooting](docs/TROUBLESHOOTING.md) · [FAQ](docs/FAQ.md) | Resolve setup and workflow problems |
| [Build from source](docs/BUILD.md) · [Contributing](CONTRIBUTING.md) | Build the application and contribute |

Resource diagnostics: adjust the backend Go GC budget live, restart gopls with a chosen limit, record CPU/RAM and export process ownership/history as JSON, CSV, Markdown or HTML with charts. [Measured results and scope](docs/performance/resources-2026-10-19.md).

## Feedback and contributions

[Report an issue](https://github.com/Andrea-Cavallo/adOmnia/issues) with your version, operating system and reproduction steps. Remove credentials and private data from screenshots and exports. Follow the [contribution guidelines](CONTRIBUTING.md) before opening a pull request.

[MIT license](LICENSE) · Copyright © 2026 Andrea Cavallo · [Third-party notices](NOTICE.md)
