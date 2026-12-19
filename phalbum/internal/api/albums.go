package api

import (
	"net/http"
	"net/url"

	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/library"
)

// album is an album with the URL of its cover thumbnail.
type album struct {
	library.Album
	CoverURL *string `json:"cover_url"`
}

func withCover(a library.Album) album {
	out := album{Album: a}
	if a.CoverPhotoID != nil {
		u := "/api/photos/" + url.PathEscape(*a.CoverPhotoID) + "/thumbnail"
		out.CoverURL = &u
	}
	return out
}

func (s *Server) listAlbums(w http.ResponseWriter, r *http.Request) {
	albums, err := s.Library.ListAlbums(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	out := make([]album, len(albums))
	for i, a := range albums {
		out[i] = withCover(a)
	}
	writeJSON(w, http.StatusOK, map[string]any{"albums": out})
}

func (s *Server) createAlbum(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := decode(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	a, err := s.Library.CreateAlbum(r.Context(), body.Name, body.Description)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, withCover(a))
}

func (s *Server) getAlbum(w http.ResponseWriter, r *http.Request) {
	a, err := s.Library.GetAlbum(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, withCover(a))
}

// updateAlbum changes any of name, description and cover_photo_id ("" for
// the default cover).
func (s *Server) updateAlbum(w http.ResponseWriter, r *http.Request) {
	var body library.AlbumChanges
	if err := decode(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	a, err := s.Library.UpdateAlbum(r.Context(), r.PathValue("id"), body)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, withCover(a))
}

func (s *Server) deleteAlbum(w http.ResponseWriter, r *http.Request) {
	if err := s.Library.DeleteAlbum(r.Context(), r.PathValue("id")); err != nil {
		s.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addToAlbum adds photos chosen by id or by filter, like deletePhotos:
// {"photo_ids": [...]} or {"filter": {...}}.
func (s *Server) addToAlbum(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PhotoIDs []string      `json:"photo_ids"`
		Filter   *deleteFilter `json:"filter"`
	}
	if err := decode(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	if (len(body.PhotoIDs) == 0) == (body.Filter == nil) {
		s.writeError(w, r, errBadRequest("give either photo_ids or filter"))
		return
	}
	var filter *library.Query
	if body.Filter != nil {
		q, err := body.Filter.query()
		if err != nil {
			s.writeError(w, r, err)
			return
		}
		filter = &q
	}
	id := r.PathValue("id")
	added, err := s.Library.AddToAlbum(r.Context(), id, body.PhotoIDs, filter)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeAlbumChange(w, r, id, "added", added)
}

// removeFromAlbum takes photos out of an album: {"photo_ids": [...]}.
func (s *Server) removeFromAlbum(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PhotoIDs []string `json:"photo_ids"`
	}
	if err := decode(r, &body); err != nil {
		s.writeError(w, r, err)
		return
	}
	if len(body.PhotoIDs) == 0 {
		s.writeError(w, r, errBadRequest("photo_ids is empty"))
		return
	}
	id := r.PathValue("id")
	removed, err := s.Library.RemoveFromAlbum(r.Context(), id, body.PhotoIDs)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeAlbumChange(w, r, id, "removed", removed)
}

func (s *Server) writeAlbumChange(w http.ResponseWriter, r *http.Request, id, key string, n int) {
	a, err := s.Library.GetAlbum(r.Context(), id)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{key: n, "album": withCover(a)})
}

// manifestPhoto is a photo in an album's manifest, with the URL of its original.
type manifestPhoto struct {
	library.ManifestPhoto
	OriginalURL string `json:"original_url"`
}

// albumManifest lists everything the web app needs to download an album as
// a zip, which it builds itself: the server only serves the originals.
func (s *Server) albumManifest(w http.ResponseWriter, r *http.Request) {
	m, err := s.Library.AlbumManifest(r.Context(), r.PathValue("id"))
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	photos := make([]manifestPhoto, len(m.Photos))
	for i, p := range m.Photos {
		photos[i] = manifestPhoto{ManifestPhoto: p, OriginalURL: "/api/photos/" + url.PathEscape(p.ID) + "/original"}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"album": withCover(m.Album), "photos": photos})
}
