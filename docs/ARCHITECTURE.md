# Architecture

navi is a [Bubble Tea](https://github.com/charmbracelet/bubbletea) application (Elm architecture:
`Model` → `Update(msg)` → `View()`), rendered with Lip Gloss. Mouse hit-testing uses
[bubblezone](https://github.com/lrstanley/bubblezone): clickable areas are wrapped with
`zone.Mark` in `View` and resolved with `zone.Get(id).InBounds(msg)` in `Update`.

## Packages

| Package | Responsibility |
|---|---|
| `main` | Startup: settings, language, start directory, program options |
| `internal/cli` | Command-line parsing |
| `internal/config` | Settings model, defaults, validation and persistence |
| `internal/settings` | Settings panel (`navi --config`) |
| `internal/i18n` | Translation catalogs, language selection, `T` and `N` |
| `locales` | Embedded translation files (`locales/<lang>/*.json`) |
| `internal/app` | Root model; forwards messages to the explorer |
| `internal/explorer` | File manager user interface |
| `internal/ui` | Colors, terminal-safe text sanitization and truncation |
| `internal/fileops` | Copy and move with conflict policies; never overwrites implicitly |
| `internal/trash` | Trash implementation (freedesktop.org specification) |
| `internal/archive` | ZIP creation and ZIP/TAR extraction with safety limits |
| `internal/opener` | Opening files, terminals, file managers and VS Code per environment |

## internal/explorer

`Model` is a value type, as is idiomatic in Bubble Tea: methods return an updated copy. State held
through pointers (menus, dialogs) is copied before mutation.

| Files | Responsibility |
|---|---|
| `explorer.go` | Model, navigation, base keyboard and mouse handling, layout and rendering |
| `fs.go`, `tree.go` | Directory reading, sorting, lazily loaded folder tree |
| `ext.go` | Extension points: key, mouse and message hooks, modal dialogs, menu items, help lines |
| `nav_*.go` | History, column sorting, type-ahead, address bar, folder sizes |
| `ops_*.go`, `clipboard.go`, `delete.go`, `rename.go`, `newfile.go` | Clipboard, conflicts, Trash, undo, create and rename |
| `sys_*.go`, `open.go` | Opening files and system integration |
| `arch_*.go`, `props.go` | Archives, properties and permissions |
| `menu.go`, `help.go`, `search.go`, `drag.go` | Context menu, help, search, drag selection |

### Extension points

Each feature group (`nav`, `ops`, `sys`, `arch`) owns a state field in `Model` and hooks that run
before the default handling (`<group>KeyHook`, `<group>MouseHook`, `<group>MsgHook`), plus menu
items and help lines. Modal dialogs implement the `modal` interface and are rendered centered.

### Background work

Paste, compress/extract, search, folder sizes and deletion run in goroutines that report through a
`chan tea.Msg`; `Update` re-arms the read with `waitOp(ch)`. Each task carries an ID to discard stale
results and a `context.Context` for cancellation.

## Internationalization

User-visible text is never hard-coded. `i18n.T(key, "name", value)` translates a key with `{name}`
placeholders; `i18n.N(key, count)` selects a plural form. Catalogs are loaded from the embedded
`locales` directory and from `~/.config/navi/locales`; missing keys fall back to English. A test
ensures every shipped language has the same keys and placeholders as English.

## Testing

`go test ./...` runs unit, UI and security tests. Tests never touch the real Trash, clipboard or
external applications; injection points replace them. UI tests send key and mouse messages to the
model and assert on the rendered view. Files named `*_sec_test.go` cover security properties and
`qa_*_test.go` cover cross-feature scenarios.
