package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Process the symlinks in the given directory
func processSymlinks(ctx context.Context, targetDir string, noBackup, noRecurse *bool, brokenSymlinks string, processedSymlinks map[string]bool) error {
	walkFunc := func(path string, info os.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("error accessing path %q: %w", path, err)
		}

		// Skip .symlink2file directory and handle no-recurse logic
		if strings.Contains(path, ".symlink2file") || (info.IsDir() && *noRecurse && path != targetDir) {
			return filepath.SkipDir
		}

		// Process only symlinks
		if info.Type()&os.ModeSymlink != 0 {
			return processPath(ctx, path, targetDir, noBackup, noRecurse, brokenSymlinks, processedSymlinks)
		}

		return nil
	}

	return filepath.WalkDir(targetDir, walkFunc)
}

// Processes a given path within the filesystem
// If the path is a symlink, it evaluates the symlink, potentially backs it up (based on user flags),
// and replaces it with a copy of the target file.
// For broken symlinks, it either deletes them or keeps them based on the provided option.
// It also handles the logic to avoid re-processing of already processed symlinks
func processPath(ctx context.Context, path, targetDir string, noBackup, noRecurse *bool, brokenSymlinks string, processedSymlinks map[string]bool) error {

	// Check for context cancellation
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	// Check if the symlink has already been processed
	if processedSymlinks[path] {
		coloredPrintf(blueColor, "Symlink already processed, skipping: %s\n", path)
		return nil
	}

	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil && !*noBackup && brokenSymlinks == "delete" {
		// Backup broken symlink before deleting
		if backupErr := backupSymlink(path, targetDir, processedSymlinks); backupErr != nil {
			return fmt.Errorf("failed to backup broken symlink %q: %w", path, backupErr)
		}
	}

	if err != nil {
		if brokenSymlinks == "delete" {
			if removeErr := os.Remove(path); removeErr != nil {
				return fmt.Errorf("error removing broken symlink %q: %w", path, removeErr)
			}
			coloredPrintf(redColor, "Removed broken symlink: %s\n", path)
		} else {
			coloredPrintf(redColor, "Keeping broken symlink: %s\n", path)
		}
		return nil
	}

	if !*noBackup {
		if err := backupSymlink(path, targetDir, processedSymlinks); err != nil {
			return fmt.Errorf("failed to backup symlink %q: %w", path, err)
		}
	}

	targetInfo, err := os.Stat(resolvedPath)
	if err != nil {
		return fmt.Errorf("failed to stat target path %q: %w", resolvedPath, err)
	}

	// Replace symlink with a copy of the path it points to
	if err := replaceSymlinkWithTarget(path, resolvedPath, targetInfo); err != nil {
		return fmt.Errorf("failed to replace symlink %q with its target path %q: %w", path, resolvedPath, err)
	}

	processedSymlinks[path] = true

	if targetInfo.IsDir() {
		if err := processSymlinks(ctx, path, noBackup, noRecurse, brokenSymlinks, processedSymlinks); err != nil {
			return err
		}
	}

	return nil
}
