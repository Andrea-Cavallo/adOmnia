# adOmnia documentation

Start here. This page lists every published guide so you can find a workflow, a studio, or a contributor rule in a few seconds.

adOmnia is a local-first desktop Multi-IDE: one window for **testing, verifying, and understanding** code — APIs, load tests, Kafka, databases, diagrams, Live Preview, and Code Studio — without juggling a pile of disconnected tools. Product site: [https://www.adomnia-dev.com/](https://www.adomnia-dev.com/).

## Start using adOmnia

| Guide | Use it when you want to |
| --- | --- |
| [Getting started](GETTING-STARTED.md) | Send a request, open a project, and debug a handler |
| [Quick start in Italian](QUICKSTART.it.md) | The same first workflow, in Italian |
| [Install and updates](INSTALL.md) | Download, first launch, in-app updates, install scripts |
| [Troubleshooting](TROUBLESHOOTING.md) | Fix startup, update, Code Studio, database, and load-test problems |
| [FAQ](FAQ.md) | Short answers on privacy, downloads, imports, and secrets |
| [Feature catalog](adomnia-feature-catalog.en.md) | Every studio and tool, module by module |

## User guides

| Guide | What it covers |
| --- | --- |
| [Code Studio](CODE-STUDIO.md) | Open, trust, edit, run, test, and debug a project |
| [SSH Studio](SSH-STUDIO.md) | Terminals, files and tunnels of a server on one SSH connection |
| [Remote SSH](REMOTE-SSH.md) | Work on a folder that lives on a Linux server: connect, verify the host key, trust it, update and remove the helper |
| [Live sessions](LIVE-SESSION.md) | Connect a request to code, logs, SQL, and messages |
| [Performance Lab](PERFORMANCE-LAB.md) | Load-test an API: presets, virtual users, SLOs, baselines, pprof |
| [Database connections](DATABASE-CONNECTIONS.md) | Engines, credentials, SSH tunnels, TLS, read-only and Safe Mode |
| [Redis in Database Studio](DATABASE-REDIS.md) | Redis connections, key explorer, JSON commands |
| [Diagram Studio](DIAGRAM-STUDIO.md) | Shapes, connectors, layout, export, file format |
| [Live Preview](LIVE-PREVIEW.md) | Run a web project next to the code |
| [Design Mode](DESIGN-MODE.md) | Edit a React preview visually |
| [Agent Workspace](AGENT-WORKSPACE.md) | Several coding agents on one project: sessions, permissions, following operations, with a complete example. |
| [MCP server](MCP.md) | Connect Claude, Cursor, VS Code, Codex, and other agents |
| [Agent IDE control](AGENT-IDE-CONTROL.md) | Let an agent drive Code Studio and review its edits |
| [Vault and local credentials](VAULT.md) | How secrets are stored, unlocked, and locked |
| [SOAP, WS-Security and mTLS](ENTERPRISE.md) | From WSDL to a signed call, client certificates, honest comparison with SoapUI, Postman and Bruno |
| [PSD2 / Berlin Group](PSD2.md) | QWAC/QSEAL certificates and signed banking requests |
| [Language capability matrix](LANGUAGE-CAPABILITY-MATRIX.md) | What each Code Studio language can run, test, and debug |
| [Eclipse RCP / PDE](RCP-PDE.md) | Target platforms, bundles, p2, and export |
| [Local LLM chat](LOCAL-LLM.md) | Loopback models such as Ollama or LM Studio |
| [Pi agent](PI-AGENT.md) | Pi in the Code Studio AI hub |
| [Plugin system](PLUGINS.md) | Install and write plugins: skins, web views, commands, capabilities, bridge API |

## Build, contribute, and architecture

| Guide | What it covers |
| --- | --- |
| [Build from source](BUILD.md) | Go, Node.js, Wails 3, native packages, release metadata |
| [Architecture](ARCHITECTURE.md) | Frontend, Wails bindings, Go services, local storage |
| [Code Studio technical reference](CODE-STUDIO-REFERENCE.md) | IDE platform, adapters, bindings, invariants |
| [Remote SSH technical reference](REMOTE-SSH-REFERENCE.md) | Helper protocol, allowlist, trust boundaries, storage, compatibility |
| [IDE package rules](architecture/ide-package-rules.md) | Where Code Studio code belongs; how to add a language |
| [Go coding rules](architecture/go-coding-rules.md) | Rules for Go changes in this repository |
| [Modular workspace](architecture/modular-workspace.md) | Detachable tool windows and layout |
| [JSON marshaling](JSON-V2.md) | `encoding/json/v2` and the remaining v1 seams |
| [Quality toolchain](QUALITY.md) | Lint, vulnerability, and security scans for this repo |
| [Managing dependencies](DEPENDENCIES.md) | How project dependencies are selected, obtained, and tracked |
| [Governance and maintainers](GOVERNANCE.md) | Project members, their responsibilities, and access |
| [Product soul](SOUL.md) | Why adOmnia exists and how it should feel |
| [Branding](BRANDING.md) | App mark, icons, and generated artwork |
| [Desktop acceptance](ACCEPTANCE-DESKTOP.md) | Manual checks that decide a desktop release |
| [Open issues](ISSUES.md) | Current gaps and the public work queue |
| [Roadmap fixes](ROADMAP-FIXES.md) | Post-release fix targets |
| [Release process](RELEASE.md) | How versions, notes, and artifacts are published |

Root files that sit next to this hub: [README](../README.md), [CONTRIBUTING](../CONTRIBUTING.md), [SUPPORT](../SUPPORT.md), [SECURITY](../.github/SECURITY.md), [CHANGELOG](../CHANGELOG.md).

## Performance measurements

These pages measure **adOmnia itself** (startup, memory, gopls, typing). They are not the Performance Lab how-to.

| Record | Topic |
| --- | --- |
| [Startup and runtime internals](PERFORMANCE.md) | Loading strategy, native scenario protocol, gopls budgets |
| [vs IntelliJ IDEA](performance/vs-intellij-2026-11-02.md) | Ready-to-work time, CPU, and RAM on this repository |
| [Stress measurements](performance/stress-2026-10-24.md) | Startup, memory, and load-test numbers |
| [Runtime memory](performance/runtime-2026-10-25.md) | Process tree and MCP cold start |
| [Performance Lab UI checkpoint](verification/performance-lab-2026-11-28.md) | Dated UI verification note |

Other dated reports sit next to those files, including [input latency](performance/input-latency-2026-11-04.md), [resource diagnostics](performance/resources-2026-10-19.md), and [gopls memory](performance/gopls-multi-2026-10-25.md).

## Release notes

The latest notes are [v1.0.41](releases/v1.0.41.md). Older notes, starting at [v1.0.0](releases/v1.0.0.md), are summarized in [RELEASE.md](RELEASE.md) and [CHANGELOG.md](../CHANGELOG.md). Historical notes are kept as published.

## Published `mds/` notes

Most `mds/*` paths named in older notes are **local planning files** that a clone does not contain. The files below **are** in this repository. They are engineering notes, not the first place to learn a workflow. User-facing how-tos live in `docs/`.

| Note | Role |
| --- | --- |
| [mds/README.md](../mds/README.md) | Index of the published notes |
| [Load testing engine](../mds/LOAD-TESTING.md) | Design and delivery record for the Go load-test engine |
| [Database Studio engines](../mds/DATABASE-STUDIO-ENGINES.md) | Engine registry, value fidelity, SQL Server / Oracle / Cassandra / Elasticsearch |
| [MongoDB Explorer](../mds/MONGODB-EXPLORER.md) | Explorer gap analysis and delivered work |
| [Debug scenarios](../mds/DEBUG-SCENARIO.md) | One-click replay of a Debug Request |
| [Apache Camel](../mds/APACHE-CAMEL.md) | Camel support status and plan |
| [Smart Split workspace](../mds/SMART-SPLIT-WORKSPACE.md) | Split-view product goal |
| [Code Studio IDE: first block](../mds/CODE-STUDIO-TEMPLATES-UNDO.md) | Live templates and workspace Undo |

Do not move these files: existing docs, release notes, and the link checker already resolve `mds/` paths. New user guides belong in `docs/` and should be added to the tables above.

## Localized READMEs

- [Español](../README.es-ES.md)
- [日本語](../README.ja.md)
- [简体中文](../README.zh-CN.md)
- [Guida in italiano](QUICKSTART.it.md)
