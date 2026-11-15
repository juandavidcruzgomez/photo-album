package library

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/jobs"
)

func TestSizeFilters(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	for i, p := range []struct {
		hash          string
		width, height int
		size          int64
	}{{"icon", 32, 32, 2_000}, {"tall", 300, 1200, 400_000}, {"big", 4000, 3000, 5_000_000}} {
		ph := photo(p.hash, unit(i))
		ph.Width, ph.Height, ph.Size = p.width, p.height, p.size
		tags := []string{"all"}
		if p.hash == "icon" {
			tags = append(tags, "icons")
		}
		if _, err := s.SavePhoto(ctx, ph, tags); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		name string
		q    Query
		want int
	}{
		{"under 400 px", Query{MaxPixels: 400}, 1},
		{"longest side counts", Query{MinPixels: 1000}, 2},
		{"pixel range", Query{MinPixels: 1000, MaxPixels: 2000}, 1},
		{"under 50 KB", Query{MaxBytes: 50_000}, 1},
		{"at least 400 KB", Query{MinBytes: 400_000}, 2},
		{"with a tag", Query{MaxPixels: 400, Tags: []string{"all"}}, 1},
		{"tag excludes", Query{MinPixels: 1000, Tags: []string{"icons"}}, 0},
	}
	for _, c := range cases {
		q := c.q
		q.Limit = 10
		got, _, err := s.Search(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		n, err := s.CountMatching(ctx, c.q)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != c.want || n != c.want {
			t.Errorf("%s: search %d, count %d, want %d", c.name, len(got), n, c.want)
		}
	}
}

func TestMatchingIDs(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	ids := seed(t, s)
	var got []string
	after := ""
	for {
		page, err := s.MatchingIDs(ctx, Query{Tags: []string{"paris"}}, after, 1)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, page...)
		if len(page) < 1 {
			break
		}
		after = page[0]
	}
	if len(got) != 2 || got[0] > got[1] {
		t.Errorf("got %v", got)
	}
	for _, id := range got {
		if id != ids["a"] && id != ids["b"] {
			t.Errorf("unexpected %s", id)
		}
	}
}

func TestDeletePhoto(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	q, err := jobs.New(ctx, s.pool)
	if err != nil {
		t.Fatal(err)
	}
	enqueue := func(hash, path string) bool {
		t.Helper()
		created, err := q.Enqueue(ctx, jobs.NewJob{Hash: hash, Path: path, Size: 10, ModTime: time.Unix(1e9, 0),
			MimeType: "image/jpeg", Extension: "jpg"})
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	enqueue("keep", "/pics/keep.jpg")
	enqueue("trash", "/pics/trash.jpg")
	enqueue("trash", "/backup/trash.jpg")
	keep, err := s.SavePhoto(ctx, photo("keep", unit(0)), []string{"Paris"})
	if err != nil {
		t.Fatal(err)
	}
	trashed, err := s.SavePhoto(ctx, photo("trash", unit(1)), []string{"Paris"})
	if err != nil {
		t.Fatal(err)
	}

	srcs, err := s.SourcesOf(ctx, []string{keep, trashed, "00000000-0000-0000-0000-000000000000"})
	if err != nil || len(srcs) != 2 || len(srcs[trashed]) != 2 || srcs[trashed][0].Path != "/backup/trash.jpg" ||
		srcs[trashed][0].Size != 10 || len(srcs[keep]) != 1 {
		t.Fatalf("sources = %+v, %v", srcs, err)
	}

	// Library only: the job stays, so the photo isn't queued again. Unknown
	// ids are skipped.
	deleted, err := s.DeletePhotos(ctx, []string{keep, "00000000-0000-0000-0000-000000000000"}, nil, nil)
	if err != nil || len(deleted) != 1 || deleted[0].ID != keep || deleted[0].ThumbnailKey != "thumbnails/keep.jpg" {
		t.Fatalf("deleted = %+v, %v", deleted, err)
	}
	if _, err := s.Get(ctx, keep); !errors.Is(err, ErrNotFound) {
		t.Errorf("still there: %v", err)
	}
	if enqueue("keep", "/elsewhere/keep.jpg") {
		t.Error("a photo deleted from the library was queued again")
	}

	// Sources trashed: their paths and the job go, so it can come back.
	if _, err := s.DeletePhotos(ctx, []string{trashed}, []string{"/pics/trash.jpg", "/backup/trash.jpg"}, []string{trashed}); err != nil {
		t.Fatal(err)
	}
	var left int
	s.pool.QueryRow(ctx, "SELECT count(*) FROM crawled_files WHERE content_hash = 'trash'").Scan(&left)
	if left != 0 {
		t.Errorf("%d source paths left", left)
	}
	if !enqueue("trash", "/pics/trash.jpg") {
		t.Error("a file moved back from the trash wasn't queued")
	}

	var tagLinks int
	s.pool.QueryRow(ctx, "SELECT count(*) FROM photo_tags").Scan(&tagLinks)
	if tagLinks != 0 {
		t.Errorf("%d tag links left", tagLinks)
	}
	if d, err := s.DeletePhotos(ctx, []string{keep}, nil, nil); err != nil || len(d) != 0 {
		t.Errorf("deleting twice: %+v, %v", d, err)
	}
}
