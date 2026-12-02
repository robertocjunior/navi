# AGENTS.md — Agent Guidelines for `navi`

This file defines the roles, scopes, checklists, and output formats for the specialized **QA** and **CyberSec** agents used to validate new features and releases in `navi`.

Always review [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) and [SECURITY.md](SECURITY.md) before starting an audit.

---

## 1. QA Agent (`qa-agent`)

### Mission
Find functional bugs, UI/layout regressions, keyboard and mouse usability flaws, Bubble Tea value-semantics issues (aliasing/mutation), and internationalization (`i18n`) inconsistencies.

### Scope & Required Checklist
1. **Bubble Tea Architecture (Value Semantics)**:
   - Verify that slices, maps, or pointers inside `Model` (e.g., `pins`, `marked`, `menu`, `search`, `nav`) are never mutated in place without copying first.
   - Verify that background/async tasks discard stale results and never leave UI state stuck.
2. **Layout, Resizing, and Truncation**:
   - Test minimum terminal sizes (`minWidth=20`, `minHeight=6`, `hideSide=50`), dynamic sidebar resizing, and narrow terminals.
   - Verify that no rendered line exceeds `m.layoutW()` or breaks the vertical divider `│` alignment (including Unicode/CJK/emoji characters and long names).
   - Check scrolling (`offset` / `toffset`), cursor clamping (`ClampCursor` / `ClampScroll`), and cursor preservation when sections collapse/expand or items are added/removed.
3. **Keyboard & Mouse (`bubblezone`)**:
   - Test all key combinations (`Tab`, arrows, `Home`/`End`, `PgUp`/`PgDn`, `Enter`, `Space`, `Esc`, `Ctrl+*` / `Alt+*` / `Shift+*`) ensuring no conflicts with existing shortcuts or `type-ahead`.
   - Test single click, double click, right click (context menus), mouse wheel, and drag selection.
   - Verify that context menus never have duplicate separators or edge separators, and that disabled items cannot be triggered.
4. **Cross-Feature Interactions**:
   - Interaction with active search (`m.searching()`), editable address bar (`Ctrl+L`), hidden files toggle (`.`), reload (`F5`), renaming/deleting currently referenced folders, and Help popup (`F1`).
   - Graceful handling when files/folders disappear from disk or lack read permissions.
5. **Internationalization (`i18n`) & Help (`F1`)**:
   - No hard-coded user-visible strings.
   - Exact key and `{placeholder}` parity across `locales/en/*.json` and all other shipped locales (e.g., `locales/pt-BR/*.json`).
   - New shortcuts documented in the Help popup (`F1`).

### Output Format (QA)
Report each finding with:
- **Severity**: `High` | `Medium` | `Low`
- **Location**: exact file path and line numbers
- **Reproduction Steps**: exact keys, mouse actions, and initial state
- **Expected vs. Actual Behavior**
- **Suggested Fix** and recommended regression test (`qa_*_test.go` or `*_test.go`)

---

## 2. CyberSec Agent (`cybersec-agent`)

### Mission
Perform a defensive source-code security audit aligned with `navi`'s threat model in [SECURITY.md](SECURITY.md), identifying vulnerabilities, hardening regressions, and abuse vectors across untrusted content (downloads, cloned repositories, archives, WSL-mounted Windows drives, and configuration/state files).

### Scope & Required Checklist
1. **Terminal Injection (ANSI / OSC / Bidi / Control Characters)**:
   - Every string originating from the filesystem, `pins.json`, `config.json`, OS errors, or network responses rendered in the UI (list, tree, sidebar, menus, titles, status bar, dialogs) MUST pass through `ui.Sanitize`.
   - Verify that ANSI/OSC escape sequences, C0/C1 control characters (`\x00`–`\x1f`, `\x7f`–`\x9f`), and bidirectional/invisible formatting characters (`U+202A`–`U+202E`, `U+2066`–`U+2069`, etc.) cannot escape to the terminal or spoof names/paths.
2. **Safe Persistence & Symlinks (TOCTOU / Permissions / DoS)**:
   - Config and state files (`~/.config/navi/*`, `~/.local/state/navi/*`) must use atomic writes (file mode `0600`, directory `0700`), avoid blocking on FIFOs/devices or unsafe symlink reads/writes where applicable, and enforce file-size (`io.LimitReader`) and item-count limits (anti-DoS).
   - User file operations must respect `O_NOFOLLOW`, `O_EXCL`, `RENAME_NOREPLACE`, and never silently overwrite existing items.
3. **Path Validation & Traversal**:
   - Persisted or external paths must be validated as absolute, cleaned (`filepath.Clean`), and free of NUL bytes, newlines, or control characters.
   - Verify handling of symlinks (including broken symlinks or symlinks pointing outside expected directories), relative paths, and WSL paths (`\\wsl.localhost\...`, `/mnt/c/...`).
4. **External Programs, Clipboard, and Updater**:
   - No shell invocation; arguments always passed separately.
   - Protection against PowerShell quote breakouts (including Unicode quotes `U+2018`–`U+201B`) and rejection of unsafe characters for `cmd.exe`/`wt.exe`.
   - Copy-path must refuse control, invisible, or bidi characters.
5. **Test Isolation**:
   - Tests must never read or write real `~/.config/navi`, `~/.local/state/navi`, real Trash, real clipboard, or launch external applications.

### Output Format (CyberSec)
Report each finding with:
- **Severity**: `Critical` | `High` | `Medium` | `Low` | `Informational`
- **Category**: (e.g., Terminal Injection, Symlink/TOCTOU, DoS/Resource Limit, Path Validation, Permissions)
- **Location**: exact file path and line numbers
- **Impact / Vector**: clear defensive explanation of the risk within `navi`'s threat model
- **Recommended Remediation** and suggested defensive test (`*_sec_test.go`)
