# SSH Studio

The daily SSH client of adOmnia: terminals, files and tunnels of a server on **one shared connection**, so you sign in once. Open it from *Power Tools → SSH Studio*. To work on a remote project with debugger and language servers, use [Remote SSH](REMOTE-SSH.md) instead.

- **Hosts.** The saved hosts are the ones of Remote SSH, with an optional group, tags and a color; the search also finds tags. Aliases of `~/.ssh/config` are listed too; adOmnia never edits that file. OpenSSH itself resolves the configuration (`ssh -G`), so `Include`, `Match`, `ProxyJump` and `ProxyCommand` follow its rules. A `ProxyCommand` has no terminal to ask in: if it runs `ssh`, that one must sign in with a key or the agent.
- **Sign-in.** Agent, key files (and their `-cert.pub`), password, one-time codes. Each bastion verifies its own key and asks its own questions. Answers are never saved.
- **Kept password.** Optional, for one host, in its edit form. It is encrypted with the key of this computer (the one that protects database passwords), used only for the address and user it was saved for, and never shown again or exported. *Forget*, or removing the host, deletes it. If it is refused, you are asked.
- **Import.** The import button lists the SSH sessions of PuTTY and MobaXterm on this computer, or of an exported `.reg`, `.ini` or `.mxtsessions` file. Name, address, user and folder are imported; passwords and `.ppk` keys are not. Hosts already saved are left out.
- **Terminal only.** For bastions and appliances that refuse other channels: files, tunnels, commands, monitor and API requests are off for that host.
- **Open as project.** Opens the host in [Remote SSH](REMOTE-SSH.md) to work on a folder in Code Studio. It uses the system OpenSSH, so it signs in again and does not use the kept password.
- **Host keys.** A new key is shown and saved to `known_hosts` only if you confirm it. A changed or revoked key always blocks.
- **Terminals.** Several per host, up to four side by side. When the connection drops the text stays; *Reconnect* opens a new shell.
- **Saved commands.** *Commands* keeps texts to insert or run in the focused terminal, or in all the ones side by side. They are saved as plain text in adOmnia's data folder, so keep passwords out of them.
- **Files.** Upload, download, rename, permissions, delete, and editing of UTF-8 text up to 2 MB. A copy is written to a hidden `.adomnia-*.part` file and replaces the destination only when complete, so an error never damages it. *Resume* continues from the last complete 4 MB block; if the original changed, it starts again. Links inside a folder are not copied, and their number is shown. The folder button next to the address makes *Files* open where the focused terminal is. It works on Linux servers with OpenSSH and follows the login shell, not a `sudo -i` or `tmux` started inside it.
- **Tunnels.** Local, remote and SOCKS5. None starts by itself; listening on anything but loopback needs an explicit choice. Each one shows open connections, bytes sent and received, and the last error. *Ports of all the servers* lists the tunnels of every host together with the ports of the remote projects.
- **Monitor.** CPU, memory, network and local disks of a Linux server, read from `/proc` and `df` every 3 seconds and only while the view is visible. Nothing is installed or left running on the server.
- **API requests.** *Send API requests from here* makes API requests, load tests, brokers and network tools start from the server, without a helper on it. The status bar shows and changes the choice. If the connection drops, requests fail instead of leaving from this computer.

Not supported here: `ProxyUseFdpass`, Kerberos, hardware keys that are not in the agent. The terminal of Code Studio and Remote SSH use the system OpenSSH and support them.

Code: `internal/sshcore` (connection, shared with the database tunnels), `internal/sshstudio` (files, transfers, tunnels, monitor, request route), `frontend/src/components/ssh`.
