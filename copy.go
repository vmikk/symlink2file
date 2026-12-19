package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Data is copied in chunks of this size, with a check for cancellation between chunks
const copyChunkSize = 64 << 20

// copyData copies src to dst, stopping early if ctx is cancelled.
// Each chunk is copied between *os.File values, which keeps Go's zero-copy path (copy_file_range).
func copyData(ctx context.Context, dst, src *os.File) (int64, error) {
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, err := io.CopyN(dst, src, copyChunkSize)
		total += n
		if errors.Is(err, io.EOF) {
			return total, nil
		}
		if err != nil {
			return total, err
		}
	}
}

// writeCopy copies the open regular file src (described by info) into the open file dst,
// applies the permissions of src, and, if fsync is set, flushes dst to disk
func writeCopy(ctx context.Context, dst, src *os.File, info fs.FileInfo, fsync bool) (int64, error) {
	n, err := copyData(ctx, dst, src)
	if err != nil {
		return n, err
	}
	if n != info.Size() {
		return n, fmt.Errorf("copied %d bytes of %d (was the file modified during the copy?)", n, info.Size())
	}
	if err := dst.Chmod(info.Mode().Perm()); err != nil {
		return n, fmt.Errorf("error setting file mode: %w", err)
	}
	if fsync {
		if err := dst.Sync(); err != nil {
			return n, fmt.Errorf("error syncing file: %w", err)
		}
	}
	return n, nil
}

// Replace a symlink with a copy of the regular file it points to.
// The copy is written to a temporary file in the same directory and then renamed over the symlink,
// which replaces it atomically: if the process is killed, the symlink is either intact or already replaced.
// With fsync, the data reaches the disk before the rename, so this also holds if the system crashes;
// without it, a crash shortly after the rename may leave an empty or truncated file in place of the symlink.
// beforeCommit (optional; e.g., the backup of the symlink) runs just before the rename.
// Returns the number of bytes copied.
func replaceSymlinkWithFile(ctx context.Context, symlinkPath string, fsync bool, beforeCommit func() error) (int64, error) {
	src, err := os.Open(symlinkPath) // Follows the symlink
	if err != nil {
		return 0, err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, fmt.Errorf("target is no longer a regular file")
	}

	tempFile, err := os.CreateTemp(filepath.Dir(symlinkPath), tmpPrefix+"*")
	if err != nil {
		return 0, fmt.Errorf("error creating temporary file: %w", err)
	}
	tempPath := tempFile.Name()
	committed := false
	defer func() {
		if !committed {
			tempFile.Close()
			os.Remove(tempPath)
		}
	}()

	n, err := writeCopy(ctx, tempFile, src, info, fsync)
	if err != nil {
		return n, err
	}
	if err := tempFile.Close(); err != nil {
		return n, fmt.Errorf("error closing temporary file: %w", err)
	}
	if err := os.Chtimes(tempPath, info.ModTime(), info.ModTime()); err != nil {
		return n, fmt.Errorf("error setting file times: %w", err)
	}
	if beforeCommit != nil {
		if err := beforeCommit(); err != nil {
			return n, err
		}
	}
	if err := os.Rename(tempPath, symlinkPath); err != nil {
		return n, fmt.Errorf("error moving temporary file to final location: %w", err)
	}
	committed = true
	return n, nil
}

// Replace a symlink with a copy of the directory it points to (target: resolved, symlink-free path).
// The tree is copied into a temporary directory next to the symlink, which then takes the symlink's place.
// beforeCommit (optional; e.g., the backup of the symlink) runs just before the swap.
func replaceSymlinkWithDirectory(symlinkPath, target string, tc *treeCopier, beforeCommit func() error) error {
	targetInfo, err := os.Stat(target)
	if err != nil {
		return err
	}

	parentDir := filepath.Dir(symlinkPath)
	tempDir, err := os.MkdirTemp(parentDir, tmpPrefix+"*")
	if err != nil {
		return fmt.Errorf("error creating temporary directory: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			if err := forceRemoveAll(tempDir); err != nil {
				tc.log.Warnf("Cannot remove temporary directory %s: %v", tempDir, err)
			}
		}
	}()

	tc.dstRoot, tc.finalRoot = tempDir, symlinkPath
	if err := tc.copyDir(target, tempDir, targetInfo); err != nil {
		return err
	}
	if beforeCommit != nil {
		if err := beforeCommit(); err != nil {
			return err
		}
	}

	// A directory cannot be renamed over a symlink: move the symlink aside first,
	// so that it can be put back if the directory cannot be moved into place
	aside := filepath.Join(parentDir, fmt.Sprintf("%sold-%016x", tmpPrefix, rand.Uint64()))
	if err := os.Rename(symlinkPath, aside); err != nil {
		return fmt.Errorf("error moving symlink aside: %w", err)
	}
	if err := os.Rename(tempDir, symlinkPath); err != nil {
		if restoreErr := os.Rename(aside, symlinkPath); restoreErr != nil {
			return fmt.Errorf("error moving temporary directory to final location: %w (restoring the symlink from %s also failed: %v)", err, aside, restoreErr)
		}
		return fmt.Errorf("error moving temporary directory to final location: %w", err)
	}
	committed = true
	if err := os.Remove(aside); err != nil {
		tc.log.Warnf("Cannot remove temporary symlink %s: %v", aside, err)
	}
	return nil
}

// forceRemoveAll removes a (partially copied) directory tree, making read-only directories writable first
func forceRemoveAll(path string) error {
	if err := os.RemoveAll(path); err == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(p, 0700)
		}
		return nil
	})
	return os.RemoveAll(path)
}

// fileID identifies a file or directory independently of its path
type fileID struct{ dev, ino uint64 }

func idOf(info fs.FileInfo) (fileID, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, false
	}
	return fileID{dev: uint64(st.Dev), ino: uint64(st.Ino)}, true
}

// treeCopier copies a directory tree, replacing the symlinks inside it with copies of their targets.
// Symlinks are resolved from their original location, so relative symlinks keep pointing to the same files.
type treeCopier struct {
	ctx       context.Context
	opts      options // Uses deleteBroken and fsync
	st        *stats
	log       *logger
	dstRoot   string          // Temporary directory receiving the copy
	finalRoot string          // Path the copy will be moved to (used in messages)
	active    map[fileID]bool // Source directories being copied (to detect cycles)
}

func newTreeCopier(ctx context.Context, opts options, st *stats, log *logger) *treeCopier {
	return &treeCopier{ctx: ctx, opts: opts, st: st, log: log, active: make(map[fileID]bool)}
}

// display converts a path inside the temporary copy to the path it will have after the copy is moved into place
func (tc *treeCopier) display(dst string) string {
	rel, err := filepath.Rel(tc.dstRoot, dst)
	if err != nil {
		return dst
	}
	return filepath.Join(tc.finalRoot, rel)
}

// copyDir copies the contents of the directory src into the existing directory dst,
// then applies the mode and modification time of src to dst
func (tc *treeCopier) copyDir(src, dst string, srcInfo fs.FileInfo) error {
	if id, ok := idOf(srcInfo); ok {
		tc.active[id] = true
		defer delete(tc.active, id)
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return fmt.Errorf("error reading directory: %w", err)
	}
	for _, entry := range entries {
		if err := tc.ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if strings.HasPrefix(name, tmpPrefix) || (name == backupDirName && entry.IsDir()) {
			continue // Files of symlink2file itself
		}
		if err := tc.copyEntry(filepath.Join(src, name), filepath.Join(dst, name), entry); err != nil {
			return err
		}
	}

	// The mode is applied only after the contents are copied: a read-only directory would block writing into it
	if err := os.Chmod(dst, dirMode(srcInfo)); err != nil {
		return fmt.Errorf("error setting directory mode: %w", err)
	}
	if err := os.Chtimes(dst, srcInfo.ModTime(), srcInfo.ModTime()); err != nil {
		return fmt.Errorf("error setting directory times: %w", err)
	}
	return nil
}

func (tc *treeCopier) copyEntry(src, dst string, entry fs.DirEntry) error {
	switch t := entry.Type(); {
	case t.IsDir():
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return tc.makeDir(src, dst, info)
	case t.IsRegular():
		return tc.copyFile(src, dst)
	case t&fs.ModeSymlink != 0:
		return tc.copySymlinkTarget(src, dst)
	default:
		tc.skip(dst, "unsupported file type (%s), not copied", describeType(t))
		return nil
	}
}

func (tc *treeCopier) makeDir(src, dst string, srcInfo fs.FileInfo) error {
	if err := os.Mkdir(dst, 0700); err != nil {
		return err
	}
	return tc.copyDir(src, dst, srcInfo)
}

// copySymlinkTarget copies whatever the symlink src points to (resolved from its original location) to dst
func (tc *treeCopier) copySymlinkTarget(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		if !isBroken(err) {
			return err
		}
		if tc.opts.deleteBroken {
			tc.st.brokenDeleted.Add(1)
			tc.log.Warnf("Omitting broken symlink from the copy: %s", tc.display(dst))
			return nil
		}
		tc.st.brokenKept.Add(1)
		tc.log.Warnf("Keeping broken symlink: %s", tc.display(dst))
		return tc.recreateSymlink(src, dst)
	}

	switch {
	case info.Mode().IsRegular():
		return tc.copyFile(src, dst)
	case info.IsDir():
		real, err := filepath.EvalSymlinks(src)
		if err != nil {
			return err
		}
		id, ok := idOf(info)
		if (ok && tc.active[id]) || isWithin(tc.dstRoot, real) {
			tc.skip(dst, "points to its own ancestor directory %s, kept as a symlink", real)
			return tc.recreateSymlink(src, dst)
		}
		return tc.makeDir(real, dst, info)
	default:
		tc.skip(dst, "unsupported target type (%s), not copied", describeType(info.Mode()))
		return nil
	}
}

// recreateSymlink recreates the symlink src at dst. A relative destination is made absolute,
// so that the new symlink points to the same place as the original one.
func (tc *treeCopier) recreateSymlink(src, dst string) error {
	dest, err := os.Readlink(src)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(src), dest)
	}
	return os.Symlink(dest, dst)
}

func (tc *treeCopier) copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		tc.skip(dst, "unsupported file type (%s), not copied", describeType(info.Mode()))
		return nil
	}

	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	n, err := writeCopy(tc.ctx, out, in, info, tc.opts.fsync)
	if closeErr := out.Close(); err == nil && closeErr != nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("error copying %s: %w", src, err)
	}
	tc.st.bytes.Add(n)
	if err := os.Chtimes(dst, info.ModTime(), info.ModTime()); err != nil {
		return fmt.Errorf("error setting file times: %w", err)
	}
	return nil
}

func (tc *treeCopier) skip(dst, format string, a ...any) {
	tc.st.skipped.Add(1)
	tc.log.Warnf("Skipping %s: %s", tc.display(dst), fmt.Sprintf(format, a...))
}

// dirMode returns the permission bits of a directory, including the setgid bit
// (group inheritance, common on shared HPC storage) and the sticky bit
func dirMode(info fs.FileInfo) fs.FileMode {
	return info.Mode() & (fs.ModePerm | fs.ModeSetgid | fs.ModeSticky)
}
