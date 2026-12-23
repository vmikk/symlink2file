package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tempDir returns a symlink-free temporary directory
func tempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, dest, path string) {
	t.Helper()
	if err := os.Symlink(dest, path); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func isSymlink(t *testing.T, path string) bool {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode()&os.ModeSymlink != 0
}

// tempEntries lists the temporary files of symlink2file in dir
func tempEntries(t *testing.T, dir string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(dir, tmpPrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func TestIsWithin(t *testing.T) {
	cases := []struct {
		path, dir string
		want      bool
	}{
		{"/a/b", "/a/b", true},
		{"/a/b/c", "/a/b", true},
		{"/a/bc", "/a/b", false},
		{"/a", "/a/b", false},
		{"/x/y", "/", true},
	}
	for _, c := range cases {
		if got := isWithin(c.path, c.dir); got != c.want {
			t.Errorf("isWithin(%q, %q) = %v, want %v", c.path, c.dir, got, c.want)
		}
	}
}

func TestIsBroken(t *testing.T) {
	dir := tempDir(t)
	writeFile(t, filepath.Join(dir, "file"), "x")
	symlink(t, filepath.Join(dir, "missing"), filepath.Join(dir, "dangling"))
	symlink(t, filepath.Join(dir, "file", "sub"), filepath.Join(dir, "notdir"))
	symlink(t, filepath.Join(dir, "loop2"), filepath.Join(dir, "loop1"))
	symlink(t, filepath.Join(dir, "loop1"), filepath.Join(dir, "loop2"))

	for _, name := range []string{"dangling", "notdir", "loop1"} {
		_, err := os.Stat(filepath.Join(dir, name))
		if err == nil || !isBroken(err) {
			t.Errorf("%s: expected a broken symlink, got error %v", name, err)
		}
	}

	if os.Getuid() != 0 {
		locked := filepath.Join(dir, "locked")
		if err := os.Mkdir(locked, 0755); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(locked, "f"), "x")
		symlink(t, filepath.Join(locked, "f"), filepath.Join(dir, "inaccessible"))
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(locked, 0755)
		_, err := os.Stat(filepath.Join(dir, "inaccessible"))
		if err == nil || isBroken(err) {
			t.Errorf("inaccessible target must not count as broken, got error %v", err)
		}
	}
}

func TestReplaceSymlinkWithFile(t *testing.T) {
	for _, fsync := range []bool{true, false} {
		dir := tempDir(t)
		target := filepath.Join(dir, "target")
		writeFile(t, target, "content")
		if err := os.Chmod(target, 0640); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "link")
		symlink(t, target, link)

		n, err := replaceSymlinkWithFile(context.Background(), link, fsync, nil)
		if err != nil {
			t.Fatalf("fsync=%v: %v", fsync, err)
		}
		if n != int64(len("content")) {
			t.Errorf("fsync=%v: copied %d bytes, want %d", fsync, n, len("content"))
		}
		if isSymlink(t, link) {
			t.Fatalf("fsync=%v: symlink was not replaced", fsync)
		}
		if got := readFile(t, link); got != "content" {
			t.Errorf("fsync=%v: content = %q", fsync, got)
		}
		info, _ := os.Stat(link)
		if info.Mode().Perm() != 0640 {
			t.Errorf("fsync=%v: mode = %v, want 0640", fsync, info.Mode().Perm())
		}
		if left := tempEntries(t, dir); len(left) > 0 {
			t.Errorf("fsync=%v: temporary files left: %v", fsync, left)
		}
	}
}

func TestReplaceSymlinkWithFileKeepsSymlinkOnFailure(t *testing.T) {
	dir := tempDir(t)
	target := filepath.Join(dir, "target")
	writeFile(t, target, "content")
	link := filepath.Join(dir, "link")
	symlink(t, target, link)

	// Failing backup: the symlink must stay as it is
	backupErr := errors.New("backup failed")
	if _, err := replaceSymlinkWithFile(context.Background(), link, true, func() error { return backupErr }); !errors.Is(err, backupErr) {
		t.Fatalf("expected the backup error, got %v", err)
	}
	if !isSymlink(t, link) {
		t.Error("symlink was replaced despite the failed backup")
	}

	// Cancelled context: the copy stops, the symlink stays
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := replaceSymlinkWithFile(ctx, link, true, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if !isSymlink(t, link) {
		t.Error("symlink was replaced despite the cancellation")
	}
	if left := tempEntries(t, dir); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestBackup(t *testing.T) {
	dir := tempDir(t)
	link := filepath.Join(dir, "link")
	symlink(t, "dest-a", link)
	w := newWalker(context.Background(), dir, options{backup: true}, &stats{}, newLogger(false))
	backupDir := filepath.Join(dir, backupDirName)

	// First backup, then an identical one (resumed run): a single backup
	for i := 0; i < 2; i++ {
		if err := w.backup(link); err != nil {
			t.Fatal(err)
		}
	}
	if dest, _ := os.Readlink(filepath.Join(backupDir, "link")); dest != "dest-a" {
		t.Errorf("backup points to %q, want dest-a", dest)
	}
	if _, err := os.Lstat(filepath.Join(backupDir, "link.~1~")); err == nil {
		t.Error("identical backup was duplicated")
	}

	// Same name, other destination: numbered backup, the old one is kept
	os.Remove(link)
	symlink(t, "dest-b", link)
	if err := w.backup(link); err != nil {
		t.Fatal(err)
	}
	if dest, _ := os.Readlink(filepath.Join(backupDir, "link")); dest != "dest-a" {
		t.Errorf("first backup changed to %q", dest)
	}
	if dest, _ := os.Readlink(filepath.Join(backupDir, "link.~1~")); dest != "dest-b" {
		t.Errorf("numbered backup points to %q, want dest-b", dest)
	}
}

func TestReplaceSymlinkWithDirectory(t *testing.T) {
	dir := tempDir(t)

	// Source tree: a relative symlink, a cycle, a broken symlink and a read-only subdirectory
	src := filepath.Join(dir, "data", "src")
	for _, d := range []string{filepath.Join(src, "ro"), filepath.Join(dir, "data", "other")} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(dir, "data", "other", "f.txt"), "REAL")
	writeFile(t, filepath.Join(src, "ro", "r.txt"), "ro")
	symlink(t, "../other/f.txt", filepath.Join(src, "rel.txt"))
	symlink(t, "..", filepath.Join(src, "ro", "up"))
	symlink(t, "missing", filepath.Join(src, "broken"))
	if err := os.Chmod(filepath.Join(src, "ro"), 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(src, "ro"), 0755)

	proj := filepath.Join(dir, "proj")
	if err := os.MkdirAll(filepath.Join(proj, "other"), 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(proj, "other", "f.txt"), "WRONG")
	link := filepath.Join(proj, "copy")
	symlink(t, src, link)

	st := &stats{}
	tc := newTreeCopier(context.Background(), options{fsync: true}, st, newLogger(false))
	if err := replaceSymlinkWithDirectory(link, src, tc, nil); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(link, "ro"), 0755)

	if isSymlink(t, link) {
		t.Fatal("symlink was not replaced")
	}
	if got := readFile(t, filepath.Join(link, "rel.txt")); got != "REAL" {
		t.Errorf("relative symlink resolved from the wrong place: %q", got)
	}
	if isSymlink(t, filepath.Join(link, "rel.txt")) {
		t.Error("relative symlink was not dereferenced")
	}
	if dest, _ := os.Readlink(filepath.Join(link, "ro", "up")); dest != src {
		t.Errorf("cyclic symlink should be kept pointing to %q, points to %q", src, dest)
	}
	if dest, _ := os.Readlink(filepath.Join(link, "broken")); dest != filepath.Join(src, "missing") {
		t.Errorf("broken symlink should point to the absolute original destination, points to %q", dest)
	}
	if info, _ := os.Stat(filepath.Join(link, "ro")); info.Mode().Perm() != 0555 {
		t.Errorf("read-only directory mode = %v, want 0555", info.Mode().Perm())
	}
	if st.skipped.Load() != 1 || st.brokenKept.Load() != 1 {
		t.Errorf("skipped = %d, broken kept = %d; want 1 and 1", st.skipped.Load(), st.brokenKept.Load())
	}
	for _, e := range tempEntries(t, proj) {
		t.Errorf("temporary entry left: %s", e)
	}
}

func TestHumanBytesAndCount(t *testing.T) {
	cases := map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KiB", 1536: "1.5 KiB", 5 << 30: "5.0 GiB"}
	for n, want := range cases {
		if got := humanBytes(n); got != want {
			t.Errorf("humanBytes(%d) = %q, want %q", n, got, want)
		}
	}
	if got := count(1, "file", "files"); got != "1 file" {
		t.Errorf("count(1) = %q", got)
	}
	if got := count(2, "file", "files"); !strings.HasPrefix(got, "2 files") {
		t.Errorf("count(2) = %q", got)
	}
}
