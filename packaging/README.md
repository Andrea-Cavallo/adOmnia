# Packaging & distribution channels

adOmnia ships portable artifacts from GitHub Releases (see `docs/BUILD.md`).
This directory holds the manifests that publish adOmnia to package managers, so
users can install it with `brew`, `scoop`, `snap` or `flatpak` instead of
downloading a binary by hand.

The manifest files are **templates**: `__VERSION__` and `__SHA256_*__` are
placeholders replaced by the release automation (`.github/workflows/packaging.yml`)
or by hand (see "Update a manifest by hand" below).

| Channel | Manifest | Repo the file must live in | Store account needed |
|---|---|---|---|
| WinGet (Windows) | `winget/AndreaCavallo.adOmnia.yaml` | `microsoft/winget-pkgs` (pull request from the fork) | no |
| Scoop (Windows) | `scoop/adomnia.json` | `Andrea-Cavallo/scoop-bucket` (bucket) | no |
| Homebrew (macOS) | `homebrew/Casks/adomnia.rb` | `Andrea-Cavallo/homebrew-tap` (tap) | no |
| Homebrew (Linuxbrew) | `homebrew/Formula/adomnia.rb` | same tap | no |
| Snap (Linux) | `snap/snapcraft.yaml` | this repo (built by snapcraft) | yes (Snap Store) |
| Flatpak (Linux) | `flatpak/com.adomnia.app.yml` | this repo or a dedicated flatpak repo | yes (Flathub) |

## Versioning

`__VERSION__` is the release version **without** the leading `v` (e.g. `0.9.65`).
Release asset URLs follow the pattern in `.github/workflows/release.yml`:

- Windows: `adomnia-<version>-windows-amd64.exe`
- Linux: `adomnia-<version>-linux-amd64-gtk3-webkitgtk-4.1.tar.gz`
- macOS: `adomnia-<version>-macos-universal.dmg`

The placeholders map to per-asset SHA-256 checksums:

- `__SHA256_WINDOWS__` → the `.exe` (Scoop)
- `__SHA256_LINUX__` → the Linux tarball (Homebrew formula, Snap, Flatpak)
- `__SHA256_MACOS__` → the DMG (Homebrew cask)

## Scoop

The bucket is [`Andrea-Cavallo/scoop-bucket`](https://github.com/Andrea-Cavallo/scoop-bucket):

```powershell
scoop bucket add adomnia https://github.com/Andrea-Cavallo/scoop-bucket
scoop install adomnia
```

It updates itself: its `Update` workflow checks the latest stable release every six hours and bumps
version, URL and hash from `SHA256SUMS.txt`, with the bucket's own `GITHUB_TOKEN`. `scoop/adomnia.json`
here is the template it started from; change both when the manifest changes shape.

## WinGet

`AndreaCavallo.adOmnia` is in [`microsoft/winget-pkgs`](https://github.com/microsoft/winget-pkgs/tree/master/manifests/a/AndreaCavallo/adOmnia):

```powershell
winget install AndreaCavallo.adOmnia
```

Every stable release opens the pull request for the new version (see Automation): the manifests of the
last merged version with version, URL, SHA-256 and release date bumped. A moderator merges it, usually
within a day or two.

## Homebrew

The tap is [`Andrea-Cavallo/homebrew-tap`](https://github.com/Andrea-Cavallo/homebrew-tap) (`Casks/adomnia.rb`):

```bash
brew install --cask andrea-cavallo/tap/adomnia
```

Every stable release updates it (see Automation). The app is not notarized yet, so Gatekeeper may warn.
The Linux formula template is not published: it depends on `webkit2gtk@4.1`, which Homebrew does not have.

## Snap

`snap/snapcraft.yaml` packages the prebuilt Linux tarball. Build and publish:

```bash
sudo snap install snapcraft --classic
snapcraft login          # Snap Store account, once
cd packaging/snap
snapcraft                # builds adomnia_<version>_amd64.snap
snapcraft upload --release=stable adomnia_<version>_amd64.snap
```

Notes:

- The app is confined (`confinement: strict`) and plugs the desktop, network,
  x11/wayland and home interfaces. `stage-packages` bundles GTK 3 / WebKitGTK
  4.1 so the prebuilt binary resolves its runtime.
- Publishing requires a Canonical account and registering the `adomnia` name.

## Flatpak

`flatpak/com.adomnia.app.yml` packages the prebuilt tarball against the
`org.gnome.Platform//46` runtime (which carries WebKitGTK 4.1). Build and run
locally without Flathub:

```bash
flatpak-builder --user --install --force-clean builddir com.adomnia.app.yml
flatpak run com.adomnia.app
```

Notes:

- This manifest downloads the release tarball at build time (checksummed). It is
  suitable for a self-hosted remote.
- **Flathub requires building from source** (no network downloads at install,
  reproducible source builds). `flatpak/com.adomnia.app.source.yml` is the
  source-build manifest for that path; it needs `go mod vendor` and a vendored
  `node_modules` committed to the repo before it builds offline (see the header
  comments in that file), plus a Flathub submission and review.

## Update a manifest by hand

For a given `<version>`, run the bundled renderer (Git Bash / WSL / Linux / macOS):

```bash
bash packaging/render.sh 0.9.65
```

It downloads the three release assets, computes their SHA-256 checksums and
writes the finished manifests into `out/` (Scoop `adomnia.json`, Homebrew
`Casks-adomnia.rb` and `Formula-adomnia.rb`, plus `snapcraft.yaml` and
`com.adomnia.app.yml`). Drop those into the bucket/tap repos or use them for
`snapcraft` / `flatpak-builder`.

Or by hand: download the three assets, then

```bash
v=<version>
sha256sum adomnia-$v-windows-amd64.exe
sha256sum adomnia-$v-linux-amd64-gtk3-webkitgtk-4.1.tar.gz
sha256sum adomnia-$v-macos-universal.dmg
```

and replace `__VERSION__`, `__SHA256_WINDOWS__` (`sha256:<hex>` for Scoop),
`__SHA256_LINUX__` and `__SHA256_MACOS__` in the matching manifests.

## Automation

`.github/workflows/packaging.yml` is called by the release build once the files are up
(or by hand: `gh workflow run packaging.yml -f tag=v1.2.3`):

- **Homebrew:** renders the cask with the DMG checksum and pushes it to the tap. Needs the repository
  secret `PACKAGING_PAT` (fine-grained, Contents read/write on `homebrew-tap`).
- **WinGet:** opens the winget-pkgs pull request from the `Andrea-Cavallo/winget-pkgs` fork. Needs the
  repository secret `WINGET_TOKEN`, a classic token with the `public_repo` scope (fine-grained tokens
  cannot open pull requests on another owner's repository). Without it the job only leaves a notice.

Scoop needs nothing here: the bucket updates itself. Snap and Flatpak are not auto-published: Snap
needs `snapcraft upload` from a machine logged into the store, and Flatpak/Flathub needs a source build
and review.
