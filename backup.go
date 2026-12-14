package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Maximum number of numbered backups (name.~1~, name.~2~, ...) of the same symlink name
const maxBackupVersions = 100

// backup saves a copy of the symlink at path (the link itself, not its target)
// in the .symlink2file directory next to it.
// A backup with the same name and destination (left by an earlier, interrupted run) is reused.
// A backup with the same name but a different destination is kept,
// and the new one gets a numbered name (name.~1~, name.~2~, ...), as in `cp --backup=numbered`.
func (w *walker) backup(path string) error {
	dest, err := os.Readlink(path)
	if err != nil {
		return fmt.Errorf("failed to read symlink: %w", err)
	}

	// Create the backup directory once per directory (no stat call per symlink)
	backupDir := filepath.Join(filepath.Dir(path), backupDirName)
	if !w.backupDirs[backupDir] {
		if err := os.Mkdir(backupDir, 0755); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("failed to create backup directory: %w", err)
		}
		w.backupDirs[backupDir] = true
	}

	name := filepath.Base(path)
	for i := 0; i <= maxBackupVersions; i++ {
		backupPath := filepath.Join(backupDir, name)
		if i > 0 {
			backupPath = filepath.Join(backupDir, fmt.Sprintf("%s.~%d~", name, i))
		}
		err := os.Symlink(dest, backupPath)
		if err == nil {
			return nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("failed to create backup symlink: %w", err)
		}
		if existing, err := os.Readlink(backupPath); err == nil && existing == dest {
			return nil
		}
	}
	return fmt.Errorf("too many backups named %q in %s", name, backupDir)
}
