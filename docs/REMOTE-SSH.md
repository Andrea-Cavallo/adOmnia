# Remote SSH

Open a folder that lives on a Linux server and work on it in Code Studio as if it were local. The project stays on
the server: files, toolchain, language server, debugger, tests and Git all run there with the server's own
credentials. adOmnia does not mount, copy, clone or sync the project, and never runs a remote project on this
computer as a fallback.

| Start here | Then |
| --- | --- |
| [Prerequisites](#prerequisites) | What this computer and the server need |
| [First connect](#first-connect) | Connect to a host, verify its key, open a folder |
| [Trust a remote folder](#trust-a-remote-folder) | What trusting allows and what it does not |
| [Keys, passwords and bastions](#keys-passwords-and-bastions) | Sign-in prompts, agent, ProxyJump, MFA |
| [What is installed on the server](#what-is-installed-on-the-server) | Helper path, tools, updates |
| [Working on a remote folder](#working-on-a-remote-folder) | Files, search, terminals, run, debug, Git, ports |
| [Sending requests from the server](#sending-requests-from-the-server) | API Workspace, load tests, brokers and network tools over SSH |
| [Reconnect, network loss, disconnect](#reconnect-network-loss-disconnect) | What survives a dropped link |
| [Update and removal](#update-and-removal) | New versions, removing old helpers |
| [Troubleshooting](#troubleshooting) | Errors by phase and what to do |
| [Limits and compatibility](#limits-and-compatibility) | Servers, languages, disabled features |
| [Technical reference](REMOTE-SSH-REFERENCE.md) | Protocol, trust boundaries, storage, tests |
| [Documentation hub](README.md) | Every other adOmnia guide |

## Prerequisites

**This computer**

- adOmnia for Windows (11 tested). The macOS and Linux desktop clients go through the same contracts but are not
  verified yet.
- The system **OpenSSH client** on `PATH`: `ssh` and `ssh-keygen`. adOmnia does not bundle its own `ssh`. On
  Windows this is the optional feature *OpenSSH Client*.
- OpenSSH **8.4 or newer** to be asked for a passphrase or password inside adOmnia (`ssh -V`). Older clients still
  work with keys that have no passphrase and with `ssh-agent`.
- Your own `~/.ssh/config`, keys and `known_hosts` are reused. Directives come only from your ssh config; adOmnia
  never reads connection settings from a project.

**The server**

- **Linux**, 64-bit x86 (`amd64`) or 64-bit ARM (`arm64`). Anything else is refused with an explicit message.
- A user account with a **shell** and a **home directory** that is writable and can run programs (not mounted
  `noexec`).
- About **100 MB free** in the home directory for the helper, plus whatever the project and its tools need.
- **No sudo** and **no internet** on the server for the connection itself. Go, `gopls`, Delve and Git are needed only
  by the commands that use them, and are looked for on the server, never on this computer.

## First connect

Open Code Studio → **File → Remote SSH: Connect to Host…** (also in the command palette, or click the connection
chip). The dialog says *Uses the OpenSSH client, keys and ~/.ssh/config already on this machine.*

1. Pick a **saved host**, a host from **~/.ssh/config**, or type **Host**, **User**, **Port** and optionally an
   **Identity file**. With an alias chosen, OpenSSH resolves the rest from your ssh config.
2. Press **Connect**. The dialog shows the phase: *Connecting…*, *Authenticating…*, *Installing the helper…*,
   *Starting the helper…*. **Cancel connection** stops it at any phase and leaves no `ssh` or helper process behind.
3. On the first connection to a host, confirm its key ([Host verification](#host-verification)).
4. When the state is **Connected**, open a folder.

Saved hosts are kept on this computer, apart from recent folders: removing a saved host removes only that entry —
files on the server, open connections and `known_hosts` are not touched.

## Host verification

The first connection to a host asks before anything is sent or installed:

- **Verify the host key** shows host, port, algorithm and the SHA-256 fingerprint.
- Compare it with the key on the server:
  `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` (use the file that matches the algorithm shown).
- **Trust and connect** appends exactly the probed key, and only that line, to your `known_hosts`. Nothing was sent
  to the server before this point.
- **Cancel connection** leaves `known_hosts` unchanged.

A **changed host key** is a different case: the connection is blocked before the helper starts, the presented
fingerprint is shown, and `known_hosts` is left byte-identical. If the change is expected, remove the old entry with
`ssh-keygen -R "[host]:port"` and connect again; otherwise contact the server administrator.

Connections always use `StrictHostKeyChecking=yes`. Host trust (this key is really that server) and project trust
(may code run here) are separate decisions.

## Open a remote folder

After connecting, the folder picker opens at the remote home directory.

- Navigate with the breadcrumb, the home button, or by typing a path (`/srv/app`, `~/projects`) and **Go**.
- Folders recently opened on this host are offered as chips.
- Hidden folders are listed with a dimmed name; large folders load in pages (**Load more**).
- **Open this folder** (or a double-click on a folder) opens a Code Studio session rooted there. The footer says:
  *Files stay on the server: nothing is mounted, synced or copied.*

A session's identity is the profile, user, port, verified host key **and** the canonical remote root. The same path
on two different servers is two different projects with separate files, tools, runs, terminals, Git state and
breakpoints. Editor tabs show `adomnia-ssh://<connectionId>/<path>`; the path in the UI is the server's path.

While a remote folder is active, the status bar shows a chip `SSH · <host> · <root>` — red with the state when the
connection is not ready. Clicking it opens the connection panel: state, host key, helper, folders, **Reconnect**,
**Open Remote Folder…**, logs, **Remove inactive helpers** and **Disconnect**.

## Trust a remote folder

Opening is not trusting. The first time a remote folder opens, adOmnia asks **Trust this remote folder?** with the
host and the remote root.

- **Browse Only** — you can browse and edit files. Nothing runs.
- **Trust Folder** — allows Code Studio to run your login shell, find and run tools, build, run, test and debug the
  project, use Git with the credentials of the server, and open terminals on this server with your user's
  permissions.

What trust means remotely:

- Trust is decided on this computer (host and root are shown in the prompt) and pushed to the helper. It is
  remembered per connection and root, also after an app restart, and asked again for a different host.
- **The root limits file operations only.** Terminals, tools and commands run with the rights of your Linux user;
  a terminal is not limited to the project folder.
- Revoking trust stops the project's processes. The browse-only state starts no shell, no `gopls` and no tool
  detection.

## Keys, passwords and bastions

- **Keys** are used the way your OpenSSH client uses them: `ssh-agent`, your `~/.ssh/config`, or the **Identity
  file** in the profile (`IdentitiesOnly=yes`). adOmnia stores no key material and no secret in a profile.
- A **passphrase, password, one-time code or security-key confirmation** is asked by `ssh` and shown in an adOmnia
  prompt: *Sign in to the server*, *Verify the host key* or *Confirm on your security key*. The answer is used for
  that sign-in only; it is not saved, and it never appears in the command line, the environment, a log, a profile
  or an event.
- A refused answer is asked again with a notice. A question that gets no answer within **2 minutes** stops the
  sign-in (the server's `LoginGraceTime` has expired by then). **Cancel** refuses the question and ends the sign-in.
- A question with the same answer every time (a key passphrase, a password) is asked once per sign-in, including
  through a bastion. A one-time code is always asked again.
- **Agent forwarding is always off** (`ForwardAgent=no`), whatever your `ssh_config` says: the server works with
  its own keys for Git and other commands.
- **ProxyJump / ProxyCommand** from your `ssh_config` works. The bastion signs in first and can ask its own
  question; through a bastion the connect timeout is raised to 5 minutes.
- **MFA**: prompts arrive one at a time. Server-side keyboard-interactive challenges are shown as they come; a
  challenge that cannot be answered by typing (for example a push approval) is not supported and the sign-in ends.
  A sign-in runs three or four `ssh` commands, so a one-time code can be asked more than once: prefer a key or
  `ssh-agent` on those servers. Each new connection and each Reconnect asks again — nothing is cached between connections.
- **Git** uses the credentials of the server: server-side keys, `~/.gitconfig` and credential helpers. Token
  operations (pull requests, host tokens) are not offered in remote sessions. Git never prompts interactively: a
  missing key fails with the server's message (`Permission denied (publickey)`) instead of hanging.

## What is installed on the server

Nothing is installed until the first connection to a host. Then:

| Path | What |
| --- | --- |
| `~/.adomnia-server/<version>-<sha12>/adomnia-remote` | The helper, one directory per build. Mode `0700` |
| `~/.adomnia-server/bin/adomnia` | A link to the helper: the `adomnia` command of the server |
| `~/.adomnia-server/tools` | `gopls` and Delve, only after you confirm the install |
| `~/.adomnia-server/toolchains` | Go SDKs, only after you confirm the install |

How the helper gets there:

- Both Linux architectures (`amd64`, `arm64`) are **embedded in the adOmnia executable** with a digest manifest, and
  verified before any byte is sent. A direct build without embedded helpers falls back to `bin/remote-ssh`.
- The transfer goes over the SSH channel into a temporary file in the version directory, the SHA-256 is checked,
  the mode is set to `0700`, and the file is hard-linked into place. A killed transfer leaves no runnable partial
  binary; concurrent installs of the same version are safe; a running helper is never overwritten.
- The same build is installed once: later connections reuse it. No `sudo`, no download on the server.
- Errors are distinct: home not writable, disk full, `noexec` home, digest mismatch, helper refuses to run.

`~/.adomnia-server` is the only thing adOmnia writes outside your project on the server, unless you run `install-cli` (below).

## The `adomnia` command on the server

After the first connection the server can run collections, lint and load tests by itself, without the desktop:

```bash
~/.adomnia-server/bin/adomnia run ./collection --env staging
~/.adomnia-server/bin/adomnia lint openapi.yaml
~/.adomnia-server/bin/adomnia stress plan.json
```

`openapi check` and `mcp` work too. To type just `adomnia`, run `~/.adomnia-server/bin/adomnia install-cli` once:
it writes `~/.local/bin/adomnia` (`--remove` undoes it) and never replaces a command that is not ours. The command
follows the helper of the last connection. It cannot open folders or files in the desktop window.

## Working on a remote folder

Everything below runs on the server, in the same Code Studio UI.

- **Files**: open, edit, save (with revision check; a conflict is surfaced, never a silent overwrite), create,
  rename, move, duplicate, delete, with the root enforced on the server including symlinks. Binary files are
  reported as *not a UTF-8 text document*; files over 16 MiB open read-only, read from the server in blocks. External changes reload
  clean buffers and ask about modified ones.
- **Find in Files** runs on the server (Go engine, `.gitignore` respected, 2,000 results), streams results and is
  cancellable. **Replace All** is included.
- **Terminals**: multiple shells on the server in the chosen folder, with a login shell, resize, colors, UTF-8,
  Ctrl+C, exit codes. Closing a terminal ends its jobs (SIGHUP first). Terminals end with the connection and stay
  as closed tabs after Reconnect.
- **Tools on the server** (in the connection panel, once the folder is trusted): `go`, `git`, `gopls`, `dlv`. A
  missing tool shows what was searched and offers **Install…** (with the exact command first) or **Set path** to
  give a full path on the server. A tool that is missing on the server is an error — the copy on this computer is
  never used.
- **Build, run, test**: unsaved files are saved first (a refused save stops the start), output streams to the Run
  console, errors open the remote file at the line, **Stop** ends the process group of that run. Run configurations
  are kept on this computer per connection and root, without secret values.
- **Code intelligence**: `gopls` on the server — completion, diagnostics, hover, definition, references, format,
  organize imports, code actions, rename with preview, change signature, move symbol, implement interface,
  generate, Replace All. Buffers on unsaved text are synced. A crashed `gopls` restarts (3 times in 2 minutes, then
  **Restart** by hand).
- **Debug**: Delve on the server, DAP over the connection channel — no public debug port. Line, function and
  exception breakpoints, stack, goroutines, scopes, variables, watch, evaluate, step, continue, pause. Breakpoints
  are kept on this computer per connection and root. A stack frame click opens the right remote buffer even when
  two hosts share the same path. If the server forbids `ptrace`, the error explains it instead of changing policy.
- **Git**: status, diff, stage, unstage, commit, branches, fetch, pull, push, revert, merge, rebase, conflict
  handling — on the server, with the server's credentials. A commit or push is never retried automatically: if the
  connection drops, the operation finishes on the server and the result is checked there.
- **Forwarded Ports** (**File → Remote SSH: Forwarded Ports**): make a port of the server reachable on
  `127.0.0.1` of this computer through the SSH connection. Status, **Copy URL**, **Open in browser**,
  **Open in API Workspace**, **Close**. If the local port is taken, a free port is proposed. URLs printed by a
  program you run or debug are offered with **Forward…** and always ask first (URLs printed in a terminal are not
  suggested). Tunnels close with the folder or the connection.

## Languages on the server

Go, Java, Python, Rust and TypeScript/JavaScript (with HTML, CSS and JSON) work in a trusted remote folder: code
intelligence, run, tests and debug all execute on the server. The runtime must be on the server, on the `PATH` of
your login shell; adOmnia installs the rest under `~/.adomnia-server/tools` after showing the exact command.

| Language | You provide on the server | adOmnia offers to install |
| --- | --- | --- |
| Java | JDK 21 or later, Maven or Gradle (or the wrapper of the project) | JDT LS with the Java debugger, test launcher, decompiler |
| Python | Python 3 with `venv` | the language server; debugpy in the environment of the project |
| Rust | `rustup` and a C linker | rust-analyzer, CodeLLDB |
| TypeScript, JavaScript, HTML, CSS, JSON | Node.js 22 or later with `npm` | the language servers, js-debug |

- An install that is interrupted, even by a lost connection, leaves no tool in use: start it again.
- HTTP routes, gRPC services, topics and contracts found in the project appear in the command palette, in the lenses
  above the handlers and in the Live Session, as for a local project. A service on the server becomes reachable once
  you forward its port (*Forward :8080* in the Live Session, or the Ports panel): `{{service:name}}` then points to
  the tunnel. SQL and Kafka capture work only for services of this computer.
- **Debuggers and shared servers.** Every debugger listens on the loopback of the server only. The Java debug plugin
  would take every network address: adOmnia loads a copy of it, made next to the download, that is bound to 127.0.0.1.

**Not available in remote sessions** (the command is disabled and says why): Live Preview and web preview windows,
Go workspace start/stop/clean, linters and lint-on-save, Attach to Process and Connect to Remote Delve, the
remaining languages (C/C++, C#, PHP…), OSGi, Camel and JVM monitor tools, extensions, container and devcontainer
targets, the AI assistants and AI commit messages, Local File History, Create Gist and Reveal in File Explorer.
The last four are a privacy decision, not a missing feature: see *What stays on this computer* below.

## Sending requests from the server

The status bar has a selector, **Requests: this computer**. Choose a connected server, or **Connect to an SSH host…**:
no folder and no port to forward are needed. From then on these connections start from the server, which resolves the
names itself, so `localhost` is the server and names or private addresses only the server can reach work as written.

| Starts from the chosen server | Always starts from this computer |
| --- | --- |
| API Workspace: HTTP, GraphQL, SOAP, file uploads, parallel sends, collections, flows, OAuth2/OIDC tokens | Mock server and proxy: they listen here |
| WebSocket, SSE, gRPC (reflection included) | Browser debugging |
| Load tests | DNS tools and the list of listening ports |
| Kafka, RabbitMQ, MQTT (`tcp://`, `ssl://`), Redis, NATS | Database Studio: each connection has its own **SSH tunnel** settings |
| Port scan and CORS tester | AI, updates, Git, the command line and the MCP server |

- The choice is for the whole app and every window, and is not kept after a restart. Open streams stay where they started.
- If the server disconnects, the selector turns red and requests **fail**: they never leave from this computer instead.
  **Reconnect** brings them back; choose *Requests: this computer* to send from here.
- The hosts map still applies. The proxy of *Settings → Network* does not: it belongs to the network of this computer.
  TLS is verified on this computer, end to end: the server only carries the encrypted bytes.
- Load tests measure the time through the SSH link too, and share its bandwidth with the editor. A connection carries at
  most 256 TCP connections at a time.
- MQTT over WebSocket is refused with a message while a server is chosen.

## What stays on this computer

adOmnia keeps **no copy of the files of a server** on this computer and sends none of them to anyone.

- What is saved here about a remote folder: the connection profile (host, user, port, path of the identity file —
  never a passphrase), the recent folders, the trust you granted, the run configurations (without secret values)
  and the breakpoints. Nothing else.
- Verified file by file: no source cache, no local file history, no crash-recovery copy, no Quick Open or search
  index, no workspace graph for a remote project. adOmnia sends no telemetry and no crash report at all.
- AI assistants, inline completion, AI commit messages and the agent panes stay off for remote folders, so the code
  of a server never reaches an AI provider through adOmnia. Agents connected to the IDE (MCP) see the projects of
  this computer only.
- The price of that: **unsaved changes to a remote file exist only in the editor.** They survive a Reconnect, but
  if adOmnia is killed or crashes they are gone. Save (Ctrl+S) is the only copy.
- Logs (*Save logs…*) contain states, phases and `ssh` diagnostics, with secrets scrubbed — not file content.

## Reconnect, network loss, disconnect

- A connection is considered **lost** after about **60 seconds** of silence (three unanswered keepalives, 15 s
  apart). The state becomes **Failed** and the chip turns red; unsaved text stays in the editor and saves are
  refused until you reconnect.
- **Reconnect** (connection panel, chip, or **File → Remote SSH: Reconnect**) starts a new connection for the same
  profile and reopens the same folders. It never re-runs, re-saves, commits or pushes anything by itself.
  Breakpoints are given to the new helper; tunnels stay closed; terminals stay closed.
- After a lost save response the text you sent is kept and compared with the server before anything is resent: if
  the text is already on the disk it is acknowledged, if the file is unchanged you are offered **Save again**, if
  it differs you get the normal conflict.
- On the server, the helper stops the processes it started at once when the channel closes, and within 60 s when
  the network goes silent without closing it.
- **Disconnect** asks first about unsaved files, closes the remote folders, stops the helper and its tunnels.
  Saved profiles, project trust, run configurations and breakpoints stay on this computer.

## Update and removal

**Update** — a new adOmnia version carries a new helper build. On the next connection the new version is installed
in its own directory next to the old one; the old one stays while a connection uses it. **Remove inactive
helpers** in the connection panel deletes old versions on that server: the active connection and the current
version are always kept, and unrelated folders under `~/.adomnia-server` (for example `toolchains/`) are never
touched.

**Removal**

- Disconnect first: the helper stops its process and its tunnels.
- **Remove inactive helpers** removes old helper versions; to remove everything adOmnia put on the server, delete
  `~/.adomnia-server` (`rm -rf ~/.adomnia-server`). Nothing is installed outside it.
- Removing a saved host in the connect dialog removes only the entry on this computer.
- `known_hosts` and your ssh keys belong to you, not to adOmnia, and are never deleted by it.
- Locally, profiles, trust, run configurations and breakpoints live in `%APPDATA%\adomnia\remote-ssh`. Uninstalling
  adOmnia keeps `%APPDATA%\adomnia` unless **Also delete my data** is ticked.

## Questions you may be asked

The short answers for whoever runs the server.

**Why do you install a binary on my server?**
Because gopls, Delve, Git, search, terminals and builds have to run next to the code: driving them file by file over
SSH, or through a mount, is slow and runs the tools on the wrong OS. The helper is a headless build of the same Code
Studio backend the desktop uses. Three things keep it under control:

- **Digest verification.** The helper is embedded in the adOmnia executable with a SHA-256 manifest. The digest is
  checked before any byte is sent and again on the server before the file becomes executable; a mismatch stops the
  install. The directory name ends with the first 12 characters of that digest, so
  `sha256sum ~/.adomnia-server/*/adomnia-remote` lets you check it yourself.
- **Method allowlist.** The helper answers a fixed list of named operations (files inside the root, search, run and
  test, terminals, Git, gopls, Delve). Any other name is refused, and the desktop refuses it before it reaches the
  wire. Until you trust the folder only browsing and reading work: no terminal, tool, language server, debugger or Git.
- **Removal.** Everything lives in `~/.adomnia-server`. **Remove inactive helpers** deletes old versions;
  `rm -rf ~/.adomnia-server` removes all of it. Nothing is written elsewhere, nothing is registered as a service.

**Does it need root, sudo or internet on the server?**
No. It installs into your home with mode `0700`, copied over the SSH connection itself. The server downloads
something only when you confirm a tool install (Go, gopls, Delve), and the command is shown first.

**Does it open a port or leave a daemon running?**
No. The helper talks only through the stdin/stdout of your SSH session and listens on no port. It stops with the
connection: at once when the channel closes, within 60 seconds when the network goes silent, and it stops the
processes it started. Forwarded ports listen on `127.0.0.1` of this computer and reach only the server's own loopback.
When you choose the server in the *Requests* selector, the helper opens TCP connections to the hosts of your requests,
as your Linux user, like `ssh -W` would, also where `AllowTcpForwarding` is off.

**Can adOmnia run whatever it wants on my server?**
Only the allowlisted operations above, and only after you trust the folder for anything that executes. Once you do, a
terminal or a run is a process with your Linux user's rights, exactly as if you had typed it over `ssh`: the root
limits file operations, not what a shell you opened can do.

**Is my code copied to my computer or sent anywhere?**
No. adOmnia keeps no copy of a server's files on this computer (see *What stays on this computer*), sends no
telemetry, and keeps AI features off for remote folders.

**Does it use my ssh agent or forward my keys?**
It signs in with your keys and agent like `ssh` does, but agent forwarding is always off, whatever `ssh_config` says:
Git on the server uses the server's own credentials.

## Troubleshooting

Each error shows its phase and a recovery action. **Refresh logs** shows the diagnostics of that connection
(`ssh` and helper); **Save logs…** saves them to a file with secrets masked.

| Where | Error | What to do |
| --- | --- | --- |
| Preparation | OpenSSH missing (`ssh` or `ssh-keygen` not on `PATH`) | Install the *OpenSSH Client* optional feature, then connect again |
| Preparation | Invalid host, user, port or identity file | Enter a host or pick an alias; no value may start with `-` or contain spaces |
| Network | Name not resolved | Check the host name, network or VPN |
| Network | Timed out | Check that the server is on, and the port, VPN and firewall |
| Network | Connection refused | Check the port and that `sshd` runs on the server |
| Network | Unreachable | Check the network or VPN of this computer |
| Host verification | Unknown host key | Connect again and compare the fingerprint before trusting |
| Host verification | Changed host key | Ask the administrator; if expected, `ssh-keygen -R "[host]:port"`, then connect again |
| Sign-in | Authentication failed | Check user, key or password; with a passphrase key, make sure the prompt is answered |
| Sign-in | The question got no answer in 2 minutes | Connect again and answer within 2 minutes |
| Helper setup | Unsupported server | Use a 64-bit Linux server with a shell and a home folder |
| Helper setup | Install failed / digest mismatch | Connect again; if it repeats, save the connection logs |
| Helper setup | Home is `noexec` | Use an account whose home can run programs, or ask to remove `noexec` |
| Helper setup | Disk full | Free about 100 MB in the server's home folder, then connect again |
| Helper setup | Home not writable | Give the remote user write access to its home |
| Helper start | Handshake failed | Startup files print text for non-interactive logins: remove that output (for example in `~/.bashrc`), then connect again |
| Server tools | Missing tool | Install it or set its path in the tools of the connection |
| Server tools | Invalid tool path | Enter the full path of a working executable on the server |
| Remote files | Permission denied | Check the owner and mode of the file on the server |
| Save | Conflict | Compare the two versions, then reload or overwrite |
| Ports | Invalid port | Enter a port between 1 and 65535 |
| Connection | Disconnected | Reconnect: unsaved text stays in the editor |
| Connection | Other `ssh` failure | Read the connection logs and try the same host with `ssh` in a terminal |

Common causes seen in practice:

- **`ssh` connects in a terminal but not from adOmnia**: another `ssh` (Git for Windows, MSYS2) is first on `PATH`.
  The resolved `known_hosts` path must be a full path on this computer; the logs name it.
- **`127.0.0.1` versus `localhost`** on Windows: use `127.0.0.1` for ports published on IPv4 only — the OpenSSH client
  stops at `::1` for `localhost`.
- **Nothing happens after Trust**: the status chip shows the state; open the connection panel and check the logs.
- More general startup and update issues: [TROUBLESHOOTING.md](TROUBLESHOOTING.md).

## Limits and compatibility

| Area | v1 |
| --- | --- |
| Desktop | Windows 11 verified; macOS and Linux desktop clients not verified |
| Server | Linux `amd64` and `arm64` only; no Windows servers, no 32-bit ARM |
| Languages | Go, Java, Python, Rust, TypeScript/JavaScript, HTML, CSS, JSON: see *Languages on the server* |
| Files | UTF-8 text, editable up to 16 MiB and read-only above; no local history and no recovery copy of a remote file (see *What stays on this computer*) |
| Transport | The system OpenSSH client; no bundled `ssh`, no daemon, no manual tunnel setup |
| Project | Never mounted, copied, cloned or synced; no local fallback for a remote session |
| Speed | Measured on a 10,000-file project: the first listing takes 15 ms over the loopback and 109 ms with 100 ms of round trip, the first search result 28 ms / 279 ms, a 100 KiB file opens in 18 ms / 311 ms. On a 20 Mbit link only large files notice: that same 100 KiB opens in 359 ms and saves in 593 ms. Opening a connection is the slow step on a far server (0.35 s / 2.1 s): it signs in twice, once for the sign-in that also reports the server and the installed helper, once for the helper itself. The helper is idle at well under 1 % CPU and about 56 MiB with a project of that size. |

Protocol, trust boundaries, dependencies and storage: [REMOTE-SSH-REFERENCE.md](REMOTE-SSH-REFERENCE.md).
