# `symlink2file` changelog

## [1.5.0] - 2026-12-24

### Added
- `--no-fsync` option to skip flushing each copied file to disk. This speeds up runs with many small files on parallel file systems (e.g., GPFS), but a system crash shortly after the run may leave empty or truncated copies. By default, every copy is still flushed before it replaces the symlink.


## [1.4.0] - 2026-12-18

This release makes `symlink2file` safer to use on large shared file systems (e.g., GPFS on HPCs).

### Fixed
- A directory argument that is itself a symlink (e.g., `~/scratch` -> `/gpfs/...`) is no longer replaced with a copy of the whole directory it points to. The directory is processed, and the symlink is kept.
- Relative symlinks inside a symlinked directory now resolve from their original location. Previously, the copy could silently contain an unrelated file.
- Symlinks whose target exists but cannot be accessed (permission denied, I/O error, stale file handle) are no longer treated as broken, and are never deleted by `--broken-symlinks delete`.
- A directory symlink pointing to its own ancestor (e.g., `..`) is skipped instead of being copied into itself. Cycles inside copied directories are kept as symlinks.
- Symlinks to read-only directories can now be replaced.
- Running the program again after an interrupted or failed run works: identical backups are reused, and different ones get numbered names (`name.~1~`).
- A file whose name contains `.symlink2file` no longer causes the rest of its directory to be skipped.
- Errors are printed once, without the usage text.

### Changed
- A problem with one symlink no longer stops the run: it is reported, and processing continues.
- Symlinks are replaced atomically, so an interrupted or killed run never loses a symlink. On SIGINT or SIGTERM (e.g., at the time limit of a SLURM job), the copy in progress is stopped and cleaned up within a fraction of a second.
- Exit codes: `0` if all symlinks were handled, `1` if some symlinks were skipped or could not be replaced, `130` if interrupted.
- Warnings and errors are printed to stderr; actions and the summary are printed to stdout.
- The final summary reports the files and directories replaced, the amount of data copied, broken symlinks kept or deleted, skipped symlinks, and errors.
- Backups are created just before a symlink is replaced, so failed replacements leave no backups behind. Copied directories no longer contain nested `.symlink2file` directories.
- Copied files keep their permission bits, but not the setuid and setgid bits. Directories keep the setgid and sticky bits.
- Each symlink takes about 3 file-system metadata calls instead of about 25, which helps on parallel file systems.
- Building from source requires Go 1.22 or newer.

### Added
- `--verbose` option to report every replaced symlink.
- Progress reporting: live counts on a terminal, and a progress line every 60 seconds otherwise (e.g., in batch job logs).
- Leftover temporary files of interrupted runs (`.symlink2file-tmp-*`) are reported.
- Support for the `NO_COLOR` environment variable. No color codes are printed when the output is not a terminal, including in the help message.
- Statically linked release binaries for Linux and macOS (amd64 and arm64), with SHA-256 checksums.
- Documentation of how symlinks are handled, how to restore them from backups, the exit codes, and use on HPC systems.

### Upgrade notes
- Exit code `1` now also means that some symlinks were left in place (skipped or failed). The messages on stderr list them.
- Scripts that parse the old summary line ("Processed N symlinks"), or read warnings from stdout, need to be updated.
- Release binaries are named by platform (e.g., `symlink2file-linux-amd64`) instead of `symlink2file`.

### Development
- The code is split into several files; unit tests in Go and many more integration tests were added.
- CI checks formatting (`gofmt`), runs `go vet` and the unit tests; a new workflow builds and publishes release binaries when a version is tagged.


## [1.3.0] - 2026-06-23

### Added
- An animated spinner shows that the program is working (only when the output is a terminal).

### Changed
- Updated dependencies.


## [1.2.0] - 2026-03-18

### Added
- Symlinks to directories are replaced with a copy of the directory they point to, and the symlinks inside the copy are replaced as well. Previously, a symlink to a directory stopped the run with an error.

### Known issues (fixed in 1.4.0)
- If the directory given as the argument was itself a symlink, it was replaced with a copy of the whole directory it pointed to.
- Relative symlinks inside a copied directory could resolve to the wrong files.
- A directory symlink pointing to its own ancestor was copied into itself.
- Symlinks to read-only directories could not be replaced.


## [1.1.0] - 2025-06-04

### Changed
- Command-line options follow the common style: long options take two dashes (`--no-backup`, `--no-recurse`, `--broken-symlinks`, `--version`), and have short versions (`-b`, `-r`, `-s`, `-v`; `-h` for help). The single-dash long options of version 1.0.0 (e.g., `-no-backup`) no longer work.
- Improved help message.
- Copied files are flushed to disk before they replace the symlinks, and temporary files are removed if an error occurs.
- Colors are used only when the output is a terminal.

### Added
- Ctrl-C or SIGTERM stops the processing after the current symlink, with exit code 130.


## 1.0.0 - 2024-12-18

First released version.

- Replaces the symlinks in a directory and its subdirectories with copies of the files they point to. Absolute and relative symlinks, and chains of symlinks, are resolved.
- Keeps the original symlinks in a `.symlink2file` directory next to them; `-no-backup` disables this.
- Broken symlinks are kept or deleted (`-broken-symlinks keep|delete`); deleted ones are backed up as well.
- `-no-recurse` processes only the given directory, without its subdirectories.
- Copies keep the permissions and modification times of the original files. Each copy is written to a temporary file first, and then moved into place.
- `-version` shows the program version.

