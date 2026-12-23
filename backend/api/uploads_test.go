package api_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/uploads"
)

// Only the uploader can delete an image, and not while it's in a journal
// entry.
func TestDeleteUploads(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	e.api.Uploads = &uploads.Store{Dir: t.TempDir(), BaseURL: "http://localhost/uploads/"}
	router := chi.NewRouter()
	router.Mount("/api", e.api.Routes()) // uploading is only routed with a store
	e.router = router
	maker, other := e.newUser(t, "U1"), e.newUser(t, "U2")

	upload := func(user *db.User) string {
		t.Helper()
		var img, body bytes.Buffer
		png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2)))
		form := multipart.NewWriter(&body)
		part, _ := form.CreateFormFile("file", "board.png")
		part.Write(img.Bytes())
		form.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/uploads", &body)
		req.Header.Set("Content-Type", form.FormDataContentType())
		rec := httptest.NewRecorder()
		e.router.ServeHTTP(rec, req.WithContext(auth.WithUser(req.Context(), user)))
		var out struct {
			URL string `json:"url"`
		}
		json.NewDecoder(rec.Body).Decode(&out)
		if rec.Code != http.StatusCreated || out.URL == "" {
			t.Fatalf("uploading: %d", rec.Code)
		}
		return out.URL
	}

	url := upload(maker)
	e.mustCall(t, other, http.StatusNotFound, "DELETE", "/api/uploads", map[string]any{"url": url}, nil)
	e.mustCall(t, maker, http.StatusNoContent, "DELETE", "/api/uploads", map[string]any{"url": url}, nil)

	// In an entry, shipped or not, it stays.
	shipped := upload(maker)
	id := e.newHardware(t, maker, "pcb-board", false)
	e.mustCall(t, maker, http.StatusCreated, "POST", "/api/projects/"+itoa(id)+"/journal",
		map[string]any{"title": "Board", "body": "Routed it.\n\n![board](" + shipped + ")", "seconds": 3600}, nil)
	e.mustCall(t, maker, http.StatusConflict, "DELETE", "/api/uploads", map[string]any{"url": shipped}, nil)
	e.ship(t, maker, id)
	e.mustCall(t, maker, http.StatusConflict, "DELETE", "/api/uploads", map[string]any{"url": shipped}, nil)

	exists := func(url string) bool {
		key, _ := e.api.Uploads.Key(url, maker.ID)
		_, err := os.Stat(filepath.Join(e.api.Uploads.Dir, filepath.FromSlash(key)))
		return err == nil
	}
	if exists(url) || !exists(shipped) {
		t.Errorf("deleted file exists %v, shipped file exists %v", exists(url), exists(shipped))
	}

	// A hard reject keeps the journal as reviewers saw it: no entry can be
	// added, changed or deleted, and none of its pictures deleted.
	kept, extra := upload(maker), upload(maker)
	stand := e.newHardware(t, maker, "pcb-stand", false)
	path := "/api/projects/" + itoa(stand) + "/journal"
	var claimed, unshipped struct {
		ID int64 `json:"id"`
	}
	e.mustCall(t, maker, http.StatusCreated, "POST", path, map[string]any{"title": "Stand", "body": "![s](" + kept + ")", "seconds": 3600}, &claimed)
	e.ship(t, maker, stand)
	e.mustCall(t, maker, http.StatusCreated, "POST", path, map[string]any{"title": "After", "body": "![x](" + extra + ")", "seconds": 600}, &unshipped)
	e.review(t, stand, "rejected")
	if _, err := e.pool.Exec(t.Context(), "update projects set resubmit_blocked_at = now() where id = $1", stand); err != nil {
		t.Fatal(err)
	}
	e.refuses(t, maker, http.StatusForbidden, "POST", path, entryBody("More", 600), "")
	for _, entry := range []string{itoa(claimed.ID), itoa(unshipped.ID)} {
		e.refuses(t, maker, http.StatusForbidden, "PATCH", path+"/"+entry, entryBody("Changed", 600), "")
		e.refuses(t, maker, http.StatusForbidden, "DELETE", path+"/"+entry, nil, "")
	}
	for _, url := range []string{kept, extra} {
		if status := e.call(t, maker, "DELETE", "/api/uploads", map[string]any{"url": url}, nil); status != http.StatusConflict || !exists(url) {
			t.Errorf("deleting a picture of a hard-rejected journal: %d, still there %v", status, exists(url))
		}
	}
}
