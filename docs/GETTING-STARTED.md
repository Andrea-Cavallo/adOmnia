# Your first connected workflow

Start with API Workspace. Add Code Studio when you want to follow a request into your own service. No project is needed to call an existing API.

Documentation hub: [README.md](README.md). Install first if the app is not on the machine yet: [INSTALL.md](INSTALL.md).

## 1. Send and save a request

Create a collection in API Workspace and add a request. Choose its method, enter a URL you can reach and configure Body, Headers, Params and Auth as needed. For JSON, select the JSON body type and check the content type expected by the server.

Press **SEND**. The response shows status, elapsed time and payload. Inspect response headers and add assertions in Tests. Save the request with a useful name.

![Request and successful response](../assets/screenshots/api-workspace.png)

## 2. Reuse environments

Create an environment, add `baseUrl` with your service address and select it in the header. Use `{{baseUrl}}/api/records` instead of repeating the host in every request. The path is an example: use an endpoint that exists in your service.

Keep credentials in private variables or the vault. Review exports before sharing them. Workspace selects the collection context; Environment selects variables; Hosts selects host profiles. These controls serve different purposes.

## 3. Open and run your service

In Code Studio, use **File → Open Project** and select the service folder. A Go module (`go.mod` / `go.work`), a Java, Python, Rust, or web project, or a mixed folder is supported. Trust a folder you control to enable tools and process execution. Select the SDK or interpreter and create or select the Run configuration for the service.

Start **Run** and check its console and listening port. Point the API environment at that actual port. A connection-refused response usually means the service is stopped or the address/port does not match.

## 4. Debug the request

Set a breakpoint in the handler. Start a Debug configuration, or choose **Debug Request** from the API request actions to start or reuse a compatible session. Keep route, project and service address aligned; route detection is not guaranteed for every framework or dynamically registered endpoint.

Send the request. At a breakpoint, inspect locals, watches, frames and goroutines in Code Studio. Continue execution to obtain the response. When the route is recognized, the HANDLER strip offers **Open in Code Studio**.

![Debugger paused with variables and goroutines](../assets/screenshots/ado-debug-1.png)

## 5. Inspect what the request touched

Use the live session's logs and timeline. SQL capture and broker watching need explicit configuration; consult [Live Sessions](LIVE-SESSION.md) for supported transports and limits. Open a captured query in Database Studio to inspect it; navigation does not automatically execute the query. Open a message's topic in Broker Studio.

Save a reproduction when available to keep the request and captured evidence together. Review the exported files and remove sensitive data before sharing.

## 6. Load-test the same request

When a single Send looks right, open **Load test** on that request. The [Performance Lab](PERFORMANCE-LAB.md) starts with a Smoke preset, then Average load, Stress, Spike, Soak, or a custom plan. Warm-up requests are excluded from p95 and the SLO gates.

## 7. Work with multiple projects

Open another project from the project selector. Switch between open projects or use Open Project in New Window. Save or discard dirty files before transferring a project. The windows belong to the same adOmnia application; API Workspace and supporting studios remain connected to its backend.

The main IDE remembers its last selected project per workspace. Detached project windows keep their own project.

## AI agents and reviewing their changes

Keep the project open in the desktop, authorize its tools, and configure an external MCP client with `adomnia mcp "<project folder>" --write` (on Windows the executable is `adomnia.exe`). The `ide_*` tools use the open IDE session for source navigation, tests, debugger inspection and control, recent logs and read-only SQL queries. External agents bracket edits with `ide_review_begin` and `ide_review_end`; built-in agents already capture their turns. In **Review agent changes**, select line numbers (Shift+click for a range), or **Load functions**, then accept or reject the selection. [Setup, complete tool list and limits](AGENT-IDE-CONTROL.md) · [MCP server](MCP.md).

## When something does not work

| Symptom | Check |
| --- | --- |
| Connection refused | Service running, listening port, URL and selected environment |
| Breakpoint never stops | Debug configuration, correct handler/project, executable and request route |
| No HANDLER link | Project loaded, supported route detected, method/path match |
| No SQL/messages | Capture/watch enabled, supported connection, service emits the required evidence |
| Tools unavailable | Project trust, SDK or interpreter, and the optional language server / debugger |

[Watch the demo](https://www.youtube.com/watch?v=tefwLUadRr8) · [Code Studio](CODE-STUDIO.md) · [Performance Lab](PERFORMANCE-LAB.md) · [Troubleshooting](TROUBLESHOOTING.md)
