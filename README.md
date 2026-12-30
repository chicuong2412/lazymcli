# lazymcli

MinIO terminal browser with file uploads and downloads. Go and Bubble Tea handle the UI; the official `mcli` binary handles S3 and credentials.

## Install on Linux

```sh
curl -fsSL https://github.com/chicuong2412/lazymcli/releases/latest/download/install.sh | sh
```

The installer detects x86-64 or ARM64, verifies the release archive, and installs `lazymcli` to `~/.local/bin`. It reuses an existing MinIO Client (`mcli` or `minio-client`). If one is missing, it tries to install `minio-client` with APT on Debian/Ubuntu or pacman on Arch Linux; this step may prompt for `sudo`. If the package is unavailable or the command fails, the installer downloads a verified `mcli` to `~/.local/bin` without needing admin access.

The installer adds `~/.local/bin` to your shell's startup configuration if needed. Open a new terminal for the PATH change to take effect.

## Install on Windows

From PowerShell:

```powershell
Invoke-WebRequest -Uri 'https://github.com/chicuong2412/lazymcli/releases/latest/download/install.ps1' -OutFile "$env:TEMP\lazymcli-install.ps1"
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$env:TEMP\lazymcli-install.ps1"
```

The installer checks the release archive and installs `lazymcli.exe` and, if needed, `mcli.exe` to `%LOCALAPPDATA%\lazymcli\bin`. It adds that folder to your user PATH without administrator rights. Open a new terminal and run `lazymcli`. On ARM64, the bundled download of MinIO Client requires Windows 11 for x64 emulation.

Both installers are published with the [GitHub release](https://github.com/chicuong2412/lazymcli/releases/latest).

## Updates

- `lazymcli update` upgrades standalone Linux releases installed at `~/.local/bin/lazymcli`. It verifies the release archive's SHA-256 checksum before replacing the binary. Other installations show upgrade guidance. You can also rerun the installer to upgrade.
- `lazymcli update check` always fetches the latest GitHub release. In the TUI, click **U Check for Updates** on the Aliases screen (**U Check** in compact mode), or press uppercase `U` while browsing. These checks report availability without installing anything.

Configure the theme and startup checks in `~/.config/lazymcli/config.yaml` (or `$XDG_CONFIG_HOME/lazymcli/config.yaml`):

```yaml
theme: default
updates:
  mode: notify
  cacheMaxAge: 1h
```

`off` disables startup checks. `notify` (default) shows available updates. `auto` installs updates for standalone installations and shows guidance for others. Restart `lazymcli` after an update to use the new version.

`cacheMaxAge` controls how long startup checks reuse a cached GitHub release lookup. Use a positive duration such as `15m`, `1h`, or `2h30m`. Manual checks ignore the cache. Development builds can check the latest release manually; rebuild from source to update them.

## Build from source

Install Go 1.26+ and put the MinIO Client on `PATH`.

```sh
go build .
./lazymcli                 # Choose an alias
./lazymcli prod-reader     # Browse buckets in an alias
./lazymcli prod-reader/uploads  # Open a bucket without listing all buckets
./lazymcli --version
```

`main.go` is the entry point, `cmd/` handles CLI arguments, and `internal/` contains the TUI, `mcli` client, YAML config, and release updater.

| Key | Action |
| --- | --- |
| `j` / `k` or `↓` / `↑` | Move or scroll one row down / up |
| `Ctrl+D` / `u` or `Ctrl+U` | Scroll half a page down / up |
| `Ctrl+F` / `Ctrl+B` or `Page Down` / `Page Up` | Scroll a full page down / up |
| `gg` / `G` or `Home` / `End` | Jump to top / bottom |
| `l`, `→`, or `Enter` | Open alias, bucket, or folder; show object metadata |
| `h` or `←` | Go up one level or close metadata |
| `Esc` | Go back or cancel current operation |
| `?` or `F1` | Open keybindings for the current screen; `/` filters, `Esc` closes |
| `t` | Choose Default, Gruvbox, Dracula, or Tokyo Night theme |
| `U` (`Shift+U`) | Check for updates |
| `f` | Filter the loaded list by name as you type |
| `/` | Recursively search current prefix by name wildcard, e.g. `*.pdf` |
| `y` | Copy selected object's `alias/bucket/key` path |
| `Space` | Mark or unmark highlighted file |
| `a` (Aliases screen) | Add an S3-compatible provider |
| `a` | Toggle marks for objects in the current list or filter |
| `d` | Open local folder picker for marked files, or highlighted file if none are marked |
| `i` | Select local files and choose where to upload them |
| `r` | Refresh |
| `q` | Quit |

On the Aliases screen, press `a` or click **Add Provider**. Enter an unused alias name, the endpoint URL (for example, `https://minio.example.com`), an access key, and a secret key. Use `Tab` or click to move between fields, then choose **Save Provider**. Both keys are masked and passed to `mcli` through stdin. The alias is saved to `mcli`'s config using S3v4; opening it checks connectivity and permissions.

The browser honors `MC_CONFIG_DIR` and existing `MC_HOST_*` aliases. It delegates credential storage to `mcli`. There is no telemetry. Use a read-only service account for browsing and downloading. For uploads, grant `s3:PutObject` on the intended destination. `s3:ListAllMyBuckets` is only needed when browsing the alias's bucket list.

Vim scrolling works in browser lists, object metadata, and the folder picker. In text fields, `Ctrl+U` clears input.

Press `t` or click **Theme** to open the theme picker over the browser. Use `↑` / `↓` or `j` / `k` to preview, then `Enter` to apply or `Esc` to cancel. Clicking a theme also applies it. The selected theme is saved in `config.yaml` and restored when you reopen lazymcli. Use `lazymcli --theme tokyo-night` to override the saved theme for one launch. Dracula and Tokyo Night set a full-screen background. Default and Gruvbox use your terminal background outside the panel.

`f` matches names case-insensitively in loaded aliases, buckets, objects, or search results. Press `Enter` to keep the filter or `Esc` to cancel editing. After applying a filter, `Esc` clears it. Marks survive filtering; downloads include all marked objects, including ones hidden by the filter.

`y` also works from object metadata. It uses `wl-copy` when available in a local Wayland session, otherwise the terminal's OSC 52 clipboard support.

The folder picker starts in the launch directory. Use `l` or `Enter` to open folders, `h` or `Backspace` to go up, or `p` to type a path. Press `s` to save into the current folder. For one file, `n` opens Save As to change its filename or path.

Press `i` or click **Upload** to open the local file picker. Mark files with `Space` or click their checkboxes; marks survive moving between local folders. Press `n` (**Next**) and browse to the destination bucket or folder. Press `s` (**Upload Here**), then `Enter` to confirm. Files keep their local names and may replace objects with the same names in that destination. Failed files stay selected for retry.

Inside a bucket, press `m` (**New Folder**), enter a path relative to the current folder (such as `reports/2026`), and press `Enter`. Empty folders are stored as zero-byte S3 objects with keys ending in `/`.

In mouse-capable terminals, scroll with the wheel, click a folder to open it, and click a file's checkbox to mark it. Click a filename to highlight it. The underlined footer actions are clickable, including **All/None**, **Download**, and **Save Here**.

The destination folder must already exist and support hard links. Files in a batch keep their original names and save independently. Existing files are never overwritten; failures leave affected files marked for retry.
