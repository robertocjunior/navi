# Release Roadmap

Each major release series carries a codename. When a `vX.Y.Z` tag is pushed,
[release.yml](../.github/workflows/release.yml) resolves the codename from the
annotated tag's `Codename:` line first and otherwise looks it up automatically
by major series in the table below.

| Series | Codename | Status |
|---|---|---|
| `0.x` | `Link` | Current |
| `1.x` | `master_sword` | Planned |
| `2.x` | `kokiri_forest` | Planned |
| `3.x` | `fire_temple` | Planned |
| `4.x` | `zora_domain` | Planned |
| `5.x` | `temple_of_time` | Planned |
| `6.x` | `zilda` | Planned |
| `7.x` | `spirit_temple` | Planned |
| `8.x` | `ganon_castle` | Planned |
| `9.x` | `ocarina_of_time` | Planned |

## Overriding a codename

To override the series codename for a specific release, include a `Codename:`
line in the annotated tag message:

```sh
git tag -a v1.0.0 -m "navi v1.0.0 (custom)" -m "Codename: custom"
git push origin v1.0.0
```
