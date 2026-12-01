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
  Files are opened with `O_NOFOLLOW` and their device/inode is verified before acting.
- **Archive extraction**: protection against path traversal (`..`, absolute paths, drive letters,
  backslashes), links pointing outside the destination, device files and set-ID bits, and limits
  on total size, entry count and compression ratio.
- **Trash**: per-volume trash directories are created with mode `0700` and their ownership is
  verified.
- **External programs**: arguments are passed without a shell, paths are absolute, characters
  unsafe for `cmd.exe` and `wt.exe` are rejected, and Windows executables are never launched by
  double-click.

## Release integrity

Every release includes `checksums.txt` (SHA-256) and a build provenance attestation signed through
Sigstore by the release workflow:

```sh
gh attestation verify navi_linux_amd64.tar.gz -R robertocjunior/navi
```
