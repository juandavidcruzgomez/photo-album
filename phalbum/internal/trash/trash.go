// Package trash moves deleted photos into a hidden folder under the photos
// root instead of removing them, so a deletion can be undone by moving the
// file back. The crawler skips hidden folders, so trashed files are never
// indexed again while they stay there.
package trash

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Dir is the trash folder's name, directly under the photos root.
const Dir = ".phalbum-trash"

// ErrOutsideRoot is returned for paths that aren't under the photos root.
var ErrOutsideRoot = errors.New("not under the photos root")

// Move moves path to root/.phalbum-trash/<path relative to root>, adding
// " (1)", " (2)"… before the extension if that name is taken. It returns
// where the file went.
func Move(root, path string) (string, error) {
	if root == "" {
		return "", errors.New("trash: no photos root configured")
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", fmt.Errorf("trash: photos root: %w", err)
	}
	realRoot, err = filepath.Abs(realRoot)
	if err != nil {
		return "", err
	}
	// Resolve the folder, not the file: a symlinked file is trashed as the
	// link itself, while a folder link must not lead outside the root.
	dir, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	src := filepath.Join(dir, filepath.Base(path))
	rel, err := filepath.Rel(realRoot, src)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s: %w", path, ErrOutsideRoot)
	}
	trashRoot := filepath.Join(realRoot, Dir)
	if rel == Dir || strings.HasPrefix(rel, Dir+string(filepath.Separator)) {
		return "", fmt.Errorf("%s: already in the trash", path)
	}
	if _, err := os.Lstat(src); err != nil {
		return "", err
	}

	dest := filepath.Join(trashRoot, rel)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	dest, err = freeName(dest)
	if err != nil {
		return "", err
	}
	if err := os.Rename(src, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// freeName returns path, or path with " (n)" before the extension, so that
// nothing exists there yet.
func freeName(path string) (string, error) {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 0; i < 10000; i++ {
		p := path
		if i > 0 {
			p = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
			return p, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("%s: too many files with this name in the trash", path)
}
