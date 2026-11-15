package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/library"
	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/trash"
)

func TestSizeFilters(t *testing.T) {
	f := newFixture()
	rec := f.do("GET", "/api/photos?min_px=100&max_px=400&min_bytes=1&max_bytes=51200", nil, "")
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	q := f.lib.lastQuery
	if q.MinPixels != 100 || q.MaxPixels != 400 || q.MinBytes != 1 || q.MaxBytes != 51200 {
		t.Errorf("query = %+v", q)
	}
	f.do("GET", "/api/years?max_px=400", nil, "")
	if f.lib.lastQuery.MaxPixels != 400 {
		t.Error("years ignores the size filter")
	}
	for _, bad := range []string{"min_px=-1", "max_px=big", "min_px=400&max_px=400", "min_bytes=9&max_bytes=2"} {
		if rec := f.do("GET", "/api/photos?"+bad, nil, ""); rec.Code != 400 {
			t.Errorf("%s: status %d", bad, rec.Code)
		}
	}
}

// deleteFixture is a fixture whose server may trash files under root.
func deleteFixture(t *testing.T, allow bool) (*fixture, string) {
	t.Helper()
	root := t.TempDir()
	f := newFixture()
	f.lib.files = library.Files{ID: photoID, ContentHash: "abc", ThumbnailKey: "thumbnails/a.jpg", OriginalKey: "originals/a.jpg"}
	s := &Server{
		Library: f.lib, Embedder: f.emb, Objects: f.obj, Log: log.New(io.Discard, "", 0),
		PhotosRoot: root, AllowSourceDelete: allow,
	}
	f.h = s.Handler()
	return f, root
}

func postJSON(f *fixture, target, body string) (int, map[string]any) {
	rec := f.do("POST", target, strings.NewReader(body), "application/json")
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestDeleteByID(t *testing.T) {
	f, _ := deleteFixture(t, false)
	code, out := postJSON(f, "/api/photos/delete", `{"photo_ids": ["`+photoID+`", "nope", "22222222-2222-2222-2222-222222222222"]}`)
	if code != 200 || out["deleted"] != 1.0 {
		t.Fatalf("%d %v", code, out)
	}
	failed := out["failed"].([]any)
	if len(failed) != 2 || failed[0].(map[string]any)["id"] != "nope" {
		t.Errorf("failed = %v", failed)
	}
	// One transaction, one storage request, nothing about source files.
	if len(f.lib.batches) != 1 || f.lib.queries != 1 || f.obj.deleteCalls != 1 {
		t.Errorf("batches %d, queries %d, storage calls %d", len(f.lib.batches), f.lib.queries, f.obj.deleteCalls)
	}
	if b := f.lib.batches[0]; len(b.removed) != 0 || len(b.forget) != 0 {
		t.Errorf("library-only delete = %+v", b)
	}
	if !slices.Equal(f.obj.deletes, []string{"thumbnails/" + photoID, "originals/" + photoID}) {
		t.Errorf("object deletes = %v", f.obj.deletes)
	}

	// Trashing is refused when disabled.
	if code, _ := postJSON(f, "/api/photos/delete", `{"photo_ids": ["`+photoID+`"], "trash_sources": true}`); code != 403 {
		t.Errorf("trash_sources when disabled: %d", code)
	}
}

func TestDeleteRequestErrors(t *testing.T) {
	f, _ := deleteFixture(t, true)
	for _, body := range []string{
		`{}`,
		`{"photo_ids": ["x"], "filter": {"max_px": 400}}`,
		`{"filter": {}}`,
		`{"filter": {"q": "cats", "max_px": 400}}`,
		`{"filter": {"min_px": 500, "max_px": 400}}`,
		`{"filter": {"from": "soon"}}`,
	} {
		if code, out := postJSON(f, "/api/photos/delete", body); code != 400 {
			t.Errorf("%s: %d %v", body, code, out)
		}
	}
	if len(f.lib.batches) != 0 {
		t.Error("something was deleted")
	}
}

func TestDeleteByFilter(t *testing.T) {
	f, _ := deleteFixture(t, false)
	for i := range deletePage + 3 {
		f.lib.matching = append(f.lib.matching, fmt.Sprintf("00000000-0000-0000-0000-%012d", i))
	}

	code, out := postJSON(f, "/api/photos/delete", `{"filter": {"tags": "icons", "max_px": 400}, "dry_run": true}`)
	if code != 200 || out["count"] != float64(deletePage+3) || len(f.lib.batches) != 0 {
		t.Fatalf("dry run: %d %v, batches %d", code, out, len(f.lib.batches))
	}
	if q := f.lib.lastQuery; q.MaxPixels != 400 || strings.Join(q.Tags, ",") != "icons" {
		t.Errorf("query = %+v", q)
	}

	code, out = postJSON(f, "/api/photos/delete", `{"filter": {"max_px": 400}}`)
	if code != 200 || out["deleted"] != float64(deletePage+3) {
		t.Fatalf("%d %v", code, out)
	}
	if n := len(f.lib.deletedIDs()); n != deletePage+3 {
		t.Errorf("deleted %d photos", n)
	}
	// Two pages: two transactions and two storage requests.
	if len(f.lib.batches) != 2 || f.obj.deleteCalls != 2 {
		t.Errorf("batches %d, storage calls %d", len(f.lib.batches), f.obj.deleteCalls)
	}
}

func TestDeleteTrashesSources(t *testing.T) {
	f, root := deleteFixture(t, true)
	write := func(rel string) (string, os.FileInfo) {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("img"), 0o644); err != nil {
			t.Fatal(err)
		}
		info, _ := os.Stat(p)
		return p, info
	}
	same, info := write("2024/a.jpg")
	changed, _ := write("backup/a.jpg")
	missing := filepath.Join(root, "gone/a.jpg")
	mod := info.ModTime().Truncate(time.Microsecond) // as Postgres stores it
	f.lib.sources = []library.Source{
		{Path: same, Size: info.Size(), ModTime: mod},
		{Path: changed, Size: 999, ModTime: mod}, // changed since the crawl
		{Path: missing, Size: 3, ModTime: mod},
	}

	code, out := postJSON(f, "/api/photos/delete", `{"photo_ids": ["`+photoID+`"], "trash_sources": true}`)
	if code != 200 || out["deleted"] != 1.0 || out["trashed"] != 1.0 {
		t.Fatalf("%d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(root, trash.Dir, "2024", "a.jpg")); err != nil {
		t.Errorf("not in the trash: %v", err)
	}
	if _, err := os.Stat(changed); err != nil {
		t.Errorf("changed file was moved: %v", err)
	}
	d := f.lib.batches[0]
	if !slices.Equal(d.removed, []string{same, missing}) || len(d.forget) != 0 {
		t.Errorf("deletion = %+v; a source is left, so the job must stay", d)
	}

	// With every source gone, the job is forgotten.
	f.lib.sources = f.lib.sources[2:]
	postJSON(f, "/api/photos/delete", `{"photo_ids": ["`+photoID+`"], "trash_sources": true}`)
	if d := f.lib.batches[1]; !slices.Equal(d.forget, []string{photoID}) {
		t.Errorf("deletion = %+v, want forget", d)
	}
}

func TestFeatures(t *testing.T) {
	f, _ := deleteFixture(t, true)
	rec := f.do("GET", "/api/features", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"source_delete":true`) ||
		!strings.Contains(rec.Body.String(), `"image_search":true`) {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}
