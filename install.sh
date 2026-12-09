#!/bin/sh
set -eu

main() {
    if [ "$(uname -s)" != Linux ]; then
        echo 'lazymcli release binaries require Linux.' >&2
        exit 1
    fi
    case $(uname -m) in
        x86_64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) echo 'Unsupported architecture: expected x86-64 or ARM64.' >&2; exit 1 ;;
    esac

    repo=https://github.com/chicuong2412/lazymcli
    release=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$repo/releases/latest")
    version=${release#"$repo/releases/tag/v"}
    case $version in
        ''|*[!0-9.]*) echo 'Could not resolve the latest release version.' >&2; exit 1 ;;
    esac
    download="$repo/releases/download/v$version"
    archive="lazymcli_v${version}_linux_${arch}.tar.gz"

    tmp=$(mktemp -d)
    staged=''
    trap 'rm -rf -- "$tmp"; if [ -n "$staged" ]; then rm -f -- "$staged"; fi' EXIT
    trap 'exit 1' HUP INT TERM
    cd "$tmp"
    curl -fsSL -o "$archive" "$download/$archive"
    curl -fsSL -o SHA256SUMS "$download/SHA256SUMS"
    checksum=$(sha256sum "./$archive")
    if ! grep -Fxq -- "$checksum" SHA256SUMS; then
        echo 'Release archive checksum did not match.' >&2
        exit 1
    fi
    tar -xzf "$archive" lazymcli

    bin="$HOME/.local/bin"
    mkdir -p "$bin"
    staged=$(mktemp "$bin/.lazymcli.XXXXXX")
    install -m 0755 lazymcli "$staged"
    mv -fT -- "$staged" "$bin/lazymcli"
    printf 'Installed lazymcli v%s to %s\n' "$version" "$bin/lazymcli"
    case :$PATH: in
        *:"$bin":*) ;;
        *) printf 'Add %s to PATH to run lazymcli by name.\n' "$bin" ;;
    esac
    if ! command -v mcli >/dev/null 2>&1; then
        echo 'Install the official mcli binary separately and put it on PATH.'
    fi
}

main
