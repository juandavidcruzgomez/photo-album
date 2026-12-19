// Package api is the HTTP API used by the web app: photo search (by text,
// by picture, by similarity), filtering by tags, dates and size, tag
// management, deleting photos, and serving thumbnails and originals.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"log"
	"net/http"
	"sync"

	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/library"
	"github.com/juandavidcruzgomez/photo-album/phalbum/internal/storage"
)

// Library is the part of *library.Store the API uses.
type Library interface {
	Search(ctx context.Context, q library.Query) ([]library.Result, bool, error)
	Get(ctx context.Context, id string) (*library.Detail, error)
	Embedding(ctx context.Context, id string) ([]float32, error)
	Files(ctx context.Context, id string) (*library.Files, error)
	ListTags(ctx context.Context) ([]library.Tag, error)
	CreateTag(ctx context.Context, name string) (library.Tag, error)
	RenameTag(ctx context.Context, id int64, name string) (library.Tag, error)
	DeleteTag(ctx context.Context, id int64) error
	TagPhoto(ctx context.Context, photoID, name string) (library.TagRef, error)
	UntagPhoto(ctx context.Context, photoID string, tagID int64) error
	TagPhotos(ctx context.Context, photoIDs, add []string, remove []int64) error
	Years(ctx context.Context, q library.Query) ([]library.YearCount, error)
	SourcesOf(ctx context.Context, ids []string) (map[string][]library.Source, error)
	DeletePhotos(ctx context.Context, ids, removedPaths, forget []string) ([]library.Deleted, error)
	MatchingIDs(ctx context.Context, q library.Query, afterID string, limit int) ([]string, error)
	CountMatching(ctx context.Context, q library.Query) (int, error)
	ListAlbums(ctx context.Context) ([]library.Album, error)
	GetAlbum(ctx context.Context, id string) (library.Album, error)
	CreateAlbum(ctx context.Context, name, description string) (library.Album, error)
	UpdateAlbum(ctx context.Context, id string, c library.AlbumChanges) (library.Album, error)
	DeleteAlbum(ctx context.Context, id string) error
	AddToAlbum(ctx context.Context, albumID string, photoIDs []string, filter *library.Query) (int, error)
	RemoveFromAlbum(ctx context.Context, albumID string, photoIDs []string) (int, error)
	AlbumManifest(ctx context.Context, id string) (*library.Manifest, error)
}

// Embedder computes CLIP embeddings; *embedding.CLIP satisfies it.
type Embedder interface {
	EmbedTexts(texts ...string) ([][]float32, error)
	EmbedImages(imgs ...image.Image) ([][]float32, error)
}

// Objects reads from object storage, writes back objects rebuilt from
// their source, and deletes the objects of deleted photos; *storage.S3
// satisfies it.
type Objects interface {
	Get(ctx context.Context, key string) (*storage.Object, error)
	Put(ctx context.Context, key, contentType string, body []byte) error
	PutStream(ctx context.Context, key, contentType string, body io.ReadSeeker, size int64) error
	DeleteMany(ctx context.Context, keys []string) (failed []string, err error)
}

// Server serves the API.
type Server struct {
	Library     Library
	Embedder    Embedder
	Objects     Objects
	Static      http.Handler                // serves the web app for non-API paths; nil serves nothing
	Ping        func(context.Context) error // health check; nil means always healthy
	CORSOrigins []string                    // allowed origins; "*" allows any
	Log         *log.Logger                 // request and error log; nil uses the default logger
	// NoImageSearch makes searching by an uploaded picture answer 503, for
	// servers running without the vision model.
	NoImageSearch bool
	// PhotosRoot is the folder tree holding the photos; deleted source
	// files are moved to a trash folder in it.
	PhotosRoot string
	// AllowSourceDelete lets deletions move the source files to the trash.
	AllowSourceDelete bool
	// MaxRebuilds is how many thumbnails may be decoded from source at once;
	// 0 uses the default. Each decode of a large photo takes 50-100 MB.
	MaxRebuilds int

	embedMu  sync.Mutex // CLIP calls are serialized
	repairMu sync.Mutex // guards repairs.running
	deleteMu sync.Mutex // one deletion at a time
	repairs  *repairs
}

// Handler returns the API's HTTP handler with middleware applied.
func (s *Server) Handler() http.Handler {
	s.repairs = newRepairs(s.MaxRebuilds)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.health)
	mux.HandleFunc("GET /api/features", s.features)
	mux.HandleFunc("GET /api/photos", s.listPhotos)
	mux.HandleFunc("POST /api/photos/search", s.searchByImage)
	mux.HandleFunc("POST /api/photos/tags", s.tagPhotos)
	mux.HandleFunc("POST /api/photos/delete", s.deletePhotos)
	mux.HandleFunc("GET /api/years", s.listYears)
	mux.HandleFunc("GET /api/photos/{id}", s.getPhoto)
	mux.HandleFunc("GET /api/photos/{id}/thumbnail", s.thumbnail)
	mux.HandleFunc("GET /api/photos/{id}/original", s.original)
	mux.HandleFunc("POST /api/photos/{id}/tags", s.tagPhoto)
	mux.HandleFunc("DELETE /api/photos/{id}/tags/{tagID}", s.untagPhoto)
	mux.HandleFunc("GET /api/tags", s.listTags)
	mux.HandleFunc("POST /api/tags", s.createTag)
	mux.HandleFunc("PATCH /api/tags/{id}", s.renameTag)
	mux.HandleFunc("DELETE /api/tags/{id}", s.deleteTag)
	mux.HandleFunc("GET /api/albums", s.listAlbums)
	mux.HandleFunc("POST /api/albums", s.createAlbum)
	mux.HandleFunc("GET /api/albums/{id}", s.getAlbum)
	mux.HandleFunc("PATCH /api/albums/{id}", s.updateAlbum)
	mux.HandleFunc("DELETE /api/albums/{id}", s.deleteAlbum)
	mux.HandleFunc("POST /api/albums/{id}/photos", s.addToAlbum)
	mux.HandleFunc("POST /api/albums/{id}/photos/remove", s.removeFromAlbum)
	mux.HandleFunc("GET /api/albums/{id}/manifest", s.albumManifest)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
	})
	if s.Static != nil {
		mux.Handle("/", s.Static)
	}
	return s.logRequests(s.recoverPanics(s.cors(mux)))
}

func (s *Server) logger() *log.Logger {
	if s.Log != nil {
		return s.Log
	}
	return log.Default()
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if s.Ping != nil {
		if err := s.Ping(r.Context()); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "error": err.Error()})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// badRequest marks client errors.
type badRequest struct{ msg string }

func (e badRequest) Error() string { return e.msg }

func errBadRequest(msg string) error { return badRequest{msg} }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// writeError maps an error to a status code and a JSON body.
func (s *Server) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var bad badRequest
	var forbidden errForbidden
	status := http.StatusInternalServerError
	msg := "internal error"
	switch {
	case errors.As(err, &bad), errors.Is(err, library.ErrEmptyTag),
		errors.Is(err, library.ErrEmptyAlbumName), errors.Is(err, library.ErrCoverNotInAlbum):
		status, msg = http.StatusBadRequest, err.Error()
	case errors.As(err, &forbidden):
		status, msg = http.StatusForbidden, err.Error()
	case errors.Is(err, library.ErrNotFound), errors.Is(err, storage.ErrNotFound):
		status, msg = http.StatusNotFound, "not found"
	case errors.Is(err, library.ErrTagExists):
		status, msg = http.StatusConflict, err.Error()
	default:
		s.logger().Printf("error: %s %s: %v", r.Method, r.URL.Path, err)
	}
	// Don't let browsers keep a failure, e.g. a broken image.
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": msg})
}
