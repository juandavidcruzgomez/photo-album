package api

import (
	"strings"
	"testing"
)

func TestAlbums(t *testing.T) {
	f := newFixture()

	rec := f.do("GET", "/api/albums", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"cover_url":"/api/photos/`+photoID+`/thumbnail"`) {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
	if code, _ := postJSON(f, "/api/albums", `{"name":""}`); code != 400 {
		t.Errorf("blank name: %d", code)
	}
	if code, out := postJSON(f, "/api/albums", `{"name":"Trip","description":"Notes"}`); code != 201 || out["description"] != "Notes" {
		t.Errorf("create: %d %v", code, out)
	}
	if rec := f.do("GET", "/api/albums/"+strings.Repeat("3", 8), nil, ""); rec.Code != 404 {
		t.Errorf("unknown album: %d", rec.Code)
	}
	rec = f.do("PATCH", "/api/albums/"+albumID, strings.NewReader(`{"cover_photo_id":"nope"}`), "application/json")
	if rec.Code != 400 {
		t.Errorf("foreign cover: %d", rec.Code)
	}
	if rec := f.do("DELETE", "/api/albums/"+albumID, nil, ""); rec.Code != 204 {
		t.Errorf("delete: %d", rec.Code)
	}

	// Adding needs exactly one of photo_ids and filter, and a filter that selects.
	for _, bad := range []string{`{}`, `{"photo_ids":["a"],"filter":{"tags":"x"}}`, `{"filter":{}}`, `{"filter":{"q":"dogs"}}`} {
		if code, _ := postJSON(f, "/api/albums/"+albumID+"/photos", bad); code != 400 {
			t.Errorf("%s: %d", bad, code)
		}
	}
	code, out := postJSON(f, "/api/albums/"+albumID+"/photos", `{"filter":{"tags":"sea","from":"2024-01-01"}}`)
	if code != 200 || out["album"] == nil {
		t.Fatalf("add by filter: %d %v", code, out)
	}
	add := f.lib.albumAdds[len(f.lib.albumAdds)-1]
	if add.album != albumID || add.filter == nil || len(add.filter.Tags) != 1 || add.filter.From == nil {
		t.Errorf("add by filter: %+v", add)
	}
	if code, out := postJSON(f, "/api/albums/"+albumID+"/photos/remove", `{"photo_ids":["a","b"]}`); code != 200 || out["removed"] != 2.0 {
		t.Errorf("remove: %d %v", code, out)
	}

	rec = f.do("GET", "/api/albums/"+albumID+"/manifest", nil, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"original_url":"/api/photos/`+photoID+`/original"`) ||
		!strings.Contains(rec.Body.String(), `"tags":["sea"]`) {
		t.Errorf("manifest: %d %s", rec.Code, rec.Body)
	}

	// The album filter reaches searches and filter deletes.
	f.do("GET", "/api/photos?album="+albumID, nil, "")
	if f.lib.lastQuery.Album != albumID {
		t.Errorf("search album: %+v", f.lib.lastQuery)
	}
	if code, _ := postJSON(f, "/api/photos/delete", `{"filter":{"album":"`+albumID+`"},"dry_run":true}`); code != 200 || f.lib.lastQuery.Album != albumID {
		t.Errorf("delete filter album: %d %+v", code, f.lib.lastQuery)
	}
}
