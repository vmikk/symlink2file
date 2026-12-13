# `symlink2file` changelog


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

