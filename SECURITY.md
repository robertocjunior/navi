# Security Policy

## Supported versions

Security fixes are released for the latest version only.

## Reporting a vulnerability

Report vulnerabilities privately through
[GitHub Security Advisories](https://github.com/robertocjunior/navi/security/advisories/new).
Do not open public issues for security problems. Reports are acknowledged within seven days.

## Threat model

navi is designed to operate on untrusted content: downloads, cloned repositories, received
archives and Windows drives mounted under WSL. The following protections are in place:

- **Terminal output**: file names and messages are sanitized; ANSI/OSC escape sequences, C0/C1
  control characters and bidirectional/invisible formatting characters are removed.
- **No silent overwrites**: files are created with `O_EXCL` and renamed with `RENAME_NOREPLACE`
  (atomic `link`/`unlink` fallback). Existing items are replaced only after explicit confirmation.
- **Symbolic links**: copy, compress, permission changes and undo never follow symbolic links.
  Files are opened with `O_NOFOLLOW` and their device/inode is verified before acting; copies and
  extractions create their contents through directory descriptors (`os.Root`), so a destination
  folder swapped for a link mid-operation cannot redirect them.
- **Archive extraction**: protection against path traversal (`..`, absolute paths, drive letters,
  backslashes), links pointing outside the destination, device files and set-ID bits, and limits
  on total size, entry count and compression ratio.
- **Trash**: per-volume trash directories are created with mode `0700` and their ownership is
  verified. On Windows drives mounted in WSL (`/mnt/c`…) Linux modes are not enforced by Windows:
  the trash folder follows the drive's NTFS permissions.
- **External programs**: arguments are passed without a shell, paths are absolute, characters
  unsafe for `cmd.exe` and `wt.exe` are rejected, and file types that Windows executes or that
  trigger risky actions when opened (executables, scripts, installers, disk images, shortcuts,
  macro-enabled Office files, Office add-ins…) are never handed to Windows by double-click: they
  open in the editor. On WSL, symbolic links are resolved to their target (and NTFS Alternate Data
  Stream suffixes stripped) before checking the extension, so a benignly named link cannot bypass
  the blocklist. Text handed to Windows PowerShell (file names, clipboard content) is never placed
  in the script: it travels in an environment variable, so quote characters (including the Unicode
  quotes U+2018 to U+201B) cannot break out of a literal.
- **Copy path**: paths containing control, invisible or bidirectional characters are refused, so a
  pasted path cannot run a command by itself (no embedded line break) or spoof another path. The
  path is copied verbatim, not shell-quoted: quote it yourself when typing it into a command line,
  since names may contain shell metacharacters such as `;`, `$( )` or `'`.
- **Updater**: only
  `https://github.com/robertocjunior/navi/releases/download/<tag>/<asset>` URLs, rebuilt from a
  validated tag, are downloaded (redirects are limited to GitHub hosts); the archive is hashed while
  it is written, the extracted binary must be a Linux executable, and the replacement is atomic.

## Release integrity

Every release includes `checksums.txt` (SHA-256) and a build provenance attestation signed through
Sigstore by the release workflow:

```sh
gh attestation verify navi_linux_amd64.tar.gz -R robertocjunior/navi
```

### What `navi --update` does and does not protect against

`navi --update` (and the in-app updater) downloads the archive and `checksums.txt` from the same
release over HTTPS and verifies the SHA-256 before installing. This protects against corruption and
against tampering in transit. It does **not** protect against a compromised release or a compromised
maintainer token, because the checksum comes from the same place as the archive. navi does not
implement signature verification of its own.

To verify a release independently, check its build provenance attestation (signed through Sigstore by
the release workflow):

```sh
gh attestation verify navi_linux_amd64.tar.gz -R robertocjunior/navi
```

### Update check privacy

The background update check sends one HTTPS request to `api.github.com` with the header
`User-Agent: navi/<version>`, at most once every 24 hours; GitHub sees your IP address. Set
`check_updates` to `false` to disable it. See [docs/CONFIGURATION.md](docs/CONFIGURATION.md#update-check).
