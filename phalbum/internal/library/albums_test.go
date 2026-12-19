package library

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func TestAlbums(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	day := func(d int) *time.Time {
		t := time.Date(2024, 5, d, 12, 0, 0, 0, time.UTC)
		return &t
	}
	ids := map[string]string{}
	for i, p := range []struct {
		hash string
		day  int
		tags []string
	}{{"beach", 3, []string{"Summer", "sea"}}, {"cake", 1, []string{"party"}}, {"dog", 2, []string{"Summer"}}} {
		ph := photo(p.hash, unit(i))
		ph.TakenAt, ph.Size = day(p.day), int64(100*(i+1))
		id, err := s.SavePhoto(ctx, ph, p.tags)
		if err != nil {
			t.Fatal(err)
		}
		ids[p.hash] = id
	}

	if _, err := s.CreateAlbum(ctx, "  ", ""); !errors.Is(err, ErrEmptyAlbumName) {
		t.Errorf("blank name: %v", err)
	}
	a, err := s.CreateAlbum(ctx, " Holidays ", " By the sea ")
	if err != nil {
		t.Fatal(err)
	}
	if a.Name != "Holidays" || a.Description != "By the sea" || a.Photos != 0 || a.CoverPhotoID != nil {
		t.Fatalf("created: %+v", a)
	}

	// By id, skipping unknown and duplicate ones.
	n, err := s.AddToAlbum(ctx, a.ID, []string{ids["cake"], ids["beach"], ids["beach"], "00000000-0000-0000-0000-000000000000"}, nil)
	if err != nil || n != 2 {
		t.Fatalf("add by id: %d %v", n, err)
	}
	// By filter: the "summer" photos, one of them already in.
	n, err = s.AddToAlbum(ctx, a.ID, nil, &Query{Tags: []string{"summer"}})
	if err != nil || n != 1 {
		t.Fatalf("add by filter: %d %v", n, err)
	}
	if _, err := s.AddToAlbum(ctx, "00000000-0000-0000-0000-000000000000", []string{ids["cake"]}, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown album: %v", err)
	}

	a, err = s.GetAlbum(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a.Photos != 3 || a.Bytes != 600 || a.CoverPhotoID == nil || *a.CoverPhotoID != ids["beach"] {
		t.Errorf("summary: %+v (default cover is the newest photo)", a)
	}

	// The album filter, combined with others.
	got, _, err := s.Search(ctx, Query{Album: a.ID, Tags: []string{"summer"}, Limit: 10})
	if err != nil || len(got) != 2 {
		t.Errorf("album search: %d %v", len(got), err)
	}

	// Manifest: oldest first, with tag names.
	m, err := s.AlbumManifest(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, p := range m.Photos {
		order = append(order, p.Filename)
	}
	if !slices.Equal(order, []string{"cake.jpg", "dog.jpg", "beach.jpg"}) {
		t.Errorf("manifest order: %v", order)
	}
	if beach := m.Photos[2]; !slices.Equal(beach.Tags, []string{"sea", "Summer"}) || beach.Size != 100 {
		t.Errorf("manifest photo: %+v", beach)
	}
	if m.Album.Description != "By the sea" {
		t.Errorf("manifest album: %+v", m.Album)
	}

	// Cover and edits.
	if _, err := s.UpdateAlbum(ctx, a.ID, AlbumChanges{CoverPhotoID: ptr("00000000-0000-0000-0000-000000000000")}); !errors.Is(err, ErrCoverNotInAlbum) {
		t.Errorf("foreign cover: %v", err)
	}
	a, err = s.UpdateAlbum(ctx, a.ID, AlbumChanges{Description: ptr("Two weeks in May"), CoverPhotoID: ptr(ids["dog"])})
	if err != nil || a.Name != "Holidays" || a.Description != "Two weeks in May" || *a.CoverPhotoID != ids["dog"] {
		t.Fatalf("update: %+v %v", a, err)
	}
	if _, err := s.UpdateAlbum(ctx, a.ID, AlbumChanges{Name: ptr("")}); !errors.Is(err, ErrEmptyAlbumName) {
		t.Errorf("blank rename: %v", err)
	}

	// Removing the cover photo falls back to the default cover.
	if n, err := s.RemoveFromAlbum(ctx, a.ID, []string{ids["dog"]}); err != nil || n != 1 {
		t.Fatalf("remove: %d %v", n, err)
	}
	a, _ = s.GetAlbum(ctx, a.ID)
	if a.Photos != 2 || *a.CoverPhotoID != ids["beach"] {
		t.Errorf("after remove: %+v", a)
	}

	// The photo's albums, then deleting the photo takes it out of the album.
	d, err := s.Get(ctx, ids["cake"])
	if err != nil || len(d.Albums) != 1 || d.Albums[0].Name != "Holidays" {
		t.Errorf("photo albums: %+v %v", d.Albums, err)
	}
	if _, err := s.DeletePhotos(ctx, []string{ids["cake"]}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if a, _ = s.GetAlbum(ctx, a.ID); a.Photos != 1 {
		t.Errorf("after photo delete: %+v", a)
	}

	list, err := s.ListAlbums(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	if err := s.DeleteAlbum(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetAlbum(ctx, a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted album: %v", err)
	}
	if _, err := s.GetAlbum(ctx, "not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}
	if _, err := s.Get(ctx, ids["beach"]); err != nil {
		t.Errorf("photos survive their album: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }
