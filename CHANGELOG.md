# Changelog

All notable changes to this project are documented in this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project adheres to
[Semantic Versioning](https://semver.org/).

## [1.2.2] - 2026-12-04

Codename: **master_sword**. Security and stability release: update if you use 1.2.1 or earlier.

### Security
- On WSL, opening a file with Windows now resolves symbolic links before checking the extension, verifies the target is a regular file, and re-checks the resolved Windows path returned by `wslpath -w`, preventing a benign-looking symlink (such as `README.txt -> payload.bat`) from executing dangerous files on the Windows host. Also strips NTFS Alternate Data Stream suffixes (`:...`) and blocks macro-enabled Office formats (`.docm`, `.xlsm`, `.pptm`, `.dotm`, `.xltm`, `.potm`) and Windows scriptlets/libraries (`.wsc`, `.ps2`, `.ps2xml`, `.dll`, `.ocx`).
- Validated cached updater release tags and codenames against strict patterns and sanitized version strings rendered in all updater states (`installing`, `done`, etc.) to prevent terminal escape injection from a tampered cache file.
- Opened archives with `O_NONBLOCK` in `archive.Extract` before validating `IsRegular()`, preventing a FIFO named like an archive from blocking extraction indefinitely.
- Sanitized the configuration path printed in `navi --help` / CLI usage output.
- Hardened user locale loading (`~/.config/navi/locales`) to skip symlinks and FIFOs (`O_NOFOLLOW | O_NONBLOCK`, regular-file check) and cap file count and per-file size.
- Tightened existing configuration directory permissions to `0700` on atomic save, rejected control/invisible/bidi characters in `WriteLastDir`, and hardened `install.sh` with strict `NAVI_VERSION` validation and `mktemp` temporary binaries.

### Fixed
- Copying, cutting, and copying paths (`Ctrl+C`, `Ctrl+X`, `Ctrl+Shift+C`/`Alt+C`) from the sidebar now resolve the highlighted pinned folder or tree folder accurately when pinned folders are present, instead of indexing `trows` directly by the sidebar cursor.
- Background explorer tasks (paste, delete, trash, undo, compress/extract, search, folder sizes) and background update checks continue completing cleanly while Settings or the Updater are open instead of dropping completion messages.
- Discarding unsaved language changes in Settings now reverts the active UI language back to the saved setting.
- Changing `start_dir` in-app via Settings now takes effect immediately on exit (`config.Get().StartDir`), and changing `sort_by` to `"size"` starts folder-size calculation immediately.
- Renaming a folder inside `navi` now updates matching and nested pinned folder paths automatically.
- `Alt+Enter` (Properties) now works on focused pinned and tree items in the sidebar.
- Fixed Bubble Tea value-semantics aliasing in Settings (`bufs`) and Explorer (`marked`, `op`, `drag`, `sepDrag`, search-mode rename).
- Fixed Updater popup layout overflow on narrow/short terminals (`20x6`, `20x10`, `30x8`), re-armed the spinner on Retry, added a generation ID to ignore stale check responses, and added a localized Retry key hint on check errors.
- Removed the duplicate `Delete` / `Shift+Delete` entry in the F1 Help popup and eliminated a flaky assertion in `TestPermissionsSymlinkReadOnly`.

## [1.2.1] - 2026-12-02

Codename: **master_sword**.

### Security
- On WSL, many more file types that run code or trigger risky actions when opened by Windows are no longer handed to the Windows default app and open in the editor instead: Python and other scripts (`.py`, `.pyw`, `.pl`, `.rb`…), app packages and installers (`.appx`, `.msix`, `.appinstaller`, `.diagcab`…), disk images (`.iso`, `.img`, `.vhd`, `.vhdx`), `.rdp`, themes and search connectors (NTLM leaks), and Office add-ins (`.xll`, `.xlam`, `.ppam`). Trailing dots and spaces in the name (`a.exe.`) no longer bypass the check.
- Copy, move between partitions and extraction into a new folder create everything through descriptors (`os.Root`): a destination folder swapped for a symbolic link while the operation runs (shared folder writable by others) can no longer redirect files or the final permission change elsewhere.
- The update-check cache is read without following symbolic links and without blocking on FIFOs.

### Fixed
- Tests: expanded behavioral and security test coverage across `config`, `i18n`, `fileops`, `archive`, `explorer`, and `updater`; the updater checksum test now fails if checksum comparison is disabled; PowerShell NUL and config size-limit tests check specific errors; new tests cover cross-partition moves (`EXDEV`) and symlink-swap resistance.

## [1.2.0] - 2026-12-02

Codename: **master_sword**.

### Added
- Windows-style **Pinned** folders section (`Fixados` in Portuguese) at the top of the sidebar, starting empty and appearing as soon as a folder is pinned. Supports collapsing/expanding, unified keyboard and mouse navigation with the folder tree, duplicate-name disambiguation, and persistence in `~/.config/navi/pins.json`.
- `Ctrl+D` shortcut to pin/unpin the selected folder, sidebar item, or current folder; `Shift+↑`/`Shift+↓` to reorder pinned items in the sidebar.
- Context menu actions to pin/unpin folders (from the file list, current folder area, and sidebar) and to reorder or unpin pinned items.
- [AGENTS.md](AGENTS.md) documenting QA and CyberSec audit checklists and guidelines.

### Security
- Hardened `config.Load`, `config.LoadPins`, and `config.ReadLastDir` to reject symlinks, FIFOs/devices (`O_NOFOLLOW | O_NONBLOCK`, regular-file check), and oversized files.
- Enforced strict path validation (`ValidPinPath`, rejecting invalid UTF-8, C0/C1 control characters, and invisible/bidi characters) and a `MaxPins` cap (100) to prevent UI/CPU DoS.
- Sanitized CLI warning and error output written to `stderr` in `main.go`.

## [1.1.1] - 2026-12-02

Codename: **master_sword**. Security release: update if you use 1.1.0 or earlier.

### Security
- Updated `golang.org/x/text` to v0.44.0, fixing an infinite loop on invalid input reachable from the file search ([GO-2026-5970](https://pkg.go.dev/vuln/GO-2026-5970)) and a panic in `x/text/secure/precis` ([GO-2026-6629](https://pkg.go.dev/vuln/GO-2026-6629)).
- Release binaries are built with Go 1.27.4 (pinned by the `toolchain` line in `go.mod`), so they include the latest standard library security fixes.
- Updated `golang.org/x/sys` to v0.50.0 ([GO-2026-5024](https://pkg.go.dev/vuln/GO-2026-5024), Windows-only code that navi does not call; updated so scans come back clean).
- CI and the release workflow run `govulncheck` and fail when the code reaches a known vulnerability.

### Changed
- Building from source now requires Go 1.26 or later.

## [1.1.0] - 2026-12-02

Codename: **master_sword**.

### Changed
- Multi-selected items in the file list are now highlighted across the whole row (with the `✓` mark kept), in a shade derived from the accent color and dimmed when the list does not have focus. Cut items that are selected are shown in italics.

## [1.0.0] - 2026-12-02

Codename: **master_sword**. First stable release: the configuration file and command-line options are unchanged from 0.6.0, so existing setups keep working.

### Added
- Settings panel organized in tabs: **Appearance**, **Files**, **Navigation** and **System**. Switch with `Tab`/`Shift+Tab`, `Ctrl+←`/`Ctrl+→`, `Alt+1`–`Alt+4`, `1`–`4` (when not typing in a field) or by clicking a tab.
- Color picker for the accent color: press `Space` on the field or click its swatch to choose from a spectrum grid or a row of basic colors, with a side-by-side preview of the new and current color and its hex/RGB value. Works with keyboard and mouse; `Enter` applies, `Esc` cancels and `Ctrl+S` applies and saves.
- Unsaved-change markers (`•`) on each modified setting and on the tabs that contain changes, kept visible even when narrow terminals shorten the tab labels.

### Changed
- `Tab` and `Shift+Tab` in the settings panel now switch tabs; use `↑`/`↓` to move between settings.
- `Ctrl+C` inside the color picker leaves the settings panel (asking before discarding unsaved changes), as it does elsewhere.
- The key hints and the accent color description mention the new shortcuts.

### Fixed
- On narrow terminals the color picker keeps the cursor on the colors that are actually drawn, for both keyboard and mouse.
- Opening the color picker and applying the same color no longer marks a lowercase accent color from an older configuration file as modified.
- The configuration file path is no longer shown twice when a button is focused.

## [0.6.0] - 2026-12-02

Codename: **Link**.

### Added
- Resize the folder tree by dragging the vertical divider with the mouse. The new width applies to the current session only (`sidebar_width` in `config.json` stays the startup default); `Esc` cancels the drag and double-clicking the divider restores the configured width.

### Fixed
- On wide terminals (more than 150 columns) the divider follows the pointer while dragging; the 45-column cap now applies only to the configured width.
- A drag whose button release was lost (released outside the window, or a window opened by a key mid-drag) no longer stays active: a key, a new left click or pointer movement with no button held ends it, so the next click acts normally instead of resizing the sidebar.

## [0.5.1] - 2026-12-02

Codename: **Link**.

### Fixed
- The help window responds immediately to clicks: its layout is cached instead of being recomputed for every mouse movement (the Close button appeared unresponsive while pointer events queued up).
- `Ctrl+,` (settings) and `Ctrl+Shift+C` (copy path) work in terminals that use the CSI-u keyboard protocol (kitty, WezTerm, foot).
- Network errors in the updater are shown as short, translated messages.
- Development builds no longer offer to replace themselves with a release.
- The **File** button is no longer highlighted after its menu closes.
- Changing `mouse_hover` in the settings applies immediately.

### Security
- Windows PowerShell never receives file names inside the script (Unicode quote injection); text travels in an environment variable.
- The updater only downloads from the project's own release URLs (tag validated, URLs rebuilt), verifies the extracted binary is an ELF executable, preserves permissions and uses per-phase timeouts.
- Update check cache: future-dated entries are ignored, the file is size-limited, failures are cached (about six hours or per `Retry-After`) and the state directory is kept at mode `0700`.
- Strict SemVer parsing and precedence; pre-releases are never offered to stable versions.
- Copy path refuses paths with control or bidirectional characters.
- Release workflow: validated tag and codename, separate test and release jobs with least-privilege permissions, actions pinned to commit SHAs, Dependabot for GitHub Actions, pre-release tags published as pre-releases.

## [0.5.0] - 2026-12-01

Codename: **Link**.

### Added
- Two-row top bar with the `navi` badge and clickable **File** dropdown (`Settings`, `Check for updates`, `Quit`), plus a clickable update badge when a newer release is available.
- Larger Back/Forward/Up navigation buttons (`◀`, `▶`, `▲`) and a shaded background across the clickable address bar.
- In-app Settings panel (`Ctrl+,` / `Alt+,` or `File → Settings`) with live reload of language, accent color, hidden files, and sorting without restarting `navi`.
- In-app Updater (`File → Check for updates` or clicking the update badge) and silent daily background update check cached in `~/.local/state/navi/update_check.json` (`check_updates` setting).

## [0.4.0] - 2026-12-01

Codename: **Link**.

### Added
- Context menu actions **Copy path** (Linux/WSL) and **Copy Windows path** (WSL only, via `wslpath -w`).
- Keyboard shortcut `Ctrl+Shift+C` (and `Alt+C` fallback) to copy focused/selected item paths (or current/tree folder path) to the system clipboard (`wl-copy`/`xclip`/`xsel` on Linux, Windows clipboard on WSL).
- WSL-only `copy_path_format` setting (`linux` default, `windows` optional) in `navi --config`; hidden and locked to Linux on plain Linux.

## [0.3.0] - 2026-12-01

Codename: **Link**.

### Added
- Interactive self-updater via `navi --update`: checks GitHub Releases, displays a mouse- and keyboard-driven confirmation popup (`en` and `pt-BR`), verifies SHA-256 checksums, and atomically replaces the installed binary.

### Fixed
- Release workflow now fetches the tag object explicitly so release codenames appear in `navi --version` and GitHub Release titles.

## [0.2.0] - 2026-12-01

Codename: **Link**.

### Added
- GitHub Pages site (`docs/index.html`) with an interactive two-pane terminal preview.
- Maintainer release guide (`docs/RELEASING.md`).
- Optional release codename support in `navi --version` and GitHub Release titles via `Codename:` in annotated tags.

## [0.1.0] - 2026-12-01

Initial release.

### Added
- Two-pane file manager (folder tree and directory contents) with mouse support.
- Copy, cut and paste with progress, cancellation and conflict resolution.
- Trash (freedesktop specification), permanent deletion and undo.
- Recursive search with wildcard, extension, type and size filters.
- Navigation history, editable address bar, column sorting, folder sizes and type-ahead.
- Context menu actions: new file and folder, rename, compress and extract, properties with
  permission editing, open terminal, file manager and VS Code.
- Settings panel (`navi --config`) and English and Portuguese (Brazil) translations.
- Installer script and signed release artifacts.

[1.2.2]: https://github.com/robertocjunior/navi/compare/v1.2.1...v1.2.2
[1.2.1]: https://github.com/robertocjunior/navi/compare/v1.2.0...v1.2.1
[1.2.0]: https://github.com/robertocjunior/navi/compare/v1.1.1...v1.2.0
[1.1.1]: https://github.com/robertocjunior/navi/compare/v1.1.0...v1.1.1
[1.1.0]: https://github.com/robertocjunior/navi/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/robertocjunior/navi/compare/v0.6.0...v1.0.0
[0.6.0]: https://github.com/robertocjunior/navi/compare/v0.5.1...v0.6.0
[0.5.1]: https://github.com/robertocjunior/navi/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/robertocjunior/navi/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/robertocjunior/navi/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/robertocjunior/navi/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/robertocjunior/navi/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/robertocjunior/navi/releases/tag/v0.1.0
