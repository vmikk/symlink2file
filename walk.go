package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	backupDirName = ".symlink2file"      // Per-directory folder holding backups of replaced symlinks
	tmpPrefix     = ".symlink2file-tmp-" // Prefix of temporary files and directories (identifies leftovers of killed runs)
)

// options controls how symlinks are processed
type options struct {
	backup       bool // Keep a copy of each replaced or deleted symlink in .symlink2file/
	recurse      bool // Descend into subdirectories
	deleteBroken bool // Delete broken symlinks instead of keeping them
	fsync        bool // Flush each copied file to disk before it replaces the symlink
}

// walker processes all symlinks under a root directory
type walker struct {
	ctx        context.Context
	root       string // Resolved (symlink-free) absolute path of the directory to process
	opts       options
	st         *stats
	log        *logger
	backupDirs map[string]bool // Backup directories known to exist
}

func newWalker(ctx context.Context, root string, opts options, st *stats, log *logger) *walker {
	return &walker{
		ctx:        ctx,
		root:       root,
		opts:       opts,
		st:         st,
		log:        log,
		backupDirs: make(map[string]bool),
	}
}

// resolveRoot converts the directory argument to an absolute path without symlinks.
// If the argument itself is a symlink (e.g., ~/scratch -> /gpfs/...), the directory it points to is processed:
// the root symlink is never replaced.
func resolveRoot(arg string) (string, error) {
	abs, err := filepath.Abs(arg)
	if err != nil {
		return "", fmt.Errorf("error resolving path %q: %w", arg, err)
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("error resolving path %q: %w", arg, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", arg)
	}
	return root, nil
}

// run walks the root directory and processes all symlinks found.
// Problems with individual symlinks are reported and counted, but do not stop the walk;
// an error is returned only if the walk was cancelled or the root directory cannot be read.
func (w *walker) run() error {
	return filepath.WalkDir(w.root, w.visit)
}

func (w *walker) visit(path string, d fs.DirEntry, err error) error {
	if ctxErr := w.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		if path == w.root {
			return err
		}
		// Unreadable subdirectory: report it and continue with the rest of the tree
		w.fail(path, "cannot read directory", err)
		return nil
	}
	if path == w.root {
		return nil
	}

	name := d.Name()
	switch {
	case strings.HasPrefix(name, tmpPrefix):
		w.log.Warnf("Found a leftover of an interrupted run: %s", path)
		if d.IsDir() {
			return filepath.SkipDir
		}
	case d.IsDir():
		if name == backupDirName || !w.opts.recurse {
			return filepath.SkipDir
		}
	case d.Type()&fs.ModeSymlink != 0:
		w.processSymlink(path)
	}
	return nil
}

// processSymlink replaces a symlink with a copy of its target, or handles it as broken
func (w *walker) processSymlink(path string) {
	// Stat lets the kernel follow the symlink chain: a single call, instead of resolving every path component
	info, err := os.Stat(path)
	if err != nil {
		if isBroken(err) {
			w.handleBroken(path)
			return
		}
		// The target may exist but be inaccessible (permission denied, stale file handle, I/O error):
		// such symlinks are not broken and must never be deleted
		w.fail(path, "cannot access symlink target", err)
		return
	}

	switch {
	case info.Mode().IsRegular():
		w.replaceFile(path)
	case info.IsDir():
		w.replaceDir(path)
	default:
		w.skip(path, "unsupported target type (%s)", describeType(info.Mode()))
	}
}

// isBroken reports whether a stat error means that the symlink is dangling:
// its target (or one of the target's parent directories) does not exist, or the symlink chain is circular
func isBroken(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP)
}

func (w *walker) handleBroken(path string) {
	if !w.opts.deleteBroken {
		w.st.brokenKept.Add(1)
		w.log.Warnf("Keeping broken symlink: %s", path)
		return
	}
	if w.opts.backup {
		if err := w.backup(path); err != nil {
			w.fail(path, "cannot back up broken symlink", err)
			return
		}
	}
	if err := os.Remove(path); err != nil {
		w.fail(path, "cannot remove broken symlink", err)
		return
	}
	w.st.brokenDeleted.Add(1)
	w.log.Removalf("Removed broken symlink: %s", path)
}

func (w *walker) replaceFile(path string) {
	n, err := replaceSymlinkWithFile(w.ctx, path, w.opts.fsync, w.backupFunc(path))
	if err != nil {
		w.fail(path, "cannot replace symlink", err)
		return
	}
	w.st.files.Add(1)
	w.st.bytes.Add(n)
	w.log.Verbosef("Replaced %s (%s)", path, humanBytes(n))
}

func (w *walker) replaceDir(path string) {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		w.fail(path, "cannot resolve symlink", err)
		return
	}
	// A symlink to its own ancestor directory (e.g., `..`, the root, or above it) would be copied into itself endlessly
	if isWithin(filepath.Dir(path), target) {
		w.skip(path, "points to its own ancestor directory %s", target)
		return
	}

	w.log.Infof("Copying directory %s (from %s)", path, target)
	tc := newTreeCopier(w.ctx, w.opts, w.st, w.log)
	if err := replaceSymlinkWithDirectory(path, target, tc, w.backupFunc(path)); err != nil {
		w.fail(path, "cannot replace symlink", err)
		return
	}
	w.st.dirs.Add(1)
	w.log.Verbosef("Replaced directory %s", path)
}

// backupFunc returns the function that backs up the symlink just before it is replaced (nil if backups are disabled)
func (w *walker) backupFunc(path string) func() error {
	if !w.opts.backup {
		return nil
	}
	return func() error { return w.backup(path) }
}

// fail reports a symlink that could not be processed
func (w *walker) fail(path, what string, err error) {
	if errors.Is(err, context.Canceled) {
		return // Interrupted by the user, not a failure of this symlink
	}
	w.st.errors.Add(1)
	w.log.Errorf("Error: %s %s: %v", what, path, err)
}

// skip reports a symlink that is deliberately left in place
func (w *walker) skip(path, format string, a ...any) {
	w.st.skipped.Add(1)
	w.log.Warnf("Skipping %s: %s", path, fmt.Sprintf(format, a...))
}

// isWithin reports whether path is dir itself or is located inside it (both must be clean absolute paths)
func isWithin(path, dir string) bool {
	if dir == string(filepath.Separator) {
		return true
	}
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// describeType names the type of a file that cannot be copied
func describeType(mode fs.FileMode) string {
	switch {
	case mode&fs.ModeNamedPipe != 0:
		return "named pipe"
	case mode&fs.ModeSocket != 0:
		return "socket"
	case mode&fs.ModeCharDevice != 0:
		return "character device"
	case mode&fs.ModeDevice != 0:
		return "block device"
	default:
		return mode.Type().String()
	}
}
