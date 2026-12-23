# Remote SSH fixture

Two Debian sshd targets for the Remote SSH workspace tests (`mds/REMOTE-SSH.md`, P1.1).

| Target | Address | Project |
| --- | --- | --- |
| a | `dev@127.0.0.1:2222` | `/home/dev/project`, `greet.Target = "a"` |
| b | `dev@127.0.0.1:2223` | same path, `greet.Target = "b"` |

```sh
wails3 task remote-ssh:fixture-up     # generates keys/id_ed25519 once, builds, starts, waits healthy
wails3 task remote-ssh:fixture-down
```

- Host keys are generated per container start, so `fixture-up` (which recreates) always presents new keys.
  Tests keep their own `known_hosts` under `keys/` and never touch `~/.ssh`.
- The desktop app does write to `~/.ssh/known_hosts`. After each `fixture-up` it blocks the connection because the
  host key changed: run `ssh-keygen -R "[127.0.0.1]:2222"` and `ssh-keygen -R "[127.0.0.1]:2223"`, then connect again.
- Use `127.0.0.1`, not `localhost`: the ports are published on IPv4 only and the OpenSSH client of Windows stops at `::1`.
- To cut a connection from the server: `docker exec remote-ssh-target-a-1 pkill -f 'dev@notty'` (Debian 12 has no
  `sshd-session` process).
- Only key authentication; the project is a Go module with two packages, a test and an HTTP handler on
  `127.0.0.1:8080`, committed in a git repo. No Go toolchain on the server in P1.
- Integration tests run only with `ADOMNIA_REMOTE_SSH_FIXTURE=1` and the fixture up.
