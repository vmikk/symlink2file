package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Replace a symlink with the resolved target path
func replaceSymlinkWithTarget(symlinkPath, targetPath string, targetInfo os.FileInfo) error {
	switch {
	case targetInfo.IsDir():
		return replaceSymlinkWithDirectory(symlinkPath, targetPath, targetInfo)
	case targetInfo.Mode().IsRegular():
		return replaceSymlinkWithFile(symlinkPath, targetPath)
	default:
		return fmt.Errorf("unsupported target type for %q: %s", targetPath, targetInfo.Mode().String())
	}
}

// Replace a symlink with a regular file
// It also replicates the original file's metadata (modification times and permissions) to the new file
func replaceSymlinkWithFile(symlinkPath, targetFilePath string) error {
	// Create a temporary file in the same directory
	dir := filepath.Dir(symlinkPath)
	tempFile, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("error creating temporary file: %w", err)
	}
	tempPath := tempFile.Name()

	// Ensure cleanup in case of errors
	defer func() {
		if tempFile != nil {
			tempFile.Close()
		}
		// Only remove temp file if it still exists (not moved)
		if _, err := os.Stat(tempPath); err == nil {
			os.Remove(tempPath)
		}
	}()

	// Open the target file for reading
	inputFile, err := os.Open(targetFilePath)
	if err != nil {
		return fmt.Errorf("error opening target file %q: %w", targetFilePath, err)
	}
	defer inputFile.Close()

	// Copy the content to the temporary file
	if _, err = io.Copy(tempFile, inputFile); err != nil {
		return fmt.Errorf("error copying data to temporary file: %w", err)
	}

	// Get the original file's metadata to replicate it
	originalFileInfo, err := os.Stat(targetFilePath)
	if err != nil {
		return fmt.Errorf("error getting file info for %q: %w", targetFilePath, err)
	}

	// Set the file metadata to match the original file
	if err := tempFile.Chmod(originalFileInfo.Mode()); err != nil {
		return fmt.Errorf("error setting file mode: %w", err)
	}

	// Sync to ensure data is written to disk before closing
	if err := tempFile.Sync(); err != nil {
		return fmt.Errorf("error syncing temporary file: %w", err)
	}

	// Close the temporary file before moving it
	if err := tempFile.Close(); err != nil {
		return fmt.Errorf("error closing temporary file: %w", err)
	}
	tempFile = nil // Prevent defer from closing again

	// Remove the symlink
	if err := os.Remove(symlinkPath); err != nil {
		return fmt.Errorf("error removing symlink %q: %w", symlinkPath, err)
	}

	// Rename temporary file to final location
	if err := os.Rename(tempPath, symlinkPath); err != nil {
		return fmt.Errorf("error moving temporary file to final location: %w", err)
	}

	// Set the file times after the move
	if err := os.Chtimes(symlinkPath, originalFileInfo.ModTime(), originalFileInfo.ModTime()); err != nil {
		return fmt.Errorf("error setting file times: %w", err)
	}

	return nil
}

// Replace a symlink with a copied directory tree
func replaceSymlinkWithDirectory(symlinkPath, targetDirPath string, targetInfo os.FileInfo) error {
	parentDir := filepath.Dir(symlinkPath)
	tempDir, err := os.MkdirTemp(parentDir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("error creating temporary directory: %w", err)
	}

	defer func() {
		if _, err := os.Stat(tempDir); err == nil {
			os.RemoveAll(tempDir)
		}
	}()

	if err := os.Chmod(tempDir, targetInfo.Mode()); err != nil {
		return fmt.Errorf("error setting temporary directory mode: %w", err)
	}

	if err := copyDirectoryContents(targetDirPath, tempDir); err != nil {
		return err
	}

	if err := os.Chtimes(tempDir, targetInfo.ModTime(), targetInfo.ModTime()); err != nil {
		return fmt.Errorf("error setting directory times: %w", err)
	}

	if err := os.Remove(symlinkPath); err != nil {
		return fmt.Errorf("error removing symlink %q: %w", symlinkPath, err)
	}

	if err := os.Rename(tempDir, symlinkPath); err != nil {
		return fmt.Errorf("error moving temporary directory to final location: %w", err)
	}

	return nil
}

func copyDirectoryContents(srcDir, dstDir string) error {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return fmt.Errorf("error reading directory %q: %w", srcDir, err)
	}

	for _, entry := range entries {
		srcPath := filepath.Join(srcDir, entry.Name())
		dstPath := filepath.Join(dstDir, entry.Name())

		info, err := os.Lstat(srcPath)
		if err != nil {
			return fmt.Errorf("error getting file info for %q: %w", srcPath, err)
		}

		switch {
		case info.IsDir():
			if err := copyDirectory(srcPath, dstPath, info); err != nil {
				return err
			}
		case info.Mode()&os.ModeSymlink != 0:
			linkDest, err := os.Readlink(srcPath)
			if err != nil {
				return fmt.Errorf("error reading symlink %q: %w", srcPath, err)
			}
			if err := os.Symlink(linkDest, dstPath); err != nil {
				return fmt.Errorf("error creating symlink %q: %w", dstPath, err)
			}
		case info.Mode().IsRegular():
			if err := copyRegularFile(srcPath, dstPath, info); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported file type at %q: %s", srcPath, info.Mode().String())
		}
	}

	return nil
}

func copyDirectory(srcDir, dstDir string, dirInfo os.FileInfo) error {
	if err := os.Mkdir(dstDir, dirInfo.Mode().Perm()); err != nil {
		return fmt.Errorf("error creating directory %q: %w", dstDir, err)
	}

	if err := os.Chmod(dstDir, dirInfo.Mode()); err != nil {
		return fmt.Errorf("error setting directory mode for %q: %w", dstDir, err)
	}

	if err := copyDirectoryContents(srcDir, dstDir); err != nil {
		return err
	}

	if err := os.Chtimes(dstDir, dirInfo.ModTime(), dirInfo.ModTime()); err != nil {
		return fmt.Errorf("error setting directory times for %q: %w", dstDir, err)
	}

	return nil
}

func copyRegularFile(srcPath, dstPath string, srcInfo os.FileInfo) error {
	inputFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("error opening source file %q: %w", srcPath, err)
	}
	defer inputFile.Close()

	outputFile, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, srcInfo.Mode().Perm())
	if err != nil {
		return fmt.Errorf("error creating destination file %q: %w", dstPath, err)
	}

	defer func() {
		if outputFile != nil {
			outputFile.Close()
		}
	}()

	if _, err := io.Copy(outputFile, inputFile); err != nil {
		return fmt.Errorf("error copying file data from %q to %q: %w", srcPath, dstPath, err)
	}

	if err := outputFile.Chmod(srcInfo.Mode()); err != nil {
		return fmt.Errorf("error setting file mode for %q: %w", dstPath, err)
	}

	if err := outputFile.Sync(); err != nil {
		return fmt.Errorf("error syncing file %q: %w", dstPath, err)
	}

	if err := outputFile.Close(); err != nil {
		return fmt.Errorf("error closing file %q: %w", dstPath, err)
	}
	outputFile = nil

	if err := os.Chtimes(dstPath, srcInfo.ModTime(), srcInfo.ModTime()); err != nil {
		return fmt.Errorf("error setting file times for %q: %w", dstPath, err)
	}

	return nil
}
