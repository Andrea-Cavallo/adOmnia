# SSH Studio

The daily SSH client of adOmnia: terminals, files and tunnels of a server on **one shared connection**, so you sign in once. Open it from *Power Tools → SSH Studio*. To work on a remote project with debugger and language servers, use [Remote SSH](REMOTE-SSH.md) instead.

- **Hosts.** The saved hosts are the ones of Remote SSH, with an optional group, tags and a color; the search also finds tags. Aliases of `~/.ssh/config` are listed too; adOmnia never edits that file. OpenSSH itself resolves the configuration (`ssh -G`), so `Include`, `Match`, `ProxyJump` and `ProxyCommand` follow its rules. A `ProxyCommand` has no terminal to ask in: if it runs `ssh`, that one must sign in with a key or the agent.
- **Sign-in.** Agent, key files (and their `-cert.pub`), password, one-time codes. Each bastion verifies its own key and asks its own questions. Answers are never saved.
- **Host keys.** A new key is shown and saved to `known_hosts` only if you confirm it. A changed or revoked key always blocks.
- **Terminals.** Several per host, up to four side by side. When the connection drops the text stays; *Reconnect* opens a new shell.
- **Files.** Upload, download, rename, permissions, delete, and editing of UTF-8 text up to 2 MB. A copy is written to a hidden `.adomnia-*.part` file and replaces the destination only when complete, so an error never damages it. *Resume* continues from the last complete 4 MB block; if the original changed, it starts again. Links inside a folder are not copied, and their number is shown.
- **Tunnels.** Local, remote and SOCKS5. None starts by itself; listening on anything but loopback needs an explicit choice.
- **Monitor.** CPU, memory, network and local disks of a Linux server, read from `/proc` and `df` every 3 seconds and only while the view is visible. Nothing is installed or left running on the server.
- **API requests.** *Send API requests from here* makes API requests, load tests, brokers and network tools start from the server, without a helper on it. The status bar shows and changes the choice. If the connection drops, requests fail instead of leaving from this computer.

Not supported here: `ProxyUseFdpass`, Kerberos, hardware keys that are not in the agent. The terminal of Code Studio and Remote SSH use the system OpenSSH and support them.

Code: `internal/sshcore` (connection, shared with the database tunnels), `internal/sshstudio` (files, transfers, tunnels, monitor, request route), `frontend/src/components/ssh`.
