package trash

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestMove(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "2024", "Paris", "a.jpg")
	write(t, src, "one")

	dest, err := Move(root, src)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(root)
	if want := filepath.Join(real, Dir, "2024", "Paris", "a.jpg"); dest != want {
		t.Errorf("dest = %s, want %s", dest, want)
	}
	if _, err := os.Stat(src); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("source still exists: %v", err)
	}
	if read(t, dest) != "one" {
		t.Error("wrong content")
	}

	// The same name again gets a suffix.
	write(t, src, "two")
	dest2, err := Move(root, src)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(dest2) != "a (1).jpg" || read(t, dest2) != "two" || read(t, dest) != "one" {
		t.Errorf("collision: %s", dest2)
	}

	// Already in the trash.
	if _, err := Move(root, dest2); err == nil {
		t.Error("moved a file that is already in the trash")
	}
	// Missing file.
	if _, err := Move(root, filepath.Join(root, "nope.jpg")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file: %v", err)
	}
}

func TestMoveOutsideRoot(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	outside := filepath.Join(other, "b.jpg")
	write(t, outside, "x")

	if _, err := Move(root, outside); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("outside path: %v", err)
	}
	if _, err := Move(root, filepath.Join(root, "..", filepath.Base(other), "b.jpg")); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("dot-dot path: %v", err)
	}
	// A folder symlink inside the root that leads outside it.
	if err := os.Symlink(other, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if _, err := Move(root, filepath.Join(root, "link", "b.jpg")); !errors.Is(err, ErrOutsideRoot) {
		t.Errorf("symlinked folder: %v", err)
	}
	if read(t, outside) != "x" {
		t.Error("outside file was touched")
	}
	if _, err := Move("", outside); err == nil {
		t.Error("empty root accepted")
	}
}
