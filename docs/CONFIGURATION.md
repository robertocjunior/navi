# Configuration

Settings are stored in `~/.config/navi/config.json` (or `$XDG_CONFIG_HOME/navi/config.json`).
Use `navi --config` to edit them interactively; the file can also be edited by hand. Missing or
invalid values fall back to the defaults below.

| Key | Default | Values | Description |
|---|---|---|---|
| `language` | `auto` | `auto`, `en`, `pt-BR`, … | Interface language. `auto` follows `LC_ALL`/`LC_MESSAGES`/`LANG`. |
| `accent_color` | `#3582BD` | `#RRGGBB` | Accent color of the interface. In `navi --config`, type a hex value or press `Space` to pick one from the color picker. |
| `show_sidebar` | `true` | boolean | Show the folder tree. |
| `sidebar_width` | `30` | 15–50 | Folder tree width, in percent of the window. Dragging the divider with the mouse changes it for the current session only. |
| `show_hidden` | `false` | boolean | Show hidden files at startup. |
| `sort_by` | `name` | `name`, `size`, `modified` | Initial sort column. |
| `sort_desc` | `false` | boolean | Initial sort direction. |
| `date_format` | `locale` | `locale`, `iso` | Date format in lists. |
| `size_units` | `binary` | `binary`, `decimal` | 1 KB = 1024 bytes (`binary`) or 1 kB = 1000 bytes (`decimal`). |
| `start_dir` | `current` | `current`, `home`, `last` | Directory opened when no path is given. |
| `confirm_trash` | `false` | boolean | Ask before moving items to the Trash. |
| `type_ahead` | `true` | boolean | Typing in the list selects matching items. |
| `open_with_windows` | `true` | boolean | On WSL, open files with the Windows default application. |
| `copy_path_format` | `linux` | `linux`, `windows` | On WSL, path format copied by `Ctrl+Shift+C` / `Alt+C` (hidden on Linux). |
| `editor` | empty | command | Terminal editor. Empty uses nano, then `$EDITOR`, then vi. |
| `double_click_ms` | `500` | 200–1000 | Double-click interval in milliseconds. |
| `search_max_results` | `5000` | 100–50000 | Maximum number of search results. |
| `mouse_hover` | `true` | boolean | Track pointer movement (menu highlighting). |
| `check_updates` | `true` | boolean | Silently check GitHub Releases at most once every 24 hours on startup and show an update badge. See [Update check](#update-check). |

When `start_dir` is `last`, the last directory is stored in `~/.local/state/navi/last_dir`.

## Files

| Path | Purpose |
|---|---|
| `~/.config/navi/config.json` | Settings |
| `~/.config/navi/locales/` | Additional or overridden translations |
| `~/.local/state/navi/last_dir` | Last directory (only with `start_dir = last`) |
| `~/.local/state/navi/update_check.json` | Cached result of the daily background update check |

## Update check

When `check_updates` is `true`, navi makes one HTTPS request to `api.github.com`
(`GET /repos/robertocjunior/navi/releases/latest`) on startup, at most once every 24 hours. The request carries
`User-Agent: navi/<version>` and nothing else that identifies you; GitHub can see your IP address like for any web
request. The result is cached in `~/.local/state/navi/update_check.json` (directory mode `0700`). If a check fails
(offline, HTTP 403/429 rate limit), the failure is cached too and navi retries after about six hours, or when the
`Retry-After` / `X-RateLimit-Reset` headers say so. Pre-releases are never offered to users running a stable version.

Set `check_updates` to `false` (in `navi --config` or `config.json`) to disable the background check entirely.
`navi --update` and **File → Check for updates** are explicit actions and always query GitHub.
