# adOmnia MCP server

adOmnia ships its own MCP server inside the same executable: `adomnia mcp`. There is nothing extra to install or download, and nothing leaves your machine. The agent starts the executable as a local stdio process.

[Documentation hub](README.md) · [Agent IDE control](AGENT-IDE-CONTROL.md) · [Performance Lab](PERFORMANCE-LAB.md)

With the adOmnia app open, much of what the agent does shows up in the app as it happens: a Kafka connection prepared in Broker Studio, a load test running in the Performance Lab, a file opened in Code Studio, a review of the agent's changes.

## Agents inside adOmnia

**Workspace → Agents** starts the agent CLIs you already have, each in its own terminal with its folder, model and permissions. adOmnia never changes the agent's own configuration.

Claude Code, Codex, OpenCode, Pi and the other CLIs that accept a per-session MCP configuration are connected automatically. The others read MCP servers only from their own configuration: add adOmnia once, as described below.

## Connect an agent

The quickest way: **Set up MCP**, offered once on a new installation and always in **Settings → Agents (MCP)**.

1. It finds Claude Code, Claude Desktop, Cursor, Windsurf, VS Code, Codex and OpenCode, and shows the change planned for each file.
2. **Install and configure** adds or updates only the adOmnia entry of the clients you choose; the other servers and settings are not touched. Claude Code and Codex can also be installed, with the command shown (winget or Homebrew).
3. It then starts the configured server, reads its tools and opens API Core as a read-only test view. A failed step shows its reason with **Retry** and **Manual instructions**.

Each changed file is copied first in the `mcp-setup` folder of adOmnia's data (last 10 per client; a copy can hold the credentials of your other servers). **Restore configuration** puts the adOmnia entry back as it was and keeps later edits. Running the guide again changes nothing that is already right. adOmnia does not edit a file with comments or invalid JSON: use the manual texts.

The same page shows the configuration for Claude Code, Claude Desktop, Cursor, VS Code, Codex and OpenCode, already pointing at your executable, with a Copy button.

By hand, replace the path with the one of your `adomnia.exe` (or `adomnia` on macOS/Linux):

**Claude Code**

```bash
claude mcp add adomnia --scope user -- "C:\Tools\adOmnia\adomnia.exe" mcp --write
```

**Claude Desktop, Cursor, Windsurf, Cline** (`claude_desktop_config.json`, `~/.cursor/mcp.json`…)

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

**VS Code** (`.vscode/mcp.json`): same entry under `"servers"` instead of `"mcpServers"`.

**Codex CLI** (`~/.codex/config.toml`)

```toml
[mcp_servers.adomnia]
command = 'C:\Tools\adOmnia\adomnia.exe'
args = ["mcp", "--write"]
```

### Arguments

| Argument | Effect |
|---|---|
| `[folder]` | Default collection folder (a folder containing `collection.json`). |
| `--workspace <folder>` | Project root for the `workspace_*`, `osgi_*`, `flow_*`, `project_*` and `ide_*` tools. Defaults to the collection folder. |
| `--write` | Lets the agent change things: requests and environments, workspace files, Broker Studio profiles, and start tests, debuggers, builds and database queries. Also needed to prepare or run load tests, produce Kafka messages and create topics. Without it the agent mostly reads. `ADOMNIA_MCP_WRITE=1` does the same. |
| `--read-only` | Refuses changes even when `--write` or `ADOMNIA_MCP_WRITE=1` is present. |

## What the agent can do

| Area | Tools |
|---|---|
| Collections | `collection_list_requests`, `collection_get_request`, `collection_upsert_request`, `collection_set_request_scripts` (pre, post and tests scripts, also the Performance Lab setup), `collection_delete_request`, `collection_list_environments`, `collection_upsert_environment`, `collection_delete_environment`, `collection_run`, `collection_create_from_code`, `project_list_routes` |
| Open app (workspace) | `app_import_workspace`: loads a `.adomnia` file into the open app. Collections and flows are merged by id or name; environments are merged by name, or with `replaceEnvironments` they replace all of the app's environments (the old ones are deleted). Older files with `variables` as a flat map are converted. |
| Open app (single items) | `app_open_view` (shows a module of the open app, read-only), `app_upsert_request` (creates or replaces a request in a collection of the app), `database_prepare` (adds a Database Studio connection; credentials are refused, you type the password in the app). The last two need `--write`. |
| Docker (read-only) | `docker_containers`, `docker_labs`, `docker_lab_logs` |
| Mock server | `mock_start`, `mock_status`, `mock_hits`, `mock_clear_hits`, `mock_stop` |
| Load tests | `loadtest_prepare`, `loadtest_presets`, `loadtest_list`, `stress_run`, `collection_benchmark`, `performance_report`, `app_startup_time` |
| Kafka / Broker Studio | `kafka_test_connection`, `kafka_topics`, `kafka_create_topics`, `kafka_produce`, `kafka_browse`, `kafka_load_test`, `broker_prepare`, `broker_save` |
| Build and dependencies | `project_build_plan`, `project_build`, `project_scan_dependencies` (known vulnerabilities in go.mod, pom.xml, Gradle, Cargo.toml and Python manifests, with a Markdown report; starts no process, only package names and versions leave the machine) |
| Workspace files | `workspace_overview`, `workspace_list_files`, `workspace_find_files`, `workspace_read_file`, `workspace_write_file` |
| Code flows | `flow_discover`, `flow_trace`, `flow_explain`, `flow_find_paths`, `flow_impact`, `flow_runtime` |
| Diagrams | `diagram_create`, `diagram_from_markdown`, `diagram_shapes`, `diagram_find_entity`, `diagram_workspace_overview` |
| OSGi / Eclipse PDE | `osgi_workspace`, `osgi_bundles`, `osgi_bundle`, `osgi_search`, `osgi_impact`, `osgi_diagnose`, `osgi_resolve`, `osgi_target`, `osgi_set_target`, `osgi_manifest_set`, `osgi_manifest_requirement`, `osgi_import_plugins`, `osgi_add_target_jars`, `osgi_runtime*` |
| Code Studio (app open) | `ide_status`, `ide_open_file`, `ide_test_start`, `ide_test_status`, `ide_debug_start`, `ide_debug`, `ide_logs`, `ide_database_connections`, `ide_database_query`, `ide_review_begin`, `ide_review_end` — see [AGENT-IDE-CONTROL.md](AGENT-IDE-CONTROL.md) |

Prompts (ready-made tasks the client can offer): `test_endpoint`, `mock_dependency`, `configure_environment`, `create_collection_from_code`, `run_collection_report`.

### Kafka from an agent

Tell the agent, for example: *"In adOmnia, connect to `broker.example.com:9093` with TLS using `certs/ca.pem`, `certs/client.pem` and `certs/client.key`, create the topics orders, payments, refunds, invoices and audit with these formats, and test the connection."* The agent:

1. checks the cluster with `kafka_test_connection` (TLS with the CA and client PEM files, SASL PLAIN/SCRAM);
2. creates the topics with `kafka_create_topics` (partitions, replication, configs; an existing topic is reported, not overwritten);
3. calls `broker_prepare`: Broker Studio opens with the connection filled in and one message format per topic in **Publish → Topic format…**, **not saved**;
4. when you say *"save it"*, calls `broker_save`: the connection becomes a Broker Studio profile. Passwords go to the Vault, as for a connection saved by hand. Saving again under the same name updates it.

PEM paths may be relative to the MCP workspace; they are stored as absolute paths, read by adOmnia when it connects, and never copied.

### Load tests you watch live

`stress_run` runs in the open adOmnia app when there is one: a Performance Lab tab opens and shows the run live (VUs, RPS, p95, errors). **Stop** in the app stops it for the agent too, and the result lands in the history. The agent receives the same result it gets without the app. With the app closed, or with `"inApp": false`, the test runs inside the MCP process.

## Verify what your agent wrote

Your agent writes the code; adOmnia checks that it works. Five steps with Claude Code:

1. **Install adOmnia** (`winget install AndreaCavallo.adOmnia`, `brew install --cask andrea-cavallo/tap/adomnia`, or the [release page](https://github.com/Andrea-Cavallo/adOmnia/releases/latest)) and open it once.
2. **Connect it**: **Settings → Agents (MCP)** → **Set up MCP**, or by hand:

   ```bash
   claude mcp add adomnia --scope user -- "C:\Tools\adOmnia\adomnia.exe" mcp --write
   ```

3. **Open the project** in adOmnia's Code Studio and trust the folder, so the agent can start tests and the debugger you watch.
4. **Ask the agent to verify**, in its own words or with one of the prompts below.
5. **Read the result** in the agent's reply and in the app: the collection run, the test run, the debugger stopped in the handler, the review of its changes.

Prompts that work well:

> Verify with adOmnia that the endpoint you just wrote works: list the routes of this project, create a collection with a `dev` environment where `baseUrl=http://localhost:8080`, run it and fix what fails.

> Start the service under the adOmnia debugger, send `POST /orders`, and tell me the value of `order` when it stops in the handler.

> Scan this project's dependencies with adOmnia and update the ones with a known fix.

> Before you edit anything, call `ide_review_begin`; when you are done call `ide_review_end`, so I can review your diff in adOmnia.

> Run the collection with adOmnia with `report: true` and `project` set to this folder, and put the Markdown report in the pull request description.

### A report for the pull request

`collection_run` with `"report": true` returns, next to the results, a Markdown report: every request with its status, time and failure message, and a closing **Verified with adOmnia** line. Add `"project": "<folder>"` and the report also lists the project's vulnerable dependencies (the same scan as `project_scan_dependencies`, as a short table). Query strings are dropped from the URLs, since tokens hide there.

The same report, without the agent:

- CI or terminal: `adomnia run <collection-folder> --reporter markdown --out verification.md`.
- In the app: **Copy for PR** in the response bar copies the request, status, time and every assertion and script test.

The tools behind them: `project_list_routes`, `collection_create_from_code`, `collection_run`, `ide_debug_start` and `ide_debug`, `ide_test_start`, `project_scan_dependencies`, `ide_review_begin` / `ide_review_end`.

### GitHub Copilot

- **VS Code (agent mode):** **Set up MCP** writes the entry, or add it to `.vscode/mcp.json` under `"servers"` (see above). Open Copilot Chat in **Agent** mode and check that the adOmnia tools are enabled in the tools picker.
- **Copilot CLI:** add to `~/.copilot/mcp-config.json`:

  ```json
  {
    "mcpServers": {
      "adomnia": {
        "type": "local",
        "command": "C:\\Tools\\adOmnia\\adomnia.exe",
        "args": ["mcp", "--write"],
        "tools": ["*"]
      }
    }
  }
  ```

### OpenCode

**Set up MCP** writes the entry, or merge this into `~/.config/opencode/opencode.json`:

```json
{
  "mcp": {
    "adomnia": {
      "type": "local",
      "command": ["C:\\Tools\\adOmnia\\adomnia.exe", "mcp", "--write"],
      "enabled": true
    }
  }
}
```

OpenCode started from **Workspace → Agents** is connected automatically.

## Safety

- Everything is local: the agent talks to an executable on this machine, and the executable talks to the open app only through a loopback channel that needs a token.
- Secrets in requests and environments are masked in every reply.
- Without `--write` the agent cannot change your data, start processes, run load tests or write to Kafka. `collection_run` and `collection_benchmark` still send the requests of a collection.
- Replacing all environments (`replaceEnvironments`) waits for your confirmation in the app.
- Code Studio tools follow the project's AI policy and tool authorization (an untrusted project starts nothing).
- Several open adOmnia apps: the app tools refuse to guess and ask you to close the extra one.

## MCP Registry

Every stable release publishes adOmnia to the official MCP Registry as `io.github.Andrea-Cavallo/adomnia`, with no extra step:

1. The release build (`Build Desktop Artifacts` on a `v*` tag, or the manual `Release` workflow) packs `adomnia-<version>.mcpb` (`build/mcpb/manifest.json` with the Windows, Linux and macOS binaries, started as `adomnia mcp`) and attaches it to the GitHub release.
2. The `mcp-registry` job takes the SHA-256 of the published bundle, fills `server.json` (version, download URL, hash) and runs `mcp-publisher publish` with GitHub OIDC login (no secret).

Pre-releases (`-rc`, `-beta`, `-alpha`) are not published to the registry. If the registry is unavailable, re-run only the failed `mcp-registry` job. The committed `server.json` holds placeholders: CI writes the real values.

## Agents started by the Agent Workspace

The Agent Workspace (Workspace › Agents) adds two options to `adomnia mcp`:

- `--compact` lists only the essential tools (files, project, collections, Kafka, saved databases): agents with a local model get it by themselves, because the full list does not fit a small context.
- `--deny=api+kafka` hides and refuses the tools that send API requests or generate load (`api`) and those that publish or create topics on Kafka (`kafka`), even with `--write`. An unknown group stops the server at startup.
- `--agent=<session>.<agent>` reports each tool call, with secrets masked, to the running desktop app. Calls never wait for it; events the app missed are sent again and the tool is not run a second time.

`workspace_write_file` refuses to overwrite a file that changed after this agent read it, and returns the differences: read the file again and recompute the change. Edits made with an agent's own tools do not go through this check.
