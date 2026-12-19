package library

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Source is a file the crawler found a photo's content in.
type Source struct {
	Path    string
	Size    int64
	ModTime time.Time
}

// SourcesOf returns the files recorded for each of the given photos, by
// photo id. Unknown ids and photos without files are left out.
func (s *Store) SourcesOf(ctx context.Context, ids []string) (map[string][]Source, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT p.id::text, f.path, f.size, f.mod_time
		FROM photos p JOIN crawled_files f ON f.content_hash = p.content_hash
		WHERE p.id = ANY($1::uuid[]) ORDER BY p.id, f.path`, ids)
	if err != nil {
		return nil, notFound(err)
	}
	out := map[string][]Source{}
	var id string
	var src Source
	_, err = pgx.ForEachRow(rows, []any{&id, &src.Path, &src.Size, &src.ModTime}, func() error {
		out[id] = append(out[id], src)
		return nil
	})
	return out, notFound(err)
}

// Deleted is a photo removed by DeletePhotos, with the objects it had in
// storage.
type Deleted struct {
	ID           string
	ThumbnailKey string
	OriginalKey  string // empty when the original wasn't stored
}

// DeletePhotos removes photos and their tags in one transaction, and
// forgets the given source paths (files that were moved away). For the
// photos in forget, the indexing job is removed too, so their content is
// indexed again if it reappears; for the others the job stays as a
// tombstone that keeps the crawler from re-queuing them. Unknown ids are
// skipped. It returns what was deleted.
func (s *Store) DeletePhotos(ctx context.Context, ids, removedPaths, forget []string) ([]Deleted, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var deleted []Deleted
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			DELETE FROM photos WHERE id = ANY($1::uuid[])
			RETURNING id::text, content_hash, thumbnail_key, COALESCE(original_key, '')`, ids)
		if err != nil {
			return err
		}
		var hashes []string
		var d Deleted
		var hash string
		_, err = pgx.ForEachRow(rows, []any{&d.ID, &hash, &d.ThumbnailKey, &d.OriginalKey}, func() error {
			deleted = append(deleted, d)
			hashes = append(hashes, hash)
			return nil
		})
		if err != nil {
			return err
		}
		if len(removedPaths) > 0 {
			if _, err := tx.Exec(ctx, "DELETE FROM crawled_files WHERE content_hash = ANY($1) AND path = ANY($2)",
				hashes, removedPaths); err != nil {
				return err
			}
		}
		if len(forget) > 0 {
			forgotten := map[string]bool{}
			for _, id := range forget {
				forgotten[id] = true
			}
			var forgetHashes []string
			for i, d := range deleted {
				if forgotten[d.ID] {
					forgetHashes = append(forgetHashes, hashes[i])
				}
			}
			if _, err := tx.Exec(ctx, "DELETE FROM index_jobs WHERE content_hash = ANY($1)", forgetHashes); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		if err := notFound(err); err == ErrNotFound {
			return nil, err
		}
		return nil, fmt.Errorf("deleting photos: %w", err)
	}
	return deleted, nil
}

// MatchingIDs returns up to limit ids of photos matching q's filters, in id
// order, after the id afterID ("" to start). The embedding, order and
// paging fields of q are ignored.
func (s *Store) MatchingIDs(ctx context.Context, q Query, afterID string, limit int) ([]string, error) {
	if afterID == "" {
		afterID = "00000000-0000-0000-0000-000000000000"
	}
	args := []any{afterID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	cond := whereClause(q, arg)
	if cond == "" {
		cond = "WHERE p.id > $1::uuid"
	} else {
		cond += " AND p.id > $1::uuid"
	}
	rows, err := s.pool.Query(ctx, fmt.Sprintf(
		"SELECT p.id::text FROM photos p %s ORDER BY p.id LIMIT %d", cond, limit), args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// CountMatching counts the photos matching q's filters.
func (s *Store) CountMatching(ctx context.Context, q Query) (int, error) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	var n int
	err := s.pool.QueryRow(ctx, "SELECT count(*)::int FROM photos p "+whereClause(q, arg), args...).Scan(&n)
	return n, err
}

// Filtered reports whether q has any tag, album, date or size filter.
func (q Query) Filtered() bool {
	return len(normalizeTags(q.Tags)) > 0 || q.Album != "" || q.From != nil || q.Before != nil ||
		q.MinPixels > 0 || q.MaxPixels > 0 || q.MinBytes > 0 || q.MaxBytes > 0
}
