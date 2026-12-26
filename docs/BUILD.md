# Build adOmnia from Source

adOmnia is a Wails 3 desktop application with a Go backend and a React/TypeScript frontend.

[Documentation hub](README.md) · [Contributing](../CONTRIBUTING.md) · [Install a release build](INSTALL.md)

## Requirements

- Go `1.27.5` (the version declared in `go.mod`; includes the standard-library fixes for GO-2026-6859 and GO-2026-7037…7052)
- Node.js 22.13.0+ and npm
- Wails CLI `v3.2.0`
- Native WebView development packages for the target OS

Install the pinned Wails CLI:

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
```

## Development and checks

```bash
wails3 task dev
npm --prefix frontend test
npm --prefix frontend run build
npm --prefix frontend run check:startup
node scripts/check-wails-version.mjs
go build ./... && go test ./...
```

`check-wails-version.mjs` fails when `docs/BUILD.md`, `README.md`, `AGENTS.md`
or a workflow names a Wails version different from the one pinned in `go.mod`.
CI runs it on every build.

## Production builds

The Taskfile is the canonical build interface. It generates bindings, builds the
frontend, and then builds the native executable for the current platform.

```bash
wails3 task build
wails3 task package
```

Every platform build first compiles the two Linux Remote SSH helpers (amd64, arm64) and embeds them in the executable,
also for `package`, `windows:installer` and the release workflows.

Set release metadata through environment variables:

```bash
VERSION=1.2.3 BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)" GIT_COMMIT="$(git rev-parse HEAD)" wails3 task build
```

Windows produces `bin/adomnia.exe`. macOS packaging produces an `.app` bundle;
use `scripts/build-macos.sh <version>` on a macOS host for the universal DMG.

### Windows installer

The per-user setup (`build/windows/installer/adomnia.nsi`) needs NSIS 3
(`winget install NSIS.NSIS` or `choco install nsis`):

```powershell
$env:VERSION = "1.2.3"; wails3 task windows:installer
# or, from an existing bin\adomnia.exe:
./scripts/build-windows-installer.ps1 -Version 1.2.3
```

It writes `dist/adomnia-<version>-windows-amd64-setup.exe`. The script also
compiles on Linux with `makensis` (`apt install nsis`) for a quick syntax check:
`makensis -WX -DVERSION=1.2.3 -DVI_VERSION=1.2.3.0 build/windows/installer/adomnia.nsi`.

## Linux

Local builds (`./build.sh` or `wails3 task build`) use Wails 3's default
GTK4/WebKitGTK 6.0 backend:

```bash
sudo apt-get install build-essential libgtk-4-dev libwebkitgtk-6.0-dev pkg-config
./build.sh
./bin/adomnia
```

Linux selects `GDK_BACKEND=wayland` for Wayland sessions and `x11` for X11
sessions, regardless of the titlebar choice (no XWayland fallback). Legacy
`app-xwayland` settings load as `app`; workspace/settings schemas stay compatible.
With no detected session, GTK keeps its backend selection. App titlebar buttons
are currently frontend-rendered, not native `GtkWindowControls`. For native
theme shadows and rounded corners, select **System titlebar** and restart;
the exact decorations depend on GTK, the window manager and compositor.
Frameless app chrome does not inherit them.

Local builds do not install desktop entries or icons. GTK4 uses desktop
integration for the application icon: the project's `build/linux/adOmnia.desktop`
is packaged and installed as `adomnia.desktop`, with `Icon=adomnia` and
`StartupWMClass=adomnia`, matching the Linux program name (case-sensitive).
For a manually maintained desktop entry, use the filename `adomnia.desktop`,
point `Exec` to your binary and `Icon` to the installed icon name or an absolute
icon path. GTK4 windows also explicitly select the embedded `adomnia` icon from
an in-memory GTK icon resource, so the native window icon does not depend on
installing PNG files in the user's profile. Desktop launchers still use the
`.desktop` entry. After replacing `assets/icons/linux/adOmnia_256x256.png`,
regenerate the embedded resource with:

```bash
glib-compile-resources internal/nativeicon/icons.gresource.xml --sourcedir=assets/icons/linux --target=internal/nativeicon/icons.gresource
```

The Linux build disables GDK deprecation annotations
(`-DGDK_DISABLE_DEPRECATION_WARNINGS`) because Wails still uses deprecated X11
accessors for window placement. This suppresses those upstream warnings, not
other compiler diagnostics, and does not replace the deprecated APIs.

To explicitly test the compatibility backend instead:

```bash
LINUX_BUILD_TAGS='production gtk3' ./build.sh
```

Release packaging deliberately selects the supported `gtk3` compatibility tag,
which links against GTK3/WebKitGTK 4.1 and is available on current LTS
distributions and CI runners.

```bash
sudo apt-get install build-essential libayatana-appindicator3-dev libgtk-3-dev libwebkit2gtk-4.1-dev pkg-config
bash build/linux/package-native-tarballs.sh 1.2.3
```

The package is named `adomnia-<version>-linux-amd64-gtk3-webkitgtk-4.1.tar.gz`.

A second Linux package targets GTK4/WebKitGTK 6.0 (Ubuntu 24.04, Fedora 39 and
later). It is the only Linux build that can open the experimental native FluidUI
windows (`ADOMNIA_FLUIDUI=1`, issue #421):

```bash
sudo apt-get install build-essential libgtk-4-dev libwebkitgtk-6.0-dev pkg-config
LINUX_VARIANT=gtk4 bash build/linux/package-native-tarballs.sh 1.2.3
```

It is named `adomnia-<version>-linux-amd64-gtk4-webkitgtk-6.0.tar.gz`. Its updater
package (`-linux-amd64-gtk4-update.zip`) is listed in the manifest under the
platform `linux-gtk4`, so each Linux build updates only with its own variant.

## CI releases

The release workflows build Windows, Linux GTK3/WebKitGTK 4.1, Linux GTK4/WebKitGTK 6.0 and universal
macOS artifacts on their native runners. Cross-compiling macOS desktop builds
from Windows or Linux is not supported because Wails needs Xcode and CGO.

`.github/workflows/release.yml` packages updater ZIPs and signs
`update-manifest.json` using the `ADOMNIA_UPDATE_SIGNING_KEY` secret via
`cmd/update-manifest`. The matching Ed25519 public key must be pinned in the
installed application (`internal/update/trust.go` or the build-time
`internal/update.PublicKey` override). Keep the private key out of source control.
Unsigned/missing manifests are not installable by the in-app updater.

The Windows job also builds the setup with `scripts/build-windows-installer.ps1`.
When the `WINDOWS_CERTIFICATE` (base64 `.pfx`) and `WINDOWS_CERTIFICATE_PASSWORD`
secrets are set, `scripts/sign-windows.ps1` Authenticode-signs `adomnia.exe` before
it is packaged, then the setup; without them the binaries stay unsigned and the
job only logs a notice. The PR build compiles the same installer, so a broken
script fails the PR, not the release.

The release is uploaded as a draft and published in a final step, after a check
that every download and `update-manifest.json` are present: the in-app updater
and the install scripts never see a half-uploaded release. The tag must be
`v<major>.<minor>.<patch>[-prerelease]`; any other tag fails the first job.

The workflow includes `scripts/install.sh` and `scripts/install.ps1` in release
assets before generating `SHA256SUMS.txt`. These bootstrap scripts check release
checksums, not manifest signatures; see [INSTALL.md](INSTALL.md) for consent,
backup and package-manager limitations. Offline Linux installer checks:

```bash
python3 -B -m unittest discover -s scripts -p test_install.py
```
