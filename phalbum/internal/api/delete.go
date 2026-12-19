package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/jobs"
	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/library"
	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/trash"
)

// deletePage is how many matching photos a filter delete reads at a time.
const deletePage = 500

// errForbidden marks requests for something this server doesn't allow.
type errForbidden string

func (e errForbidden) Error() string { return string(e) }

// deleteFilter is the filter of a request acting on many photos (deleting
// them, adding them to an album), with the same meaning as listPhotos'
// query parameters.
type deleteFilter struct {
	Tags     string `json:"tags"`
	Album    string `json:"album"`
	From     string `json:"from"`
	To       string `json:"to"`
	MinPx    int64  `json:"min_px"`
	MaxPx    int64  `json:"max_px"`
	MinBytes int64  `json:"min_bytes"`
	MaxBytes int64  `json:"max_bytes"`
	// Rejected: a similarity search ranks the whole library, it doesn't
	// select part of it.
	Q         string `json:"q"`
	SimilarTo string `json:"similar_to"`
}

func (f *deleteFilter) query() (library.Query, error) {
	if f.Q != "" || f.SimilarTo != "" {
		return library.Query{}, errBadRequest("filter: q and similar_to rank photos, they can't select them")
	}
	form := url.Values{}
	set := func(k, v string) {
		if v != "" {
			form.Set(k, v)
		}
	}
	num := func(k string, n int64) {
		if n != 0 {
			form.Set(k, strconv.FormatInt(n, 10))
		}
	}
	set("tags", f.Tags)
	set("album", f.Album)
	set("from", f.From)
	set("to", f.To)
	num("min_px", f.MinPx)
	num("max_px", f.MaxPx)
	num("min_bytes", f.MinBytes)
	num("max_bytes", f.MaxBytes)
	q, err := filtersFrom(form)
	if err != nil {
		return q, errBadRequest("filter: " + err.Error())
	}
	if !q.Filtered() {
		return q, errBadRequest("filter: give at least one tag, album, date or size filter")
	}
	return q, nil
}

type deleteFailure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

type deleteResponse struct {
	Deleted int             `json:"deleted"`
	Trashed int             `json:"trashed"` // source files moved to the trash
	Failed  []deleteFailure `json:"failed"`
}

// deletePhotos deletes photos chosen by id or by filter:
// {"photo_ids": [...]} or {"filter": {...}}, plus "trash_sources" to also
// move their files to the trash, and "dry_run" to only count them.
func (s *Server) deletePhotos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PhotoIDs     []string      `json:"photo_ids"`
		Filter       *deleteFilter `json:"filter"`
		TrashSources bool          `json:"trash_sources"`
		DryRun       bool          `json:"dry_run"`
	}
	if err := decode(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	if (len(body.PhotoIDs) == 0) == (body.Filter == nil) {
		s.writeError(w, r, errBadRequest("give either photo_ids or filter"))
		return
	}
	if body.TrashSources && !s.AllowSourceDelete {
		s.writeError(w, r, errForbidden("deleting source files is disabled on this server (ALLOW_SOURCE_DELETE)"))
		return
	}
	var q library.Query
	if body.Filter != nil {
		var err error
		if q, err = body.Filter.query(); err != nil {
			s.writeError(w, r, err)
			return
		}
	}
	ctx := r.Context()

	if body.DryRun {
		n := len(body.PhotoIDs)
		if body.Filter != nil {
			var err error
			if n, err = s.Library.CountMatching(ctx, q); err != nil {
				s.writeError(w, r, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]int{"count": n})
		return
	}

	s.deleteMu.Lock()
	defer s.deleteMu.Unlock()
	resp := deleteResponse{Failed: []deleteFailure{}}

	if body.Filter == nil {
		var ids []string
		for _, id := range body.PhotoIDs {
			if isUUID(id) {
				ids = append(ids, id)
			} else {
				resp.Failed = append(resp.Failed, deleteFailure{ID: id, Error: "not found"})
			}
		}
		for len(ids) > 0 && ctx.Err() == nil {
			n := min(len(ids), deletePage)
			if err := s.deleteBatch(ctx, ids[:n], true, body.TrashSources, &resp); err != nil {
				s.writeError(w, r, err)
				return
			}
			ids = ids[n:]
		}
	} else {
		// Photos that fail stay, so page by id rather than restarting.
		after := ""
		for ctx.Err() == nil {
			ids, err := s.Library.MatchingIDs(ctx, q, after, deletePage)
			if err != nil {
				s.writeError(w, r, err)
				return
			}
			if len(ids) == 0 {
				break
			}
			if err := s.deleteBatch(ctx, ids, false, body.TrashSources, &resp); err != nil {
				s.writeError(w, r, err)
				return
			}
			after = ids[len(ids)-1]
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// deleteBatch deletes up to deletePage photos with one transaction and one
// storage request, first moving their source files to the trash if asked.
// With reportMissing, ids that aren't in the library count as failures.
// Per-photo problems are added to resp; the error is for the batch.
func (s *Server) deleteBatch(ctx context.Context, ids []string, reportMissing, trashSources bool, resp *deleteResponse) error {
	var removed, forget []string
	if trashSources {
		var err error
		if ids, removed, forget, err = s.trashSources(ctx, ids, resp); err != nil {
			return err
		}
	}
	deleted, err := s.Library.DeletePhotos(ctx, ids, removed, forget)
	if err != nil {
		return err
	}
	resp.Deleted += len(deleted)
	if reportMissing && len(deleted) < len(ids) {
		found := map[string]bool{}
		for _, d := range deleted {
			found[d.ID] = true
		}
		for _, id := range ids {
			if !found[id] {
				resp.Failed = append(resp.Failed, deleteFailure{ID: id, Error: "not found"})
			}
		}
	}

	// The photos are gone, so a failure here only leaves orphaned objects.
	// Don't let a cancelled request stop it half-way.
	keys := make([]string, 0, 2*len(deleted))
	for _, d := range deleted {
		keys = append(keys, d.ThumbnailKey)
		if d.OriginalKey != "" {
			keys = append(keys, d.OriginalKey)
		}
	}
	if len(keys) > 0 {
		if failed, err := s.Objects.DeleteMany(context.WithoutCancel(ctx), keys); err != nil {
			s.logger().Printf("delete: %d objects left in storage: %v", len(failed), err)
		}
	}
	return nil
}

// trashSources moves the source files of photos to the trash. It returns
// the photos to delete (those whose files could all be handled), the paths
// that are gone, and the photos with no source left, whose indexing jobs
// can be forgotten.
func (s *Server) trashSources(ctx context.Context, ids []string, resp *deleteResponse) (keep, removed, forget []string, err error) {
	sources, err := s.Library.SourcesOf(ctx, ids)
	if err != nil {
		return nil, nil, nil, err
	}
photos:
	for _, id := range ids {
		var gone []string
		for _, src := range sources[id] {
			info, err := os.Stat(src.Path)
			switch {
			case errors.Is(err, fs.ErrNotExist):
				gone = append(gone, src.Path) // already gone
				continue
			case err != nil:
				resp.Failed = append(resp.Failed, deleteFailure{ID: id, Error: fmt.Sprintf("%s: %v", src.Path, err)})
				continue photos
			}
			// Only trash files whose content is the one indexed, by the
			// crawler's own rule; a changed file is left for the next crawl.
			if !(jobs.FileState{Size: src.Size, ModTime: src.ModTime}).Unchanged(info.Size(), info.ModTime()) {
				s.logger().Printf("delete %s: %s changed since it was crawled, not moved to the trash", id, src.Path)
				continue
			}
			if _, err := trash.Move(s.PhotosRoot, src.Path); err != nil {
				// Files already moved stay in the trash; a retry sees
				// them as gone.
				resp.Failed = append(resp.Failed, deleteFailure{ID: id, Error: err.Error()})
				continue photos
			}
			resp.Trashed++
			gone = append(gone, src.Path)
		}
		keep = append(keep, id)
		removed = append(removed, gone...)
		if len(gone) == len(sources[id]) {
			forget = append(forget, id)
		}
	}
	return keep, removed, forget, nil
}

// isUUID reports whether s looks like a photo id, so a bad one doesn't
// fail the whole batch in Postgres.
func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
				return false
			}
		}
	}
	return true
}

// features tells the web app which optional features this server has.
func (s *Server) features(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"image_search":  !s.NoImageSearch,
		"source_delete": s.AllowSourceDelete,
		"trash_dir":     trash.Dir,
	})
}
