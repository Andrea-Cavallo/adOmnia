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

## What's new in v1.0.36

- **MIT again, signed releases.** adOmnia is back under the MIT License, and every release carries a Sigstore signature of its checksums.
- **Free AI providers.** *Settings → AI* lists 42 free tiers ready to use, and a key is never sent to a different host.
- **Clearer load tests.** The Performance Lab and the [Kafka](#broker-studio-with-kafka) producer load test show the plan before the run and the results first, with optional Go CPU sampling.
- **[Database Studio](#database-studio)** gets a driver picker and a details pane for SQL rows and MongoDB documents; the [Hub](#workspace-hub) names every running service of a multi-language project.

Since v1.0.35 there is also an [official MCP server](#connect-claude-to-adomnia-mcp). [Read the full v1.0.36 release notes](docs/releases/v1.0.36.md)

## The problem

AI agents now write a large share of backend code. Checking it is the slow part: start the service, find the port, open an API client, attach a debugger, inspect the database. Each step lives in a different tool, and none of them knows about the others.

adOmnia puts that loop in one window. It reads your routes from the code, so the API client and the debugger already know which service and handler a request belongs to.

## Try it in 2 minutes

<p align="center">
  <img src="assets/images/adomnia-demo.gif" alt="adOmnia demo" width="100%">
</p>

1. **Download and open it.** See [Install](#install) for the SmartScreen / Gatekeeper prompt on first launch.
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
- **Diagrams next to the code.** Diagram Studio draws architectures, flows and UML on an infinite canvas, generates diagrams from the project open in Code Studio or from Markdown, and exports PNG, SVG, draw.io or JSON.
- **Enterprise protocols.** SOAP/WSDL, WS-Security, mTLS, JKS and certificate tools sit in the same workspace as modern HTTP APIs.
- **Dependency security.** Security Center scans `pom.xml`, `go.mod` and Python manifests, separates severity from exploitation signals, and previews the impact of an upgrade. Fixes show the diff and apply only after review.
- **Local-first and extensible.** No cloud, no account, no telemetry. Project tools run only after you trust a project, and every tool install shows its exact command first. Light and dark themes, importable skins, a JavaScript plugin system, shareable templates and Git-friendly workspaces. One portable executable.

<p align="center">
  <img src="assets/images/loop.svg" alt="Code Studio starts the service under Delve, API Workspace sends the request, and Debug Request stops at the handler breakpoint, with variables, logs, SQL and messages captured for the same request." width="100%">
</p>

## Install

<table>
<tr>
<td align="center" width="33%"><b>Windows</b><br><sub>x64 · installer or portable .exe</sub><br><br><a href="https://github.com/Andrea-Cavallo/adOmnia/releases/latest"><b>Download</b></a></td>
<td align="center" width="33%"><b>macOS</b><br><sub>Intel + Apple Silicon · .dmg</sub><br><br><a href="https://github.com/Andrea-Cavallo/adOmnia/releases/latest"><b>Download</b></a></td>
<td align="center" width="33%"><b>Linux</b><br><sub>x64 · .tar.gz</sub><br><br><a href="https://github.com/Andrea-Cavallo/adOmnia/releases/latest"><b>Download</b></a></td>
</tr>
</table>

| File on the [release page](https://github.com/Andrea-Cavallo/adOmnia/releases/latest) | Notes |
| --- | --- |
| `adomnia-<version>-windows-amd64-setup.exe` | Per-user installer: no admin rights, Start menu entry, uninstaller, in-app updates. Requires WebView2 |
| `adomnia-<version>-windows-amd64.exe` | Portable: a single executable, run it from any folder you can write to |
| `adomnia-<version>-macos-universal.dmg` | Drag the app to Applications |
| `adomnia-<version>-linux-amd64-gtk3-webkitgtk-4.1.tar.gz` | Requires GTK 3 and WebKitGTK 4.1 |

**First launch.** The binaries are not OS code-signed yet:

- **Windows:** SmartScreen shows "Windows protected your PC". Choose **More info → Run anyway**.
- **macOS:** right-click the app and choose **Open** the first time, or run `xattr -dr com.apple.quarantine /Applications/adomnia.app`.

Check a download against `SHA256SUMS.txt` on the release page. The in-app updater (**Settings → Check for updates**) verifies its own signature and checksum and asks before installing. More: [Installation and updates](docs/INSTALL.md).

## Connect Claude to adOmnia (MCP)

adOmnia has its own [MCP](https://modelcontextprotocol.io) server built into the same executable: `adomnia mcp`. **Nothing else to install**, no port, no account, nothing leaves your machine. Claude (or Cursor, VS Code, Codex…) starts it as a local process and can then build and run your API collections, drive the mock server, run load tests, work with Kafka, read and edit project files and control Code Studio. With the app open, you see what the agent does as it happens.

### Set it up in 3 steps

**1. Install adOmnia** ([above](#install)) and open it once.

**2. Copy the configuration.** Open **Settings → Agents (MCP)** and pick your client: Claude Code, Claude Desktop, Cursor / Windsurf / Cline, VS Code or Codex. The snippet already points at the adOmnia you are running. Turn on **Allow changes** to add `--write` if the agent should save, run and start things; without it the agent mostly reads.

**3. Paste it in your client and restart it.** For Claude Code that is one command:

```bash
claude mcp add adomnia --scope user -- "C:\Tools\adOmnia\adomnia.exe" mcp --write
```

Claude Desktop, Cursor, Windsurf and Cline use the same entry in their JSON config (VS Code puts it under `"servers"`):

```json
{
  "mcpServers": {
    "adomnia": {
      "command": "C:\\Tools\\adOmnia\\adomnia.exe",
      "args": ["mcp", "--write"]
    }
  }
}
```

Check it with `claude mcp list`, then ask:

> Read the routes in `C:\src\my-service`, create an adOmnia collection with a `dev` environment where `baseUrl=http://localhost:8080`, and run it.

> Connect to my Kafka on `localhost:29092`, create the topics `orders` and `payments`, and prepare the connection in Broker Studio.

> Run a 30-second load test on the `checkout` folder and tell me the p95.

### What the agent can do

| Area | Examples |
| --- | --- |
| API collections | Generate a collection from the routes in your code, add and edit requests and environments, run them with their tests |
| Mock and load tests | Start a mock server and see what your code sent to it; prepare and run load tests you watch live in the Performance Lab |
| Kafka | Test a cluster, create topics, produce and browse records, prepare and save a Broker Studio connection |
| Code Studio | Open files, start tests and the debugger, read run logs, query saved databases read-only, and send its edits to a review you accept line by line |
| Project | Build, read and write files, follow code flows, draw diagrams, analyze OSGi/Eclipse bundles |

**Your secrets stay masked.** Passwords, tokens, API keys, `Authorization` headers and cookies come back as `***` in every reply, while runs still use the real values. Untrusted projects start nothing, and without `--write` the agent cannot change your data.

Every tool, argument, prompt and safety rule: **[MCP server guide](docs/MCP.md)** · [Agent control of the IDE and change review](docs/AGENT-IDE-CONTROL.md).

## Tour of adOmnia

Most screenshots below follow one sample project, **adomnia-logistics**: a Go `shipment-legacy` service on PostgreSQL, a Java `tracking-service` built with Apache Camel on MongoDB, a Python `ops-analytics` module and a Kafka topic fed by change data capture from the shipments table. One folder, three languages, two databases and a broker, all opened, run and inspected from the same app. Click the adOmnia logo to expand or collapse the sidebar.

### Workspace Hub

The Hub is the start page. Four cards lead to **Code Studio**, **API Core**, **Database** and **Messaging**. Below them, the **current project** card shows the path of `adomnia-logistics`, how many of its services are running (here 2 of 3: `shipment-legacy` and the Docker stack), how many requests you sent today, the last build and the last commit.

**Recent files** reopen the file and restore its project, across languages (`ShipmentRoute.java` next to `handlers.go`). **Recent requests** show method, URL with its `{{variables}}`, status and age: select one to inspect its saved response without sending it again. The status bar keeps the running service and its port in view (`adomnia-logistics :8081 RUNNING`, with a stop button), plus RAM, CPU, the number of servers and the theme switcher. Drop a Markdown file onto the Hub to read it in preview.

<p align="center">
  <img src="assets/screenshots/hub.png" alt="Workspace Hub for the adomnia-logistics project: module cards, running services, requests today, recent Java and Go files and recent requests" width="100%">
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

### Debugger

Stop on a breakpoint and inspect goroutines, call stack, locals and globals, with inline values in the editor, breakpoints, memory, disassembly and an evaluate console.

<p align="center">
  <img src="assets/screenshots/go-debugger.png" alt="Go debug session paused at a breakpoint with goroutines and variables" width="100%">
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

### Diagram Studio

Draw architectures, flows and UML on an infinite canvas: a searchable shape library, connectors that snap to shapes, auto-layout, pages, AWS icons and presets such as Kafka, Kubernetes, CQRS and Saga. **Generate from Workspace** draws the project open in Code Studio, and a node opens its source beside the diagram. Diagrams also come from Markdown or sequence text, and export to PNG, SVG, draw.io or JSON. [Diagram Studio guide](docs/DIAGRAM-STUDIO.md).

<p align="center">
  <img src="assets/images/diagram-studio.gif" alt="Diagram Studio on an infinite canvas: the shape library with languages and frameworks, and an orchestrated saga diagram with connectors, labels and grouped nodes" width="100%">
</p>

More in the app, documented in the [feature reference](docs/adomnia-feature-catalog.en.md): AI Assistant beside the editor, `go.mod` vulnerability checks, Live Preview and Design Mode, Log Inspector, and 19 Power Tools (HAR viewer, JWT, PEM/JKS, Java decompiler and more).

## Opening a large project: adOmnia vs IntelliJ IDEA

Same machine, same script, the adOmnia repository itself (**45,958 files**, 3.3 GB, `node_modules` included), median of 5 runs:

| | adOmnia | IntelliJ IDEA 2026.2.4 | |
| --- | ---: | ---: | --- |
| Ready to work | **8.3 s** | 19.9 s | 2.4× faster |
| CPU spent to get there | **5.7 s** | 51.5 s | 9× less |
| RAM, whole process tree | **477 MB** | 2.0 GB | 4.2× less |
| Close | **63 ms** | 3.1 s | 50× faster |

IntelliJ indexes the whole project; adOmnia relies on the language servers. Method and all numbers: [vs-intellij-2026-11-02.md](docs/performance/vs-intellij-2026-11-02.md) · [startup, memory and load test measurements](docs/performance/stress-2026-10-24.md).

## Documentation

| Start here | What it helps you do |
| --- | --- |
| [Getting started](docs/GETTING-STARTED.md) · [Guida in italiano](docs/QUICKSTART.it.md) | Send your first request, open a Go project and debug a handler |
| [Installation and updates](docs/INSTALL.md) | Platform requirements, updates, first launch |
| [MCP server](docs/MCP.md) · [Agent IDE control](docs/AGENT-IDE-CONTROL.md) | Connect Claude and other agents, every tool, review AI edits |
| [Code Studio](docs/CODE-STUDIO.md) | Projects, trust, tools, tests, debugger, Python, run configurations |
| [Code Studio technical reference](docs/CODE-STUDIO-REFERENCE.md) | How the IDE is built: core, language adapters, language servers, bindings |
| [Live Preview](docs/LIVE-PREVIEW.md) · [Design Mode](docs/DESIGN-MODE.md) | Run a dev server next to the code and edit it visually |
| [Live sessions](docs/LIVE-SESSION.md) | Connect requests with code, logs, SQL and messages |
| [Diagram Studio](docs/DIAGRAM-STUDIO.md) | Shapes, connectors, layout, export and file format |
| [Feature reference](docs/adomnia-feature-catalog.en.md) | Every studio and tool, including AI Assistant, Log Inspector and Power Tools |
| [Vault and local credentials](docs/VAULT.md) | How secrets are stored and locked |
| [Performance](docs/performance/stress-2026-10-24.md) · [Runtime memory](docs/performance/runtime-2026-10-25.md) | Startup, memory, gopls, load test and MCP measurements |
| [Release notes](docs/releases/v1.0.35.md) | What changed, support scope and known limits per release |
| [Troubleshooting](docs/TROUBLESHOOTING.md) · [FAQ](docs/FAQ.md) | Fix setup and workflow problems |
| [Build from source](docs/BUILD.md) · [Contributing](CONTRIBUTING.md) | Build the app and contribute |

## Feedback and contributions

[Report an issue](https://github.com/Andrea-Cavallo/adOmnia/issues) with your version, operating system and reproduction steps. Remove credentials and private data from screenshots and exports. Follow the [contribution guidelines](CONTRIBUTING.md) before opening a pull request.

[MIT license](LICENSE) · Copyright © 2026 Andrea Cavallo · [Third-party notices](NOTICE.md)
