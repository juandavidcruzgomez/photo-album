package library

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrEmptyAlbumName is returned for blank album names.
var ErrEmptyAlbumName = errors.New("album name is empty")

// ErrCoverNotInAlbum is returned when the cover isn't one of the album's photos.
var ErrCoverNotInAlbum = errors.New("the cover must be a photo in the album")

// Album is an album with a summary of its photos.
type Album struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// CoverPhotoID is the chosen cover, or else the newest photo; nil for an
	// empty album.
	CoverPhotoID *string   `json:"cover_photo_id"`
	Photos       int       `json:"photos"`
	Bytes        int64     `json:"bytes"` // total size of the originals
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// AlbumRef names an album a photo is in.
type AlbumRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

const albumColumns = `a.id::text, a.name, a.description,
	COALESCE(a.cover_photo_id, (
		SELECT ap.photo_id FROM album_photos ap JOIN photos p ON p.id = ap.photo_id
		WHERE ap.album_id = a.id ORDER BY p.captured_at DESC NULLS LAST, p.id LIMIT 1))::text,
	(SELECT count(*)::int FROM album_photos ap WHERE ap.album_id = a.id),
	(SELECT COALESCE(sum(p.size), 0)::bigint FROM album_photos ap JOIN photos p ON p.id = ap.photo_id
	 WHERE ap.album_id = a.id),
	a.created_at, a.updated_at`

// ListAlbums returns all albums, most recently changed first.
func (s *Store) ListAlbums(ctx context.Context) ([]Album, error) {
	rows, err := s.pool.Query(ctx, "SELECT "+albumColumns+" FROM albums a ORDER BY a.updated_at DESC, a.id")
	if err != nil {
		return nil, err
	}
	albums, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Album])
	if albums == nil {
		albums = []Album{}
	}
	return albums, err
}

// GetAlbum returns one album.
func (s *Store) GetAlbum(ctx context.Context, id string) (Album, error) {
	return s.getAlbum(ctx, s.pool, id)
}

// rowQuerier is satisfied by both the pool and a transaction.
type rowQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func (s *Store) getAlbum(ctx context.Context, q rowQuerier, id string) (Album, error) {
	rows, err := q.Query(ctx, "SELECT "+albumColumns+" FROM albums a WHERE a.id = $1", id)
	if err != nil {
		return Album{}, notFound(err)
	}
	a, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Album])
	return a, notFound(err)
}

// CreateAlbum creates an empty album.
func (s *Store) CreateAlbum(ctx context.Context, name, description string) (Album, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Album{}, ErrEmptyAlbumName
	}
	var id string
	err := s.pool.QueryRow(ctx,
		"INSERT INTO albums (name, description) VALUES ($1, $2) RETURNING id::text",
		name, strings.TrimSpace(description)).Scan(&id)
	if err != nil {
		return Album{}, err
	}
	return s.GetAlbum(ctx, id)
}

// AlbumChanges are the fields of an album to change; nil fields are kept.
// An empty CoverPhotoID goes back to the default cover.
type AlbumChanges struct {
	Name         *string `json:"name"`
	Description  *string `json:"description"`
	CoverPhotoID *string `json:"cover_photo_id"`
}

// UpdateAlbum changes an album's name, description or cover.
func (s *Store) UpdateAlbum(ctx context.Context, id string, c AlbumChanges) (Album, error) {
	set := []string{"updated_at = now()"}
	args := []any{id}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if c.Name != nil {
		name := strings.TrimSpace(*c.Name)
		if name == "" {
			return Album{}, ErrEmptyAlbumName
		}
		set = append(set, "name = "+arg(name))
	}
	if c.Description != nil {
		set = append(set, "description = "+arg(strings.TrimSpace(*c.Description)))
	}
	var album Album
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if c.CoverPhotoID != nil {
			if *c.CoverPhotoID == "" {
				set = append(set, "cover_photo_id = NULL")
			} else {
				var in bool
				err := tx.QueryRow(ctx, `SELECT EXISTS (
					SELECT 1 FROM album_photos WHERE album_id = $1 AND photo_id = $2)`, id, *c.CoverPhotoID).Scan(&in)
				if err != nil {
					return err
				}
				if !in {
					return ErrCoverNotInAlbum
				}
				set = append(set, "cover_photo_id = "+arg(*c.CoverPhotoID)+"::uuid")
			}
		}
		tag, err := tx.Exec(ctx, "UPDATE albums SET "+strings.Join(set, ", ")+" WHERE id = $1", args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		album, err = s.getAlbum(ctx, tx, id)
		return err
	})
	if errors.Is(err, ErrCoverNotInAlbum) {
		return Album{}, err
	}
	return album, notFound(err)
}

// DeleteAlbum deletes an album. Its photos are kept.
func (s *Store) DeleteAlbum(ctx context.Context, id string) error {
	tag, err := s.pool.Exec(ctx, "DELETE FROM albums WHERE id = $1", id)
	if err != nil {
		return notFound(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AddToAlbum adds photos to an album: the given ids, or with a non-nil
// filter every photo matching its filters (the embedding and paging fields
// are ignored). Unknown ids and photos already in the album are skipped. It
// returns how many photos were added.
func (s *Store) AddToAlbum(ctx context.Context, albumID string, photoIDs []string, filter *Query) (int, error) {
	args := []any{albumID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	var cond string
	if filter != nil {
		cond = whereClause(*filter, arg)
	} else {
		if len(photoIDs) == 0 {
			return 0, nil
		}
		cond = "WHERE p.id = ANY(" + arg(photoIDs) + "::uuid[])"
	}
	var added int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			INSERT INTO album_photos (album_id, photo_id)
			SELECT $1::uuid, p.id FROM photos p `+cond+`
			ON CONFLICT DO NOTHING`, args...)
		if err != nil {
			return err
		}
		added = int(tag.RowsAffected())
		return touchAlbum(ctx, tx, albumID)
	})
	return added, notFound(err)
}

// RemoveFromAlbum takes photos out of an album and returns how many were in it.
func (s *Store) RemoveFromAlbum(ctx context.Context, albumID string, photoIDs []string) (int, error) {
	var removed int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "DELETE FROM album_photos WHERE album_id = $1 AND photo_id = ANY($2::uuid[])",
			albumID, photoIDs)
		if err != nil {
			return err
		}
		removed = int(tag.RowsAffected())
		// Forget a cover that's no longer in the album.
		if _, err := tx.Exec(ctx, `UPDATE albums SET cover_photo_id = NULL
			WHERE id = $1 AND cover_photo_id = ANY($2::uuid[])`, albumID, photoIDs); err != nil {
			return err
		}
		return touchAlbum(ctx, tx, albumID)
	})
	return removed, notFound(err)
}

// touchAlbum marks an album as changed, failing with ErrNotFound if it
// doesn't exist.
func touchAlbum(ctx context.Context, tx pgx.Tx, id string) error {
	tag, err := tx.Exec(ctx, "UPDATE albums SET updated_at = now() WHERE id = $1", id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ManifestPhoto is a photo as listed in an album's download.
type ManifestPhoto struct {
	ID          string     `json:"id"`
	Filename    string     `json:"filename"`
	Extension   string     `json:"extension"`
	MimeType    string     `json:"mime_type"`
	Size        int64      `json:"size"`
	Width       int        `json:"width"`
	Height      int        `json:"height"`
	TakenAt     *time.Time `json:"taken_at"`
	CapturedAt  *time.Time `json:"captured_at"`
	CameraMake  string     `json:"camera_make,omitempty"`
	CameraModel string     `json:"camera_model,omitempty"`
	Latitude    *float64   `json:"latitude,omitempty"`
	Longitude   *float64   `json:"longitude,omitempty"`
	Tags        []string   `json:"tags"`
}

// Manifest is everything needed to download an album: the album and all
// its photos in album order (hand-set positions first, then oldest first).
type Manifest struct {
	Album  Album           `json:"album"`
	Photos []ManifestPhoto `json:"photos"`
}

// AlbumManifest returns an album with all its photos and their tags.
func (s *Store) AlbumManifest(ctx context.Context, id string) (*Manifest, error) {
	var m Manifest
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		if m.Album, err = s.getAlbum(ctx, tx, id); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT p.id::text, p.filename, p.extension, p.mime_type, p.size, p.width, p.height,
			       p.taken_at, p.captured_at, COALESCE(p.camera_make, ''), COALESCE(p.camera_model, ''),
			       p.latitude, p.longitude,
			       ARRAY(SELECT t.name FROM photo_tags pt JOIN tags t ON t.id = pt.tag_id
			             WHERE pt.photo_id = p.id ORDER BY lower(t.name))
			FROM album_photos ap JOIN photos p ON p.id = ap.photo_id
			WHERE ap.album_id = $1
			ORDER BY ap.position NULLS LAST, p.captured_at NULLS LAST, p.id`, id)
		if err != nil {
			return err
		}
		m.Photos, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ManifestPhoto])
		return err
	})
	if err != nil {
		return nil, notFound(err)
	}
	if m.Photos == nil {
		m.Photos = []ManifestPhoto{}
	}
	return &m, nil
}
