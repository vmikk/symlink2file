# symlink2file
[![Go](https://github.com/vmikk/symlink2file/actions/workflows/go.yml/badge.svg)](https://github.com/vmikk/symlink2file/actions/workflows/go.yml)

## Overview

`symlink2file` is a command-line tool designed for Unix-like operating systems. 
Its primary function is to replace symbolic links (symlinks) in a specified directory 
with the actual files they point to. This tool may be useful in scenarios where symlinks 
need to be converted to regular files, such as for archival purposes, 
simplifying file structures, or preparing data for environments that do not support symlinks.

## Features

- Symlink resolving: Resolves symlinks (absolute and relative), including those pointing to other symlinks, to ensure the final result is a regular file;
- Directory symlinks: Replaces a symlink to a directory with a copy of the whole directory, resolving the symlinks inside it from their original location;
- Safe replacement: Each copy is written to a temporary file and then renamed over the symlink, so an interrupted run never loses a symlink;
- Backup: Keeps the original symlinks (enabled by default), and resumes cleanly when run again;
- Subdirectory traversal (optional);
- Broken symlink handling: Offers configurable behavior for dealing with broken symlinks - either keep them as-is or delete them. Symlinks whose target exists but cannot be accessed are never treated as broken;
- Preservation of file attributes: Preserves permissions and modification times;
- Robustness: Problems with individual symlinks are reported, but do not stop the run.


## Usage

Basic usage:
```bash
./symlink2file [OPTIONS] <directory>
```

Options:
- `-b`, `--no-backup`: Disable backup of original symlinks;
- `-s`, `--broken-symlinks keep|delete`: Define how to handle broken symlinks (default: `keep`);
- `-r`, `--no-recurse`: Disable recursive traversal of subdirectories;
- `--verbose`: Report every replaced symlink.

Example:
```bash
./symlink2file --no-backup --broken-symlinks delete ./path/to/directory
```

This command will replace all symlinks in `./path/to/directory` with their target files, 
without creating backups, 
and will delete any broken symlinks found.

### How symlinks are handled

- **Symlink to a file**: replaced with a copy of the file, with the same permissions and modification time.
- **Symlink to a directory**: replaced with a copy of the whole directory tree.
  Symlinks inside the directory are replaced with copies of their targets, resolved from their original location 
  (so relative symlinks keep pointing to the same files).
  A directory symlink pointing to its own ancestor directory (e.g., `..`) would be copied into itself endlessly, so it is skipped;
  such cycles inside a copied directory are kept as symlinks.
  Note that a symlink to a large directory (e.g., a shared reference database) copies all of its data - see [Using on HPC systems](#using-on-hpc-systems).
- **Broken symlink**: kept or deleted, depending on `--broken-symlinks`.
  A symlink counts as broken only if its target does not exist (or the symlink chain is circular).
  If the target exists but cannot be accessed (e.g., permission denied or an I/O error), 
  the symlink is reported as an error and never deleted.
- **Symlink to another type of file** (device, named pipe, socket): skipped.
- The directory given as the argument may itself be a symlink (e.g., `~/scratch`): 
  the directory it points to is processed, and the symlink itself is kept.

### Backups and restoring

Before a symlink is replaced or deleted, a copy of the symlink itself (not of the data) is saved 
in the `.symlink2file` directory next to it. 
If a backup with the same name already exists and points to a different target, 
the new backup gets a numbered name (`name.~1~`, `name.~2~`, ...).

To restore a symlink, move its backup back:
```bash
# Symlink to a file
mv -f dir/.symlink2file/name dir/name

# Symlink to a directory
rm -r dir/name && mv dir/.symlink2file/name dir/name
```

Relative symlinks look broken inside `.symlink2file` (they are one directory level deeper), 
but work again once moved back.

### Exit status

- `0`: all symlinks were handled (including broken symlinks kept or deleted as requested);
- `1`: some symlinks could not be replaced (errors or skipped symlinks, see the messages), or a fatal error occurred;
- `130`: interrupted by a signal (SIGINT or SIGTERM).

Messages about problems are printed to stderr; actions and the final summary are printed to stdout.


## Using on HPC systems

- **Check the amount of data first.** Every replaced symlink becomes a full copy, which counts against your storage quota 
  (check it with `mmlsquota` on GPFS / IBM Storage Scale, or `lfs quota` on Lustre). 
  `du -sh dir` shows the current size, and `du -shLl dir` the size after all symlinks are replaced.
- **Run it in a batch job**, not on a login node: copying large amounts of data creates heavy I/O.
- **Interruptions are safe.** On SIGTERM (sent by SLURM when a job reaches its time limit) or Ctrl-C, 
  the copy in progress is stopped and cleaned up within a fraction of a second, and the symlink is kept. 
  Run the tool again to continue where it stopped. 
  If the process is killed with SIGKILL, temporary files (`.symlink2file-tmp-*`) may remain; 
  they are reported by the next run and can be deleted.
- **Progress in job logs.** When the output is not a terminal, a progress line is printed every 60 seconds. 
  Use `--verbose` to log every replaced symlink.
- **Ownership and ACLs.** Copies are owned by the user running the tool. 
  ACLs and extended attributes are not copied: new files get the default ACL of their directory.


## Installation

`symlink2file` can be installed either by downloading a pre-compiled binary or by compiling the source code manually. 

### Option 1: Download Pre-compiled Binary

1. Go to the [Releases](https://github.com/vmikk/symlink2file/releases) page;
2. Download the binary for your platform (e.g., `symlink2file-linux-amd64`). 
The binaries are statically linked and have no dependencies;
3. Make the binary executable:
```bash
chmod +x symlink2file-linux-amd64
```

### Option 2: Compile from source

1. Ensure you have [Go](https://go.dev/) (`>=1.22`) installed on your system;
2. Clone the repository and compile the source code:

```bash 
git clone https://github.com/vmikk/symlink2file
cd symlink2file
go build -ldflags="-s -w" -o symlink2file .
```

This will create an executable named `symlink2file` in the current directory.


For cross-platform compatibility, you can use the `GOOS` and `GOARCH` environment variables to specify the target platform. For example:

```bash
GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o symlink2file-linux-amd64 .
GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o symlink2file-linux-arm64 .
GOOS=darwin GOARCH=amd64 go build -ldflags="-s -w" -o symlink2file-darwin-amd64 .
GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o symlink2file-darwin-arm64 .
```

### Run tests

Unit tests are written in Go; integration tests are written using [Bats](https://github.com/bats-core/bats-core). 
They can be run with the following commands:

```bash
# Unit tests
go test ./...

# Pull bats submodules  
git submodule update --init --recursive

# Build the binary and run integration tests
go build -o symlink2file .
./test/bats/bin/bats test/test.bats
```

To test another binary, set the `SYMLINK2FILE_BIN` environment variable to its path.
