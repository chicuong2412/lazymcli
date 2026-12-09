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
        *)
            if configure_path; then
                printf 'Added %s to PATH for new shells. Open a new terminal to run lazymcli by name.\n' "$bin"
            else
                printf 'Could not configure PATH automatically. Run %s/lazymcli directly.\n' "$bin"
            fi
            ;;
    esac
    if ! command -v mcli >/dev/null 2>&1; then
        echo 'Install the official mcli binary separately and put it on PATH.'
    fi
}

main
