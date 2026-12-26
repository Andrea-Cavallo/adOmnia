#!/usr/bin/env bash
# Build and package a portable Wails 3 Linux target.
#   LINUX_VARIANT=gtk3 (default): GTK3/WebKitGTK 4.1, usable on LTS distributions.
#   LINUX_VARIANT=gtk4: GTK4/WebKitGTK 6.0, the Wails 3 default. Recent distributions
#   only, and the one Linux build that can open the native FluidUI windows (#421).
set -euo pipefail

VERSION="${1:?Usage: $0 <version> [artifact-suffix]}"
ARTIFACT_SUFFIX="${2:-}"

APP_NAME="${APP_NAME:-adomnia}"
BUILD_DATE="${BUILD_DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
GIT_COMMIT="${GIT_COMMIT:-$(git rev-parse HEAD 2>/dev/null || echo unknown)}"
COMPRESS_WITH_UPX="${COMPRESS_WITH_UPX:-0}"
LINUX_VARIANT="${LINUX_VARIANT:-gtk3}"

mkdir -p dist

# Find in Files: stage the pinned ripgrep for this platform (never fatal, the app falls back).
if command -v node >/dev/null 2>&1 && [[ -f scripts/fetch-ripgrep.mjs ]]; then
    node scripts/fetch-ripgrep.mjs || true
fi

package_tarball() {
    local variant="$1"
    local readme_note="$2"
    local basename="${APP_NAME}-${VERSION}-linux-amd64-${variant}${ARTIFACT_SUFFIX}"
    local stage="dist/${basename}"

    rm -rf "$stage"
    mkdir -p "$stage/icons"

    cp bin/adomnia "$stage/adomnia"
    chmod +x "$stage/adomnia"

    if [[ -f build/rg/linux/rg ]]; then
        cp build/rg/linux/rg "$stage/rg"
        chmod +x "$stage/rg"
        mkdir -p "$stage/licenses"
        [[ -f build/rg/linux/LICENSE-MIT ]] && cp build/rg/linux/LICENSE-MIT "$stage/licenses/ripgrep-LICENSE-MIT"
        [[ -f build/rg/linux/UNLICENSE ]] && cp build/rg/linux/UNLICENSE "$stage/licenses/ripgrep-UNLICENSE"
    fi

    for size in 16 24 32 48 64 128 256 512; do
        icon="assets/icons/linux/adOmnia_${size}x${size}.png"
        if [[ -f "$icon" ]]; then
            cp "$icon" "$stage/icons/"
        fi
    done

    cp assets/icons/linux/adomnia-symbolic.svg "$stage/icons/"

    if [[ -f assets/icons/linux/adOmnia_256x256.png ]]; then
        cp assets/icons/linux/adOmnia_256x256.png "$stage/adomnia.png"
    fi

    if [[ -f build/linux/adOmnia.desktop ]]; then
        cp build/linux/adOmnia.desktop "$stage/adomnia.desktop"
    elif [[ -f build/linux/adomnia.desktop ]]; then
        cp build/linux/adomnia.desktop "$stage/adomnia.desktop"
    else
        echo "Missing Linux desktop entry: build/linux/adOmnia.desktop" >&2
        exit 1
    fi

    if [[ -f build/linux/install.sh ]]; then
        cp build/linux/install.sh "$stage/"
        chmod +x "$stage/install.sh"
    fi

    # Require the canonical user-scoped uninstaller; never generate a fallback
    # that could remove a legacy system installation.
    cp build/linux/uninstall.sh "$stage/"
    chmod +x "$stage/uninstall.sh"

    {
        printf '%s\n' 'adOmnia native Linux build'
        printf '\n'
        printf 'Variant: %s\n' "$variant"
        printf '%s\n' "$readme_note"
        printf '\n'
        printf '%s\n' 'This tarball contains a native Linux amd64 executable. The GTK and'
        printf '%s\n' 'WebKitGTK runtime matching the variant above must be available on the'
        printf '%s\n' 'target system.'
        printf '\n'
        printf '%s\n' 'Run ./install.sh as your normal user, WITHOUT sudo.'
        printf '%s\n' 'Installs the application to ~/.local/bin/adomnia and launcher/icons under'
        # shellcheck disable=SC2016  # literal README text: the variable must not expand here
        printf '%s\n' '${XDG_DATA_HOME:-~/.local/share}. This supports consent-based in-app updates.'
        printf '%s\n' 'Run ./uninstall.sh without sudo to remove application files, not user data.'
        printf '%s\n' 'An existing /opt/adomnia installation is left untouched.'
    } > "$stage/README-linux.txt"

    tar -czf "dist/${basename}.tar.gz" -C "$stage" .
    # Bare file name, so `sha256sum -c` works next to the downloaded tarball.
    (cd dist && sha256sum "${basename}.tar.gz" > "${basename}.tar.gz.sha256")
    rm -rf "$stage"
}

build_and_package() {
    local variant="$1"
    local readme_note="$2"
    local build_tags="$3"

    # The root build task also builds the Remote SSH helpers (linux/amd64 +
    # linux/arm64) and stages them for embedding.
    VERSION="${VERSION}" BUILD_DATE="${BUILD_DATE}" GIT_COMMIT="${GIT_COMMIT}" \
        LINUX_BUILD_TAGS="${build_tags}" \
        wails3 task build

    if [[ "$COMPRESS_WITH_UPX" = "1" ]]; then
        upx --best --lzma bin/adomnia
    fi

    package_tarball "$variant" "$readme_note"
}

case "$LINUX_VARIANT" in
    gtk3)
        build_and_package \
            "gtk3-webkitgtk-4.1" \
            "Built against GTK 3 and WebKitGTK 4.1 using the Wails 3 build tag gtk3." \
            "production gtk3"
        ;;
    gtk4)
        build_and_package \
            "gtk4-webkitgtk-6.0" \
            "Built against GTK 4 and WebKitGTK 6.0 (recent distributions). Opens the experimental native FluidUI windows with ADOMNIA_FLUIDUI=1." \
            "production"
        ;;
    *)
        echo "Unknown LINUX_VARIANT: ${LINUX_VARIANT} (expected gtk3 or gtk4)" >&2
        exit 1
        ;;
esac
