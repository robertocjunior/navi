# Changelog

All notable changes to this project are documented in this file. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project adheres to
[Semantic Versioning](https://semver.org/).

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

[0.4.0]: https://github.com/robertocjunior/navi/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/robertocjunior/navi/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/robertocjunior/navi/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/robertocjunior/navi/releases/tag/v0.1.0
