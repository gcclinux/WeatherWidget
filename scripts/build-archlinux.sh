#!/usr/bin/env bash
#
# scripts/build-archlinux.sh — Build and package WeatherWidget for Arch Linux
#                               using the archlinux/PKGBUILD (makepkg).
#
# Usage:
#   ./scripts/build-archlinux.sh [--local] [build|install|srcinfo]
#
#   --local   Build from the current working tree instead of the GitHub tag.
#   build     (default) Bump pkgver, refresh checksums, run makepkg, and copy
#             the resulting .pkg.tar.zst into scripts/build/.
#   install   Same as build, then install the package with `pacman -U`.
#   srcinfo   Only regenerate archlinux/.SRCINFO from the current PKGBUILD.
#
# By default, the PKGBUILD fetches its source from the tagged GitHub release
# (https://github.com/gcclinux/WeatherWidget/archive/refs/tags/vX.Y.Z.tar.gz),
# so the tag for the requested version must already be pushed to GitHub.
# Use --local to package the current working tree instead.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
PKG_DIR="$PROJECT_ROOT/archlinux"
BUILD_DIR="$SCRIPT_DIR/build"
LOCAL_BUILD_DIR=""

cleanup() {
    if [ -n "$LOCAL_BUILD_DIR" ]; then
        rm -rf "$LOCAL_BUILD_DIR"
    fi
}
trap cleanup EXIT

APP_VERSION="$(cat "$PROJECT_ROOT/release" 2>/dev/null | tr -d '[:space:]')"
if [ -z "$APP_VERSION" ]; then
    APP_VERSION="1.0.6"
fi

require_cmd() {
    if ! command -v "$1" >/dev/null 2>&1; then
        echo "    ERROR: '$1' not found. Install it with: pacman -S $2"
        exit 1
    fi
}

bump_pkgver() {
    echo "==> Setting pkgver=$APP_VERSION in PKGBUILD..."
    sed -i "s/^pkgver=.*/pkgver=$APP_VERSION/" "$PKG_DIR/PKGBUILD"
    if ! grep -q "^pkgrel=" "$PKG_DIR/PKGBUILD"; then
        sed -i "/^pkgver=/a pkgrel=1" "$PKG_DIR/PKGBUILD"
    fi
}

refresh_checksums() {
    echo "==> Refreshing sha256sums (downloads source tarball for v$APP_VERSION)..."
    require_cmd updpkgsums pacman-contrib
    (cd "$PKG_DIR" && updpkgsums)
}

gen_srcinfo() {
    echo "==> Generating .SRCINFO..."
    (cd "$PKG_DIR" && makepkg --printsrcinfo > .SRCINFO)
    echo "    Created: $PKG_DIR/.SRCINFO"
}

run_makepkg() {
    local local_source="$1"
    shift
    local extra_args=("$@")
    local makepkg_dir="$PKG_DIR"
    local cleanup_local_source=0

    if [ "$local_source" = "1" ]; then
        LOCAL_BUILD_DIR="$(mktemp -d)"
        makepkg_dir="$LOCAL_BUILD_DIR"
        cleanup_local_source=1

        local source_dir="WeatherWidget-$APP_VERSION"
        local source_archive="weatherwidget-$APP_VERSION-local.tar.gz"
        echo "==> Creating package source from local working tree..."
        tar \
            --exclude='./.git' \
            --exclude='./scripts/build' \
            --exclude='./archlinux/src' \
            --exclude='./archlinux/pkg' \
            --exclude='./archlinux/*.pkg.tar.zst' \
            --transform="s,^\.,$source_dir," \
            -C "$PROJECT_ROOT" -czf "$makepkg_dir/$source_archive" .

        cp "$PKG_DIR/PKGBUILD" "$makepkg_dir/PKGBUILD"
        sed -i "s/^pkgver=.*/pkgver=$APP_VERSION/" "$makepkg_dir/PKGBUILD"
        local source_checksum
        source_checksum="$(sha256sum "$makepkg_dir/$source_archive" | awk '{print $1}')"
        sed -i \
            -e "s|^source=.*|source=('$source_archive')|" \
            -e "s|^sha256sums=.*|sha256sums=('$source_checksum')|" \
            "$makepkg_dir/PKGBUILD"
    fi

    echo "==> Running makepkg..."
    require_cmd makepkg pacman
    (cd "$makepkg_dir" && makepkg --cleanbuild -f --syncdeps --noconfirm "${extra_args[@]}")

    mkdir -p "$BUILD_DIR"
    local built_pkg
    built_pkg="$(cd "$makepkg_dir" && ls -t weatherwidget-*.pkg.tar.zst 2>/dev/null | head -1)"
    if [ -z "$built_pkg" ]; then
        echo "    ERROR: no .pkg.tar.zst produced by makepkg."
        exit 1
    fi
    local output_pkg="weatherwidget-archlinux-${built_pkg#weatherwidget-}"
    cp "$makepkg_dir/$built_pkg" "$BUILD_DIR/$output_pkg"
    echo "    Created: $BUILD_DIR/$output_pkg"

    if [ "$cleanup_local_source" = "1" ]; then
        rm -rf "$LOCAL_BUILD_DIR"
        LOCAL_BUILD_DIR=""
    fi
}

main() {
    local target="build"
    local local_source=0
    local positional_count=0
    local arg

    for arg in "$@"; do
        case "$arg" in
            --local)
                local_source=1
                ;;
            build|install|srcinfo)
                target="$arg"
                positional_count=$((positional_count + 1))
                ;;
            *)
                echo "Usage: $0 [--local] [build|install|srcinfo]"
                exit 1
                ;;
        esac
    done

    if [ "$positional_count" -gt 1 ]; then
        echo "Usage: $0 [--local] [build|install|srcinfo]"
        exit 1
    fi

    case "$target" in
        srcinfo)
            if [ "$local_source" = "1" ]; then
                echo "    ERROR: --local is only valid for build or install."
                exit 1
            fi
            gen_srcinfo
            ;;
        build)
            if [ "$local_source" = "0" ]; then
                bump_pkgver
                refresh_checksums
            fi
            run_makepkg "$local_source"
            if [ "$local_source" = "0" ]; then
                gen_srcinfo
            fi
            ;;
        install)
            if [ "$local_source" = "0" ]; then
                bump_pkgver
                refresh_checksums
            fi
            run_makepkg "$local_source" --install
            if [ "$local_source" = "0" ]; then
                gen_srcinfo
            fi
            ;;
    esac

    echo ""
    echo "==> Done."
}

main "$@"
