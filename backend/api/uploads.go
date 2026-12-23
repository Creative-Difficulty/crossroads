package api

// Uploading pictures and videos (package uploads stores them), and deleting
// them again: only their uploader can, and not once they're part of shipped
// work.

import (
	"net/http"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
	"github.com/scherepi/crossroads-backend/uploads"
)

// upload is POST /uploads: a multipart form with one picture or video in
// "file". It answers {"url": "..."}.
func (a *API) upload(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	file, ok := uploads.Read(w, r)
	if !ok {
		return
	}
	defer file.Close()
	url, err := a.Uploads.Save(r.Context(), user.ID, file)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusCreated, map[string]string{"url": url})
}

// deleteUpload is DELETE /uploads {"url": "..."}.
func (a *API) deleteUpload(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	var body struct {
		URL string `json:"url"`
	}
	if !decode(w, r, &body) {
		return
	}
	key, ok := a.Uploads.Key(body.URL, user.ID)
	if !ok {
		respond.Error(w, http.StatusNotFound, "That isn't a picture or video you uploaded.")
		return
	}
	// Locked like shipping, so a ship can't claim an entry with this file
	// between the check and the delete.
	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)
	if _, err := q.LockUser(r.Context(), user.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	shipped, err := q.UploadInShippedWork(r.Context(), db.UploadInShippedWorkParams{UserID: user.ID, Url: body.URL})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if shipped {
		respond.Error(w, http.StatusConflict, "It's in shipped work or a journal entry that can't change anymore, so it stays.")
		return
	}
	if err := a.Uploads.Delete(r.Context(), key); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
