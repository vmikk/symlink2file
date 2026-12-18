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
