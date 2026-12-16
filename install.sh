#!/bin/sh
set -eu

add_path() {
    profile=$1
    marker='# lazymcli installer: add local bin to PATH'
    [ ! -f "$profile" ] || ! grep -Fxq -- "$marker" "$profile" || return 0
    printf '\n%s\n%s\n' "$marker" "$2" >> "$profile"
}

configure_path() {
    shell=${SHELL:-}
    path_setup='case ":$PATH:" in
    *:"$HOME/.local/bin":*) ;;
    *) export PATH="$HOME/.local/bin${PATH:+:$PATH}" ;;
esac'
    case ${shell##*/} in
        bash)
            add_path "$HOME/.bashrc" "$path_setup" || return 1
            for profile in "$HOME/.bash_profile" "$HOME/.bash_login" "$HOME/.profile"; do
                if [ -r "$profile" ]; then
                    add_path "$profile" "$path_setup"
                    return
                fi
            done
            add_path "$HOME/.profile" "$path_setup"
            ;;
        zsh) add_path "${ZDOTDIR:-$HOME}/.zshrc" "$path_setup" ;;
        fish)
            conf="${XDG_CONFIG_HOME:-$HOME/.config}/fish/conf.d"
            mkdir -p "$conf" && add_path "$conf/lazymcli-path.fish" 'fish_add_path --path "$HOME/.local/bin"'
            ;;
        sh|dash|ksh|ash|'') add_path "$HOME/.profile" "$path_setup" ;;
        *) return 1 ;;
    esac
}

install_binary() {
    staged=$(mktemp "$bin/.$2.XXXXXX")
    install -m 0755 "$1" "$staged"
    mv -fT -- "$staged" "$bin/$2"
    staged=''
}

has_minio_client() {
    [ -x "$bin/mcli" ] || command -v mcli >/dev/null 2>&1 ||
        command -v minio-client >/dev/null 2>&1
}

run_package_manager() {
    if [ "$(id -u)" = 0 ]; then
        "$@" </dev/null
    elif ! command -v sudo >/dev/null 2>&1; then
        return 1
    elif [ -t 2 ]; then
        sudo "$@" </dev/null
    else
        sudo -n "$@" </dev/null
    fi
}

install_minio_client() {
    if has_minio_client; then
        return
    fi

    if command -v pacman >/dev/null 2>&1; then
        run_package_manager pacman -S --needed --noconfirm minio-client ||
            echo 'Could not install minio-client with pacman; trying the standalone binary.' >&2
    elif command -v apt-get >/dev/null 2>&1 && apt-cache show minio-client >/dev/null 2>&1; then
        run_package_manager apt-get install -y minio-client ||
            echo 'Could not install minio-client with APT; trying the standalone binary.' >&2
    fi
    if has_minio_client; then
        return
    fi

    # SHA-256 digests from the official MinIO Client GitHub release.
    mc_release=RELEASE.2025-08-13T08-35-41Z
    case $arch in
        amd64) mc_checksum=01f866e9c5f9b87c2b09116fa5d7c06695b106242d829a8bb32990c00312e891 ;;
        arm64) mc_checksum=14c8c9616cfce4636add161304353244e8de383b2e2752c0e9dad01d4c27c12c ;;
    esac
    curl -fsSL -o mcli "https://github.com/minio/mc/releases/download/$mc_release/mc.linux-$arch.$mc_release"
    if ! printf '%s  mcli\n' "$mc_checksum" | sha256sum -c --status; then
        echo 'MinIO Client checksum did not match.' >&2
        exit 1
    fi
    install_binary mcli mcli
    printf 'Installed mcli to %s\n' "$bin"
}

main() {
    if [ "$(uname -s)" != Linux ]; then
        echo 'Run install.sh on Linux, or use install.ps1 in PowerShell on Windows.' >&2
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
    install_minio_client
    install_binary lazymcli lazymcli
    printf 'Installed lazymcli v%s to %s\n' "$version" "$bin/lazymcli"
    case :$PATH: in
        *:"$bin":*) ;;
        *)
            if configure_path; then
                printf 'Added %s to PATH for new shells. Open a new terminal to run lazymcli by name.\n' "$bin"
            else
                printf 'Could not configure PATH automatically. Run %s/lazymcli directly.\n' "$bin"
            fi
            ;;
    esac
}

main
