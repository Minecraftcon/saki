#!/bin/sh
set -eu

# Portable build script for saki (Termux, Linux hosts, and static cross-builds).
# All builds default to CGO_ENABLED=0 for libc-agnostic static binaries.

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
cd "$SCRIPT_DIR"

# Detect Termux
IS_TERMUX=0
if [ -n "${TERMUX_VERSION:-}" ] || [ -d "/data/data/com.termux/files/usr" ]; then
    IS_TERMUX=1
fi

# Defaults (customizable via env vars or CLI flags)
TARGETOS="${TARGETOS:-}"
TARGETARCH="${TARGETARCH:-}"
GOARM_VAL="${GOARM:-}"
OUTPUT="${OUTPUT:-}"
INSTALL="${INSTALL:-0}"
BUILD_ALL="${BUILD_ALL:-0}"
RUN_TESTS="${RUN_TESTS:-0}"
PKG="${PKG:-./cmd/saki}"
LDFLAGS="${LDFLAGS:--s -w}"
EXTRA_FLAGS="${EXTRA_FLAGS:-}"
NETRESET="${NETRESET:-0}"

usage() {
    cat <<EOF
Usage: ./build.sh [options]

Options:
  --os <os>          Target OS (linux, android, darwin, ...). Default: host GOOS
  --arch <arch>      Target arch (amd64, arm64, arm, 386, riscv64, ...). Default: host GOARCH
  --goarm <5|6|7>    GOARM value when building for 32-bit arm (default: 7)
  --out <path>       Output binary path (default: ./saki)
  --all              Build static libc-agnostic binaries into ./dist/ for:
                     linux/amd64, linux/arm64, linux/arm (v7), linux/riscv64, android/arm64
  --install          Install built binary (\$PREFIX/bin on Termux, /usr/local/bin or ~/.local/bin on Linux)
                     and the saki skill to ~/.agents/skills/saki/SKILL.md (only if missing or differs)
  --netreset         Bundle the netwatch network-reset watcher (-tags netreset; auto-enabled on Android/Termux)
  --test             Run 'go test ./...' before building
  -h, --help         Show this help message

Environment overrides:
  TARGETOS, TARGETARCH, GOARM, OUTPUT, INSTALL=1, BUILD_ALL=1, RUN_TESTS=1,
  PKG (default: ./cmd/saki), LDFLAGS (default: -s -w), EXTRA_FLAGS

Examples:
  ./build.sh
  ./build.sh --install
  ./build.sh --os linux --arch arm64 --out ./dist/saki-arm64
  ./build.sh --all
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        --os)
            [ $# -ge 2 ] || { echo "error: --os requires a value" >&2; exit 1; }
            TARGETOS="$2"; shift 2 ;;
        --arch)
            [ $# -ge 2 ] || { echo "error: --arch requires a value" >&2; exit 1; }
            TARGETARCH="$2"; shift 2 ;;
        --goarm)
            [ $# -ge 2 ] || { echo "error: --goarm requires a value" >&2; exit 1; }
            GOARM_VAL="$2"; shift 2 ;;
        --out)
            [ $# -ge 2 ] || { echo "error: --out requires a value" >&2; exit 1; }
            OUTPUT="$2"; shift 2 ;;
        --all)
            BUILD_ALL=1; shift ;;
        --install)
            INSTALL=1; shift ;;
        --netreset)
            NETRESET=1; shift ;;
        --test)
            RUN_TESTS=1; shift ;;
        -h|--help)
            usage; exit 0 ;;
        *)
            echo "error: unknown option: $1" >&2
            usage >&2
            exit 1 ;;
    esac
done

# Ensure Go is available
if ! command -v go >/dev/null 2>&1; then
    echo "error: 'go' not found in PATH." >&2
    if [ "$IS_TERMUX" -eq 1 ]; then
        echo "hint: install with: pkg install golang" >&2
    fi
    exit 1
fi

HOST_GOOS="$(go env GOOS)"
HOST_GOARCH="$(go env GOARCH)"

# Map uname -m fallback if needed
normalize_arch() {
    case "$1" in
        x86_64|amd64) echo "amd64" ;;
        aarch64|arm64) echo "arm64" ;;
        armv7l|armv6l|arm) echo "arm" ;;
        i386|i686|386) echo "386" ;;
        riscv64) echo "riscv64" ;;
        *) echo "$1" ;;
    esac
}

if [ -z "$TARGETOS" ]; then
    TARGETOS="$HOST_GOOS"
fi
if [ -z "$TARGETARCH" ]; then
    TARGETARCH="$(normalize_arch "$HOST_GOARCH")"
fi

if [ "$RUN_TESTS" = "1" ]; then
    echo "Running tests..."
    go test ./...
fi

build_one() {
    os="$1"
    arch="$2"
    out="$3"
    arm="${4:-}"

    mkdir -p "$(dirname -- "$out")"
    cgo="${CGO_ENABLED:-0}"
    vcs_flag=""
    if [ "$os" = "android" ] || [ "$IS_TERMUX" -eq 1 ] || [ "$arch" = "arm" ]; then
        vcs_flag="-buildvcs=false"
    fi
    tags_flag=""
    if [ "$os" = "android" ] || [ "$IS_TERMUX" -eq 1 ] || [ "$NETRESET" = "1" ]; then
        case " $EXTRA_FLAGS " in
            *"netreset"*) ;;
            *) tags_flag="-tags netreset" ;;
        esac
    fi
    if [ "$arch" = "arm" ] && [ -z "${CGO_ENABLED:-}" ]; then
        cgo=1
    fi
    if [ "$IS_TERMUX" -eq 1 ] && [ "$os" = "$HOST_GOOS" ] && [ -z "${CGO_ENABLED:-}" ]; then
        if command -v clang >/dev/null 2>&1 || command -v gcc >/dev/null 2>&1; then
            cgo=1
            if [ -z "${CC:-}" ] && command -v clang >/dev/null 2>&1; then
                export CC=clang
            fi
        fi
    fi
    echo "Building $out (GOOS=$os GOARCH=$arch CGO_ENABLED=$cgo${arm:+ GOARM=$arm}${vcs_flag:+ $vcs_flag}${tags_flag:+ $tags_flag})..."

    # shellcheck disable=SC2086
    if [ "$arch" = "arm" ] && [ -n "$arm" ]; then
        CGO_ENABLED="$cgo" GOOS="$os" GOARCH="$arch" GOARM="$arm" \
            go build -trimpath $vcs_flag $tags_flag -ldflags "$LDFLAGS" $EXTRA_FLAGS -o "$out" "$PKG"
    else
        CGO_ENABLED="$cgo" GOOS="$os" GOARCH="$arch" \
            go build -trimpath $vcs_flag $tags_flag -ldflags "$LDFLAGS" $EXTRA_FLAGS -o "$out" "$PKG"
    fi
}

if [ "$BUILD_ALL" = "1" ]; then
    build_one linux   amd64   ./dist/saki-linux-amd64
    build_one linux   arm64   ./dist/saki-linux-arm64
    build_one linux   arm     ./dist/saki-linux-armv7   "${GOARM_VAL:-7}"
    build_one linux   riscv64 ./dist/saki-linux-riscv64
    build_one android arm64   ./dist/saki-android-arm64
    echo "Done. Static binaries written to ./dist/"
    exit 0
fi

if [ -z "$OUTPUT" ]; then
    OUTPUT="./saki"
fi
if [ "$TARGETARCH" = "arm" ] && [ -z "$GOARM_VAL" ]; then
    GOARM_VAL="7"
fi

build_one "$TARGETOS" "$TARGETARCH" "$OUTPUT" "$GOARM_VAL"

if [ "$INSTALL" = "1" ]; then
    if [ "$IS_TERMUX" -eq 1 ]; then
        DEST="${PREFIX:-/data/data/com.termux/files/usr}/bin/saki"
    elif [ -w /usr/local/bin ]; then
        DEST="/usr/local/bin/saki"
    else
        DEST="$HOME/.local/bin/saki"
        mkdir -p "$HOME/.local/bin"
    fi
    install -m 755 "$OUTPUT" "$DEST"
    echo "Installed to $DEST"

    # Auto-install the saki skill where the skills loader looks
    # (~/.agents/skills/<name>/SKILL.md): only when missing or the
    # existing copy differs from the repo copy, so an up-to-date skill
    # is left untouched and a stale one is refreshed by reinstalling.
    SKILL_SRC="$SCRIPT_DIR/skills/saki/SKILL.md"
    SKILL_DEST="$HOME/.agents/skills/saki/SKILL.md"
    if [ -f "$SKILL_SRC" ]; then
        if [ ! -f "$SKILL_DEST" ]; then
            mkdir -p "$(dirname -- "$SKILL_DEST")"
            cp "$SKILL_SRC" "$SKILL_DEST"
            echo "Installed saki skill to $SKILL_DEST"
        elif cmp -s "$SKILL_SRC" "$SKILL_DEST"; then
            echo "saki skill already up to date: $SKILL_DEST"
        else
            cp "$SKILL_SRC" "$SKILL_DEST"
            echo "Updated saki skill: $SKILL_DEST"
        fi
    else
        echo "warning: saki skill source not found ($SKILL_SRC); skipping skill install" >&2
    fi

    # Auto-install/update WebUI assets into ~/.saki/webui so the binary
    # stays lean without embedding ~36MB of static assets.
    WEBUI_SRC="$SCRIPT_DIR/internal/server/webui"
    WEBUI_DEST="$HOME/.saki/webui"
    if [ -d "$WEBUI_SRC" ]; then
        mkdir -p "$WEBUI_DEST"
        if command -v rsync >/dev/null 2>&1; then
            rsync -a --delete "$WEBUI_SRC/" "$WEBUI_DEST/"
        else
            rm -rf "$WEBUI_DEST"
            cp -r "$WEBUI_SRC" "$WEBUI_DEST"
        fi
        echo "Synced WebUI to $WEBUI_DEST"
    fi
fi

echo "Done: $OUTPUT"
