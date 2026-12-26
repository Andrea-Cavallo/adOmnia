# FluidUI evaluation (issue #421, Phase 1)

Goal: move adOmnia off the WebView step by step, with Wails FluidUI, the GPU toolkit that draws windows in Go. The move stays incremental and reversible, and measurable results drive it. The React frontend stays the default and the fallback until a native module proves it is better.

Status on branch `feat/wails-3.2-fluidui`, 2026-12-26.

## 1. Wails 3.2.0 upgrade: done

| Item | Result |
|---|---|
| `github.com/wailsapp/wails/v3` | v3.1.0 → v3.2.0 |
| `@wailsio/runtime` (version-locked) | 3.1.0 → 3.2.0 |
| CLI pin (CI, docs, `check-wails-version.mjs`) | v3.2.0, consistent |
| Regenerated bindings | byte-identical: no change to the Go ↔ TypeScript contract |
| `go build` / `go vet` (Linux `-tags gtk3`, Windows) | pass |
| GTK3 / WebKitGTK 4.1 (Linux release target) | still supported in 3.2.0 |

## 2. First native module: Log Viewer (priority Critical)

| Piece | Where | Role |
|---|---|---|
| View and loader | `internal/fluidlog` | FluidUI tree: text filter, level filter, virtualized list, status bar. Reads `internal/logindex`, the same engine as the WebView Log Inspector. No duplicated logic. |
| Window | `internal/nativewindow` | Opens the module in its own window, behind a feature flag and a platform check. |
| Binding | `nativeui_bindings.go` | `App.NativeUIStatus()`, `App.OpenNativeLogViewer(path)` |
| Entry point | Log Inspector › Large file › **Native window** (beta) | Shown only when the flag is on and the build supports it. |

**Feature flag:** start adOmnia with `ADOMNIA_FLUIDUI=1`. Without it nothing changes for the user.

**Memory cap:** one window holds at most 100,000 matching records. Past that, the status bar asks you to refine the filter. The file itself is never loaded: it is read from the on-disk index.

Tests: `go test -race ./internal/fluidlog ./internal/nativewindow`. They cover paging, the row cap, errors, cancellation, filters on a real file and a headless mount and layout of the FluidUI tree.

## 3. Native shell: the main window is FluidUI (beta)

With `ADOMNIA_FLUIDUI=1`, on Windows, macOS and the GTK4 Linux build, the main window is now native. No WebView draws it.

- **Sidebar:** the same categories as the web rail, as an expandable tree. The badge says where a module runs: a chip for native modules, an outward arrow for those that still open a web window.
- **Tabs and docking:** native modules open as tabs. Drag a tab to split, dock or float it. Closing a tab releases its resources (the log index).
- **adOmnia theme:** the colours come from `internal/themes`, the same tokens the web app uses. Graphite (default), Anthracite and Light follow the active theme.
- **Modules not ported yet** open in their own web window (`internal/panelwindow`), with all their features. Code Studio and Settings open the classic window.
- **Classic window:** it starts hidden. "Classic adOmnia" shows it; closing it only hides it. Closing the shell quits the app.
- **Safe fallback:** if the shell cannot open, the classic window comes back. The GTK3 build and a run without the flag behave as before.

Code: `internal/nativeshell` (UI, catalogue, theme, no desktop dependency, headless tests) and `internal/nativewindow/shell_native.go` (window, dialogs, web fallback). A test checks that every web module in the sidebar exists in the frontend rail (`frontend/src/lib/navigation.ts`).

Bug found along the way: `logindex` read the index file without the lock while `Close` cleared it. Closing a log during indexing was a data race; it now takes the file under the lock.

## 4. Findings

### Linux: FluidUI needs GTK4, so there are now two Linux builds

On Linux, FluidUI draws only in a GTK4 host. The adOmnia LTS build uses `-tags gtk3` (WebKitGTK 4.1). With that tag, Wails refuses a FluidUI window with `ErrUnsupportedPlatform`.

What we did:

- **GTK3 build (LTS, default):** `internal/nativewindow` does not link the toolkit at all. The button stays hidden, and `OpenNativeLogViewer` returns a clear reason.
- **New GTK4 build** `adomnia-<version>-linux-amd64-gtk4-webkitgtk-6.0.tar.gz`: built on ubuntu-24.04 in `build.yml` (tags) and `release.yml` (manual), with `LINUX_VARIANT=gtk4 build/linux/package-native-tarballs.sh`. The native window opens there.
- **Updater:** the GTK4 package is listed in the signed manifest under the platform `linux-gtk4`. A GTK4 install never replaces itself with the GTK3 binary. Older GTK3 clients ask for `linux` and never see it. The manifest still requires the three original platforms.
- **Verified locally:** the GTK4 tarball builds end to end. The binary links `libgtk-4` and `libwebkitgtk-6.0` and starts. The native Log Viewer draws off-screen under Xvfb with the software renderer (`llvmpipe`, verified by FluidUI), on a 50,000-record file.

### Binary size

Measured with `-ldflags "-s -w" -tags production`:

| Platform | Before | After | Delta |
|---|---|---|---|
| Linux GTK3 | 99.1 MB | 99.1 MB | 0 (toolkit excluded) |
| Linux GTK4 (full app, real frontend) | 330.1 MB (GTK3 equivalent) | 349.8 MB | +20 MB |
| Windows amd64 | 100.8 MB | 120.8 MB | **+20 MB** |

The +20 MB on Windows is the GPU renderer, fonts and widgets. It is the price of the experiment for a single-executable product. If the module does not earn it, the alternative is a `fluidui` build tag that keeps the toolkit out of release builds.

### New dependencies

All MIT, so compatible with the project license: `charmbracelet/x/{ansi,conpty,xpty}`, `clipperhouse/*`, `lucasb-eyer/go-colorful`, `mattn/go-runewidth`, `srwiley/rasterx`, `ebitengine/hideconsole`, `hajimehoshi/bitmapfont`, `go-text/typesetting-utils`. The MCP SDK (`modelcontextprotocol/go-sdk`) is pulled in only by FluidUI's dev automation and not by a `production` build.

### Toolkit maturity

- The API is rich: lists, tables, tree, terminal, diff, markdown, rich text, charts, docking/resizable panels, skins and themes, accessibility.
- It is marked **experimental**, and the API "may change". We pin an exact version and keep the module behind a flag.
- `Property` values are safe from any goroutine. The Log Viewer loader writes rows from a goroutine with no extra synchronization.

## 5. Baseline: current engine (to compare against)

`ADOMNIA_LOGINDEX_BENCH_MB=256 go test ./internal/logindex -run TestBenchmarkLargeFile -v` on linux/amd64, 4 CPUs:

| Measure | Value |
|---|---|
| Fixture | 256 MB, 2,518,744 records |
| Indexing | 5.23 s (49 MB/s), index 57.6 MB |
| First page | 12 ms |
| Heap after indexing | 2.1 MB |
| Filter level=error (200 rows) | 1 ms |
| Full-text scan without hits | 2.1 s |
| Cancel indexing | 52 ms |

The engine is shared, so these numbers apply to both UIs. The comparison that matters is on the UI side: startup time, RSS memory, idle CPU and fps while scrolling, WebView vs native. It has to be measured on Windows and macOS, where the native window draws.

## 6. Next steps

1. **Manual check on Windows and macOS** with `ADOMNIA_FLUIDUI=1`: open a large log, scroll, filter, close the window (the index must be released).
2. **UI measurements** (startup, RSS, CPU, fps) WebView vs native, on the same file.
3. Watch the first GTK4 tarball from CI on a real desktop (Ubuntu 24.04 / Fedora).
4. **Native shell:** switch theme live, restore the dock layout (`SaveJSON`/`RestoreJSON`), open the last modules on startup.
5. Next module only if the numbers justify it: Dashboard or Kafka Monitor (Phase 4).
