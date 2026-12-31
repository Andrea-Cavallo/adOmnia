# Code Studio and Remote SSH, 2026-12-29

Windows 11, i7-14700KF, 64 GB, Go 1.27.5, OpenSSH 10.6p2, base commit `ed00338c`. SSH: Docker fixture behind a relay that
adds the round trip. The relay forwards 32 KiB per one-way delay, so absolute transfer times are pessimistic.

| Operation | Samples | Before p50 / p95 | After p50 / p95 |
|---|---|---|---|
| Save 8 MiB, RTT 20 ms | 5 | 5.61 / 5.68 s | 0.84 / 0.85 s |
| Save 8 MiB, RTT 100 ms | 5 | 26.7 / 26.7 s | 3.55 / 3.60 s |
| Terminal echo during that save, RTT 20 ms | 31 / 66 | 63 ms / 2.74 s | 63 / 73 ms |
| Terminal echo during that save, RTT 100 ms | 20 / 88 | 13.2 / 13.2 s | 202 / 253 ms |
| Tree: open 20 folders, 10,000 rows (Chrome headless) | 2 | 785-891 ms, 10,006 rows in the DOM | 14 ms, 56 rows |
| Tree: scroll frame, 10,000 rows | 120 x 2 | p95 26.8 ms, worst 93.5 ms | p95 13.5 ms, worst 13.6 ms |
| Go to File, one letter, 100,000 files | 30 | 8.5 ms, 43 MB allocated (mean) | 0.57 ms, 9 KB (mean) |
| Go to File index, 100,000 files | 30 | 16.0 MiB | 11.5 MiB |

The 8 MiB file is very compressible (about 6 times). Compression alone, on the loopback with random base64 text, costs
about 40 ms for 8 MB (106 to 145 ms).

Compression also helps text that compresses little: 6 MiB of random base32 at RTT 100 ms, 10.2 s without and 6.6 s with it
(2 samples each).

## Files over 16 MB

Chrome headless with the real Go reader over HTTP, one run per file. The first measurement starts 0.5 s after the page
loads, so "under 0.5 s" is an upper bound.

| File | First rows and full index | Scroll frame p95 | Page heap | Go process |
|---|---|---|---|---|
| 10 MB | 86 ms | 13.5 ms | 27 MB | 16 MB |
| 100 MB | under 0.5 s | 13.5 ms | 35 MB | 16 MB |
| 500 MB, 5.5 million lines | under 0.5 s | 13.5 ms | 27 MB | 16 MB |
| 100 MB on one line | under 0.5 s | 13.4 ms | 51 MB | 20 MB |

Over SSH at RTT 20 ms, a 100 MB log: first block 48 ms, full index 0.19 s, 14 KB received.

What the editor pays for a 15 MB file: 90 ms to read and transfer, 8 ms to parse, 23 ms to create the Monaco model. A
120 MB model takes 271 ms to create and 0.3 ms per edit, so Monaco is not what sets the 16 MB limit: every buffer copy,
language server message and save carries the whole text.

## In the desktop app

The real WebView2 window on a clone of this repository, driven through `adomnia mcp` (`ide_open_file`) with gopls running.
Time from the MCP call to the first changed pixels; one screen capture costs about 13 ms. "Before" is the build with the
changes above, "after" adds the three fixes below.

| Operation | Samples | Before p50 / max | After p50 / max |
|---|---|---|---|
| Show a 1 MB text file | 8 | 521 / 563 ms | 139 / 199 ms |
| Show a 1 MB Go file (generated, 12,000 one-line functions) | 8 | 460 / 1974 ms | 351 / 1059 ms |
| Show a Go file of this repository | 8 | 139 / 214 ms | 132 / 166 ms |
| Go to File, from the text to the result | 18 | 139 / 146 ms (p95) | 14 / 21 ms (p95) |

- Copilot masked the secrets of every opened or edited text (0.3 s per MB) even when it was off. It now masks only what it sends.
- The context.Context markers kept one-line functions open, so their cost grew with the square of the file: 576 to 24 ms
  on the generated file, 56 to 30 ms on 1 MB of real code. The same fix finds 16 more problems in 1,280 files and loses none.
- Go to File waited 120 ms after each key. It now waits only over SSH.

Also measured: a 500 MB log shows in 79 ms (1 sample). With gopls off, key to frame is 11 ms (p95 15) in a normal file and
14 ms (p95 17) in the 1 MB one. While 10,000 file changes arrive, opening a file stays at 67 ms (5 samples).

## Not changed

Because the measurement showed no gain: three terminals open no further ssh connection; listing 1,000
entries is one request (56 ms at RTT 20 ms); JSON takes 14 ms to encode and decode 8 MiB.

## Follow-up, 2026-12-31

- Go to File: closing the last session on a folder stops its file scan, and a result that arrives after the project
  changed is dropped. Explorer reads (`explorerList`) and the index scan (`fileIndexBuild`) are counted apart in
  `GetWorkspaceLoadPerformance`.
- The helper releases every running request when the connection drops (test with four requests in flight).
- `go test -race` over `codestudio`, `remotessh`, `eclipsepde` and `adomniacli` on Windows found seven races, all in
  the OSGi runtime: stopping it cleared the cached explorer in place while the process exit cleared it too. The report
  is now replaced by a cleared copy.

Repeat: `go test ./internal/codestudio -run '^$' -bench QuickOpen` and, with the fixture up,
`ADOMNIA_REMOTE_SSH_FIXTURE=1 go test -run PerfSharedConnection -v ./internal/remotessh/client/`.
