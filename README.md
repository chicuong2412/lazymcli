# lazymcli

Read-only MinIO terminal browser. Go and Bubble Tea handle the UI; the official `mcli` binary handles S3 and credentials.

## Run

Install Go 1.26+ and put the official `mcli` binary on `PATH`. Use a dedicated read-only service account for each alias.

```sh
go build .
./lazymcli                 # Choose an alias
./lazymcli prod-reader     # Browse buckets in an alias
./lazymcli prod-reader/uploads  # Open a bucket without listing all buckets
./lazymcli --version
```

| Key | Action |
| --- | --- |
| `j` / `k` or `↓` / `↑` | Move or scroll one row down / up |
| `Ctrl+D` / `u` or `Ctrl+U` | Scroll half a page down / up |
| `Ctrl+F` / `Ctrl+B` or `Page Down` / `Page Up` | Scroll a full page down / up |
| `gg` / `G` or `Home` / `End` | Jump to top / bottom |
| `l`, `→`, or `Enter` | Open alias, bucket, or folder; show object metadata |
| `h` or `←` | Go up one level or close metadata |
| `Esc` | Go back or cancel current operation |
| `?` or `F1` | Show shortcuts for the current screen |
| `f` | Filter the loaded list by name as you type |
| `/` | Recursively search current prefix by name wildcard, e.g. `*.pdf` |
| `y` | Copy selected object's `alias/bucket/key` path |
| `Space` | Mark or unmark highlighted file |
| `a` (Aliases screen) | Add an S3-compatible provider |
| `a` | Toggle marks for objects in the current list or filter |
| `d` | Open local folder picker for marked files, or highlighted file if none are marked |
| `r` | Refresh |
| `q` | Quit |

On the Aliases screen, press `a` or click **Add Provider**. Enter an unused alias name, the endpoint URL (for example, `https://minio.example.com`), an access key, and a secret key. Use `Tab` or click to move between fields, then choose **Save Provider**. Both keys are masked and passed to `mcli` through stdin. The alias is saved to `mcli`'s config using S3v4; opening it checks connectivity and permissions.

The browser honors `MC_CONFIG_DIR` and existing `MC_HOST_*` aliases. It delegates credential storage to `mcli` and keeps object operations read-only. There is no telemetry or automatic updater. The service account's policy is the server-side security boundary: grant only permitted bucket listing and object reads. `s3:ListAllMyBuckets` is only needed when browsing the alias's bucket list.

Vim scrolling works in browser lists, object metadata, and the folder picker. In text fields, `Ctrl+U` clears input.

`f` matches names case-insensitively in loaded aliases, buckets, objects, or search results. Press `Enter` to keep the filter or `Esc` to cancel editing. After applying a filter, `Esc` clears it. Marks survive filtering; downloads include all marked objects, including ones hidden by the filter.

`y` also works from object metadata. It uses `wl-copy` when available in a local Wayland session, otherwise the terminal's OSC 52 clipboard support.

The folder picker starts in the launch directory. Use `l` or `Enter` to open folders, `h` or `Backspace` to go up, or `p` to type a path. Press `s` to save into the current folder. For one file, `n` opens Save As to change its filename or path.

In mouse-capable terminals, scroll with the wheel, click a folder to open it, and click a file's checkbox to mark it. Click a filename to highlight it. The underlined footer actions are clickable, including **All/None**, **Download**, and **Save Here**.

The destination folder must already exist and support hard links. Files in a batch keep their original names and save independently. Existing files are never overwritten; failures leave affected files marked for retry.

## Releases

Start with `v0.1.0` after merging to `main` and smoke-testing with the official `mcli`. Release when a fix or feature is ready. Before `v1.0.0`, use patch bumps (`v0.1.1`) for fixes and minor bumps (`v0.2.0`) for features or breaking changes. Use `v1.0.0` once CLI behavior is stable enough to support compatibility.

From an up-to-date `main`, publish by pushing an annotated version tag. Push one release tag at a time:

```sh
git tag -a v0.1.0 -m 'Release v0.1.0'
git push origin v0.1.0
```

GitHub Actions tests the tagged commit and publishes Linux `amd64` and `arm64` archives, SHA-256 checksums, and keyless signed build provenance. The archive contains `lazymcli`; install `mcli` separately. Local builds report `dev` unless built with an explicit version.

Verify a downloaded archive before extracting it:

```sh
gh attestation verify lazymcli_v0.1.0_linux_amd64.tar.gz --repo chicuong2412/lazymcli
```
