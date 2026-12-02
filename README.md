# navi

[![CI](https://github.com/robertocjunior/navi/actions/workflows/ci.yml/badge.svg)](https://github.com/robertocjunior/navi/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/robertocjunior/navi?color=3582BD)](https://github.com/robertocjunior/navi/releases/latest)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0-3582BD)](LICENSE)

A terminal file manager for Linux and WSL with full mouse support and familiar desktop
conventions. Single static binary, no runtime dependencies.

```
 navi  ← → ↑ / › home › maria › projects                    ⌕ Search projects
 Folders                      │ Name ▲                              Size    Modified
 ▾ /                          │ ↰ ..
   ▾ home                     │ ▸ docs/                                     2026-12-01 09:43
     ▾ maria                  │ ▸ src/                                      2026-12-01 09:40
       ▾ projects             │   go.mod                            1.0 KB  2026-12-01 10:42
         ▸ docs               │   main.go                            642 B  2026-12-01 10:11
         ▸ src                │   README.md                         2.1 KB  2026-12-01 10:45
 1 folder, 3 files
 go.mod · 1.0 KB · -rw-r--r-- · modified 2026-12-01 10:42                          F1 Help
```

## Installation

Linux x86_64 or arm64, including WSL:

```sh
curl -fsSL https://raw.githubusercontent.com/robertocjunior/navi/main/install.sh | sh
```

The installer downloads the latest release, verifies its SHA-256 checksum and installs the binary
to `~/.local/bin`. It does not use `sudo` or modify shell profiles.

| Variable | Default | Description |
|---|---|---|
| `NAVI_VERSION` | latest | Release tag to install, e.g. `v0.1.0` |
| `NAVI_INSTALL_DIR` | `~/.local/bin` | Installation directory |

Alternatives:

- Go 1.26+: `go install github.com/robertocjunior/navi@latest`
- Manual: download `navi_linux_<arch>.tar.gz` from [Releases](https://github.com/robertocjunior/navi/releases).

To update, run `navi --update` or run the installer again. To uninstall, remove `~/.local/bin/navi` and, optionally,
`~/.config/navi`.

## Usage

```sh
navi             # open the current directory
navi <path>      # open a specific directory
navi --config    # open the settings panel
navi --update    # check for and install updates
navi --version
```

### Update check and privacy

On startup navi checks for a new release, at most once every 24 hours. The check is a single HTTPS request to
`api.github.com` (`GET /repos/robertocjunior/navi/releases/latest`) with the header `User-Agent: navi/<version>`; no
other data is sent. GitHub can see your IP address, as with any web request. If the check fails (offline, rate limit),
navi waits about six hours before trying again. To disable it, set `check_updates` to `false` in the settings panel
(`navi --config`) or in `~/.config/navi/config.json`. `navi --update` and **File → Check for updates** always query
GitHub, since you ask for them explicitly.

Press **F1** inside navi for the complete list of shortcuts.

## Features

**Navigation**
- Two-pane layout: folder tree and directory contents with size and modification date.
- Mouse support throughout: click, double-click, scroll, right-click menus and drag selection.
- Back, forward and up (buttons, Alt+arrow keys, mouse side buttons).
- Editable address bar (Ctrl+L) that also accepts Windows paths on WSL (`C:\dev`), with Tab completion.
- Sort by name, size or date; folder sizes are calculated when sorting by size.
- Type-ahead selection and recursive search (Ctrl+F) with filters:
  `*.go`, `ext:pdf,docx`, `type:folder|file`, `size:>10MB`, `"exact phrase"`.

**File operations**
- Copy, cut and paste with progress, cancellation and conflict resolution (Replace, Skip, Keep both).
- Move to Trash (freedesktop specification), permanent deletion with confirmation, and undo (Ctrl+Z).
- New file, new folder, rename, compress to ZIP and extract ZIP/TAR archives.
- Properties dialog with editable permissions.
- Files open with the Windows default application on WSL, or with a terminal editor (nano by default).

**System integration** (context menu)

| Action | WSL | Linux desktop | Linux console |
|---|---|---|---|
| Open terminal here | New Windows Terminal tab | Default terminal emulator | Shell in the same terminal |
| Open in file manager | Windows Explorer | `xdg-open` | — |
| Open in VS Code | VS Code (Remote WSL) | `code` | — |

## Configuration

Run `navi --config` to change settings interactively: options are grouped in tabs (Appearance, Files,
Navigation, System; `Tab` or `1`–`4` to switch) and `Space` on the accent color opens a color picker.
Settings are stored in
`~/.config/navi/config.json`. See [docs/CONFIGURATION.md](docs/CONFIGURATION.md) for every option.

## Languages

The interface is available in English and Portuguese (Brazil) and follows the system locale by
default. Translations are plain JSON files in [`locales/`](locales); see
[locales/README.md](locales/README.md) to add a language.

## Security

Releases are built by GitHub Actions and ship with SHA-256 checksums and signed build provenance
attestations (Sigstore). To verify a download:

```sh
gh attestation verify navi_linux_amd64.tar.gz -R robertocjunior/navi
```

See [SECURITY.md](SECURITY.md) for the threat model and how to report a vulnerability.

## Development

```sh
git clone https://github.com/robertocjunior/navi && cd navi
go test ./...
go build -o navi .
```

Requires Go 1.26 or later. See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md),
[docs/ROADMAP.md](docs/ROADMAP.md) and [CONTRIBUTING.md](CONTRIBUTING.md).

## License

Copyright © 2026 robertocjunior. Licensed under the
[GNU Affero General Public License v3.0](LICENSE).
