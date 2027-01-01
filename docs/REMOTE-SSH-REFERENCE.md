# Remote SSH — technical reference

Architecture, wire protocol, trust boundaries, dependencies and compatibility of the Remote SSH workspace. The
user guide is [REMOTE-SSH.md](REMOTE-SSH.md); Code Studio as a whole is [CODE-STUDIO-REFERENCE.md](CODE-STUDIO-REFERENCE.md).

## Shape of the feature

`internal/codestudio` has no Wails dependency and cross-compiles for Linux. Its `Service` already runs `gopls`,
Delve, PTYs, Git, search, watchers and run/test on Linux. Remote SSH therefore reuses that service on the server
instead of re-implementing it over a file-system RPC.

| Piece | Package | Role |
| --- | --- | --- |
| Helper | `cmd/adomnia-remote` | Headless `codestudio.Service` with an in-memory store, served over SSH stdio |
| Server side | `internal/remotessh` | Frame protocol (`protocol`), allowlisted dispatcher, helper `Serve`, browse, Git and tool helpers, port tunnel mux |
| Desktop side | `internal/remotessh/client` | System OpenSSH transport, host-key verification, bootstrap and install, connection lifecycle, RPC client, tunnels, profiles |
| Embedded helper | `internal/remotessh/helperbin` | Both Linux helpers and the digest manifest, `go:embed` in the desktop executable |
| Bindings | `remote_ssh_bindings.go` | Thin Wails facade (`RemoteSSH`); logic stays in `internal/remotessh/client` |
| Frontend | `frontend/src/stores/codeStudioRemoteSSH.ts`, `frontend/src/components/code-studio/CodeStudioRemote*.tsx` | Connection store, dialog, prompt, indicator, ports panel, tools |

The helper does not link Wails or `internal/remotessh/client`; the desktop does not import `internal/codestudio`
methods to simulate a remote project. Nothing mounts, copies, clones or syncs the project, and there is no local
fallback for a remote session: a tool missing on the server is an error.

### Sessions and routing

- Session ids are `ssh~<connectionId>~<remoteSessionId>`. Workspace identity is the profile, user, port, verified
  host key and the canonical remote root — not the path alone, so the same path on two servers is two projects.
- `frontend/scripts/generate-goide-remote-proxy.mjs` runs after `wails3 generate bindings` and generates
  `frontend/src/lib/code-studio/goideRemoteProxy.generated.ts`, with no hand edits to generated files. A Vite plugin
  (`goide-remote-proxy`) redirects the GoIDE binding modules through it in development and in the production bundle.
  A call whose session id (first argument or `sessionId` field) is a remote session id goes to
  `RemoteSSH.Invoke(method, args)`; everything else takes the unchanged local path.
- `RemoteSSH.Invoke` maps the binding name to a `codestudio.Service` method through the allowlist
  (`remotessh.SessionMethods`, `remotessh.ServiceNames`) and refuses the rest before the wire.
- Git panel repository calls are routed by path (`ssh~<conn>~<session>:/path`) through
  `gitsyncRemoteProxy.generated.ts`; `RepoGit` is the allowlisted helper entry.
- Editor models use `adomnia-ssh://<connectionId>/<posix path>`. `gopls` inside the helper keeps plain
  `file:///posix/path` URIs, because it runs on the server: only the model ↔ path mapping happens on the desktop.
- Helper events are re-emitted as `code-studio:event` with the session id rewritten. Events carrying a connection
  generation other than the current one are dropped.

## Wire protocol (`internal/remotessh/protocol`)

Version 1, documented in code and enforced in `frame.go`.

- **Framing**: a four-byte unsigned big-endian body length followed by UTF-8 JSON (`encoding/json/v2`). The body
  length must be `1..50,331,648` bytes (48 MiB, the largest 16 MiB document after JSON escaping) and is checked
  before the body is allocated. An oversized outgoing frame is refused before any byte is written
  (`ErrFrameTooLarge`): a response becomes a `too_large` error, an event is dropped, the connection stays up.
- **Envelope**: `version`, `kind`, `id`, `sessionId`, `generation`, `method`, `payload`. Unknown versions and kinds
  are rejected. The handshake is mandatory first; its non-zero generation is fixed for the connection and a
  mismatch closes it.
- **Kinds**: `handshake`, `request`, `response`, `error`, `event`, `chunk` (reserved), `cancel`, `close`, `ping`.
  `ping` has no answer: the desktop writes at least one frame every `PingInterval` (15 s) so the helper can tell a
  silent link from a busy one.
- **Payloads**: handshake = `protocol.Hello` (helper version, protocol version, `maxFrameSize`, `maxPending`);
  request = `protocol.Call` (positional JSON arguments decoded into the method's Go types); response = the method's
  typed result; error = `protocol.Failure` (`code`, `message`); event = `codestudio.EventEnvelope`. Nil slices
  encode as `[]`.
- **Flow control**: the helper runs at most `MaxPending` (64) requests at once; more are refused with
  `request_limit`, never queued. The desktop keeps at most half of that (`client.maxInFlight`) in flight, so eight
  busy terminals cannot starve the editor. Missing or duplicate ids are refused. Writes serialize and apply direct
  backpressure; there is no event or chunk queue.
- **Parts**: a request or response over 64 KiB that carries a file (`splitMethods`) travels as binary bodies (first byte 1: frame number, last flag, data;
  first byte 2: credit), so small frames pass between them. At most 512 KiB are on their way without credit. Each end
  splits only if the other announced `parts` in its `Hello`. Every other frame stays whole and in order.
- **Saves**: `SaveDocument` answers `contentAsSent` instead of the text when the file holds exactly what was sent; the
  desktop puts the text back. ssh runs with `Compression=yes`.
- **Cancellation**: a cancel targets a request id in the current generation; unknown or completed ids are ignored.
  Active requests receive `cancelled`; synchronous `Service` file calls that already run finish internally
  (cancellation does not undo a save). Streaming and process methods connect cancellation to their job owner.
- **Shutdown**: EOF/close cancels calls, joins workers, then shuts the service down. A helper that receives nothing
  for `silenceLimit` (60 s, four ping intervals) ends by itself, so runs and terminals do not survive a dead
  network. Signal handlers make a killed helper look like a closed channel. A large save on a slow link restarts
  the silence timer at every byte.
- **Helper output**: stdout carries only frames; diagnostics go to stderr; `--version` prints
  `adomnia-remote <version> protocol 1`. The helper is started over `ssh -T` (no PTY).

### Tunnel streams and routed requests

`internal/remotessh/tunnel` multiplexes TCP streams as `chunk` frames, each with a 256 KiB window. `open` reaches a
loopback port of the server (forwarded ports); `dial` reaches any host the server can (`client.Manager.Dial`). Only the
helper dials: a server can never reach a port of the desktop. A `Stream` is a `net.Conn` with deadlines.

`internal/netroute` holds the one active route. `RemoteSSH.RouteRequests(connectionId)` sets it, `remote-ssh:route`
reports it, and `httpexec`, `ws`, `sse`, `grpc`, `kafka`, `broker` and `nettools` dial through `netroute.Dialer`. A new
client that the user points at a server must do the same; `internal/netroute/clients_test.go` lists them all. A route
whose connection is lost returns `netroute.ErrUnavailable`: there is no fallback to this computer.

### Allowlisted dispatcher

`remotessh.NewDispatcher` binds a fixed table by name — `SessionMethods`, `helperMethods`
(`GetCapabilities`, `ListSessions`, `OpenProject`, `RestoreRunConfigurations`), `BrowseDirectory` and the toolbox
methods (`RepoGit`, `VCSStatus`, `SetToolAuthorization`, `ConfigureServerTools`, `DetectServerTools`) — never the
whole exported method set of `Service`. Any other name, `ConfigureToolchainStorage` included, returns a typed
`unsupported` error, and the desktop refuses it before the wire. Positional arguments are validated before the
call. `needsToolchain` marks the methods that need the server's GOPATH/GOROOT/module cache, so toolchain changes are
re-applied to a running helper.

`SessionMethods` covers: files and explorer ops (root enforced on the server by `os.Root`-backed file ops),
session view and recovery listing, search (`StartProjectSearch`, `CancelProjectSearch`, `SearchProject`), terminals
and their authorization (`SetToolAuthorization`, `OpenTerminal`, …), tool detection and consent-gated installs
(`InstallGopls`, `InstallDelve`, `InstallToolchain`, …), run/build/test and run configurations, breakpoints,
Delve debugger methods, `gopls` methods, refactorings that only compute a change (`PrepareRename`, `Rename`,
`ChangeSignature`, `MoveSymbol`), Git (`VCS*`, `RepoGit`) and `CloseSession`/`HasActiveRuns`.

## Trust boundaries

| Boundary | Decision | Enforced by |
| --- | --- | --- |
| Host trust | A new or changed host key needs explicit confirmation | `StrictHostKeyChecking=yes` on every command; probe with an empty temporary `known_hosts`, all auth methods disabled, `StrictHostKeyChecking=accept-new` into that temp file only; exactly the probed line appended to the user `known_hosts`; changed key blocked before the helper starts. The probe is a connection of its own, so its result is cached per `user@host:port` for the life of the app: a key that changed under the cache is still refused by `StrictHostKeyChecking` on the next command, and the desktop then probes again so the message names the key the server now presents |
| Requests from the server | Off until the user picks a server in the *Requests* selector; needs no folder trust, as it runs nothing | `RemoteSSH.RouteRequests`; the helper dials with the rights of the Linux user, and `AllowTcpForwarding no` does not stop it (nor would it stop a shell) |
| Sign-in | Secrets exist only in memory, for one sign-in | `SSH_ASKPASS` is the desktop executable itself; the askpass process talks to the desktop over `127.0.0.1` with a single-use token; answers never enter argv, environment, logs, profiles or events; questions are sanitized before display |
| Project trust | Decided on the desktop with host and root, independent of host trust | Stored in `trusted.json` per connection id + root, pushed to the helper with `SetToolAuthorization`; credentials, terminals, tools, `gopls`, Delve and Git refuse an untrusted folder |
| Root confinement | The root limits file APIs only | Server-side `EnsureWithin` and `os.Root`-backed operations, symlinks included. Terminals and authorized tools run with the Linux user's rights and are not confined to the root |
| Server credentials | The server uses its own keys | `ForwardAgent=no` always, whatever `ssh_config` says; token operations (pull requests, host tokens) are not routed; Git never prompts |
| Secrets in logs | Diagnostics are masked before they are kept | `internal/remotessh/client` scrubs password/token/authorization/URL-userinfo patterns and `airedact` matches before a line is stored or saved |

Transport options (`internal/remotessh/client/transport.go`): `-T`, `ForwardAgent=no`, `BatchMode=yes|no` (no when
an asker is attached), `ConnectTimeout=15` (300 through a bastion), `ServerAliveInterval=15`,
`ServerAliveCountMax=3`, `LogLevel=INFO`, `StrictHostKeyChecking=yes`, destination after `--`. The command is always
`sh -c '<quoted script>'`, so the user's login shell does not matter. ProxyJump/ProxyCommand are taken from the
user's `ssh_config` via `ssh -G` and flagged as proxied. Profiles are validated against option-like values
(`-`-leading, whitespace, control characters).

## Desktop storage and helper install

Profiles, recents, trust and per-project remote state live under `<dataDir>/remote-ssh` (`%APPDATA%\adomnia\remote-ssh`
on Windows, `~/.config/adomnia/remote-ssh` elsewhere), as separate JSON files: `profiles.json`, `recents.json`, `trusted.json`, `run-configurations.json`
(without secret values), `breakpoints.json`. None of them holds a secret or a key.

On the server:

- `~/.adomnia-server/<version>-<sha12>/adomnia-remote` — one directory per build, mode `0700`, directory mode `0700`.
- Install script: `mktemp` a hidden `.partial.*` in the version directory, stream the helper over stdin, check
  SHA-256, `chmod 700`, hard-link (`ln`) into place — `ln` never replaces a running binary, so concurrent installs
  are safe and a killed transfer leaves only a non-executable partial file. `.partial.*` older than 30 minutes are
  cleaned. The installed binary is then run with `--version` to prove it executes (`noexec` and missing-loader
  errors map to distinct exit codes and messages: not writable, write, digest, link, noexec, run).
- `~/.adomnia-server` and the version directory are `chmod 700`; no `sudo`, no download on the server.
- Embedded helpers (`internal/remotessh/helperbin`): `wails3 task remote-ssh:build` builds `linux/amd64` and
  `linux/arm64` with `CGO_ENABLED=0 -trimpath -ldflags '-s -w'`, writes `bin/remote-ssh/manifest.json`, and
  `remote-ssh:manifest` copies the binaries and manifest into `internal/remotessh/helperbin/helpers` (gitignored)
  so the desktop build embeds them. The manifest digest is verified before any byte is sent; a present but corrupt
  embedded manifest is an error, never a silent fallback to disk. Dev and test builds without embedded helpers fall
  back to `bin/remote-ssh`.
- `~/.adomnia-server/bin/adomnia` — symbolic link to the helper, renewed in one step when a helper starts. Started with
  that name the helper runs `internal/adomniacli` instead of the frame protocol, so there is no second binary to send.
- Toolchains (`InstallToolchain`) go to `~/.adomnia-server/toolchains`; `gopls` and Delve (`go install`) to
  `~/.adomnia-server/tools`. Only after the user confirms the command.
- Update: a new desktop build embeds a new helper version, installed next to the old one; the old one is kept until
  unused. `RemoveInactiveHelpers` lists and removes validated version directories under `~/.adomnia-server`, keeping
  the active connection's helper and the current bundle; other entries there (for example `toolchains/`) never match
  and are never touched.

## Privacy of remote content (P5.4 review)

The rule: **nothing of a server's source is written to this computer's disk, and nothing of it is sent to a third
party.** What the desktop keeps about a remote folder is paths and settings (the five JSON files above). Verified
per subsystem:

| Subsystem | Where it runs for a remote session | Result |
| --- | --- | --- |
| Documents, explorer, save | helper (`codestudio.Service` on a `MemoryStore`) | no desktop persistence is configured in the helper; nothing of the project is written outside the project itself |
| Crash recovery of dirty buffers | nowhere | `RememberBuffer`/`ForgetBuffer` are not allowlisted, and the editor skips them for `ssh~` sessions: unsaved remote text lives in the editor only, so a crash of the app loses it |
| Local file history | nowhere | not allowlisted; **Local File History…** is disabled with its reason and the explorer does not offer it |
| Quick Open / file index, analysis, dependency-graph and search caches | helper, in memory | names only, rebuilt per connection, never on the desktop disk |
| Workspace graph store (`<dataDir>/goide/graphs`) | not built | `WorkspaceGraph` is not allowlisted; the store is configured on the desktop `Service` only, which has no remote session |
| AI assistants, inline completion (Copilot), commit-message drafting, agent review, agent tasks, MCP-driven edits | not available | the side pane states the reason, the completion provider returns nothing for `ssh~` documents, and the panes work on folders of this computer only |
| Agent bridge and MCP (`ide_*`) | desktop sessions only | the router resolves a request's project against `Service.ListSessions()`, which never contains a remote session, so an external agent cannot name or read a remote project; `ide_database_query` resolves the session before the query |
| Create Gist, Reveal in File Explorer | not available | removed from the explorer menu of a remote project (they would upload or look for the file on this computer) |
| Crash reports / telemetry | none exist | adOmnia sends no crash report and no telemetry; `runtime.lock` records a heartbeat (PID, times) and no content |
| Logs | desktop, scrubbed | states, phases and ssh diagnostics; secrets scrubbed (P5.3), exported only when the user presses *Save logs…* |

Consequence worth knowing: because no copy is kept, **unsaved changes in a remote file are lost if adOmnia or the
connection dies**. The editor keeps them while it is running (including through a Reconnect), and a save with no
verified outcome keeps its text until the next save, but nothing survives a crash of the app.

## Dependencies

| Dependency | Where | Notes |
| --- | --- | --- |
| System OpenSSH (`ssh`, `ssh-keygen`) | Desktop | Never bundled. `ssh -V` must report OpenSSH; `SSH_ASKPASS_REQUIRE` (prompts) needs 8.4+ |
| Wails 3 | Desktop | `remote_ssh_bindings.go` only |
| `github.com/aymanbagabas/go-pty` | Helper | PTYs on the server, unchanged from `internal/codestudio` |
| fsnotify | Helper | File watcher inside `internal/codestudio` |
| Go toolchain, `gopls`, Delve, Git | Server | Optional, found on the server's PATH/login shell; never taken from the desktop |
| Go, Node.js, Wails CLI | Development | `wails3 task remote-ssh:build`, `remote-ssh:fixture-up` |

No CGO (`CGO_ENABLED=0`) in the helper. `internal/codestudio` imports no Wails package; the IDE layering gate
(`go test ./internal/ide/ -run 'Architecture|CoreDoesNot|AdaptersDo'`) still applies.

## Compatibility

| Area | Supported |
| --- | --- |
| Desktop | Windows 11 verified. macOS and Linux desktop clients use the same contracts but are not verified and are tracked separately |
| Server OS and arch | Linux `amd64` and `arm64` only; other OS/arch are refused with an explicit message before anything is installed |
| Server account | A shell and a writable, executable home directory; no `sudo`; no internet required for the connection |
| `sshd` | Public-key, password or keyboard-interactive authentication, ProxyJump; SSH port forwarding is not needed (tunnels are carried over the helper channel) |
| Languages | Go: `gopls`, Delve, `go build/run/test`. Java, Python, Rust and TypeScript: server, tests, debugger and installs, proved by `TestFixtureLanguagesOnTheServer`. Developer Context: `DevContextSnapshot`, `DevContextStale` and `DevContextFile` scan on the server, proved by `TestFixtureRoutesOfRemoteProjects` |
| Editor sizes | UTF-8 documents up to 16 MiB (48 MiB frame limit); binary files are refused with a reason |
| Local history | Off for remote sessions: no persistent source cache on the desktop; recovery buffers stay on the desktop keyed by remote identity |
| AI, MCP, agent bridge | Not routed to remote sessions; disabled with a reason until the privacy review covers remote content |

Disabled in remote sessions and reported with a reason by the availability layer: Live Preview and web preview
windows, Go workspace start/stop/clean, linters and lint-on-save, Attach to Process and Connect to Remote Delve,
declared languages (C/C++, C#…) and their debuggers, extensions, container and devcontainer targets, credential and registry Git
calls, token operations.

## Tests and fixtures

| What | How |
| --- | --- |
| Fixture | `wails3 task remote-ssh:fixture-up` — two Debian sshd targets (`dev@127.0.0.1:2222` and `:2223`) with the same project path and different content; `wails3 task remote-ssh:fixture-down` |
| Integration suite | `ADOMNIA_REMOTE_SSH_FIXTURE=1 go test -race -count=1 -run Fixture -v ./internal/remotessh/client/` (network tests add `ADOMNIA_REMOTE_SSH_FIXTURE_NET=1`) |
| Protocol and dispatcher | `go test -race -count=1 ./internal/remotessh/...` |
| Helper build | `wails3 task remote-ssh:build` (both arches, manifest, ELF machine verified per arch) |
| Baseline | `wails3 task test:remote-baseline` (local provider, focused Code Studio tests, `-race` on `internal/ide/remote`, Linux arm64 build of `internal/codestudio`) |

The fixture generates host keys per container start: after `fixture-up`, run
`ssh-keygen -R "[127.0.0.1]:2222"` and `ssh-keygen -R "[127.0.0.1]:2223"` before connecting the desktop app. Tests
keep their own `known_hosts` under `test/remote-ssh/keys` and never touch `~/.ssh`. On Windows, use `127.0.0.1`
rather than `localhost` (ports are published on IPv4 only). More in [test/remote-ssh/README.md](../test/remote-ssh/README.md).

Environment note: `TestCsc2TerminalServiceCoverage` in the existing baseline expects `TERM=xterm-256color`; run it
with that value set instead of the inherited `TERM=dumb`.

## Known limits

- Remote sessions run Go only; each further language needs its own end-to-end proof.
- Terminals, tools and debugged programs are not confined to the project root: the root limits file APIs only.
- A helper stopped by a dead network can keep its processes for up to 60 s; a closed channel stops them at once.
- MFA challenges that cannot be answered by typing are not supported.
- macOS and Linux desktop clients, 32-bit ARM, Windows servers, sessions surviving logout and multi-host on the same
  root are tracked outside this version.
