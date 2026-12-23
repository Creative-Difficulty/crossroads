package api

// Journals: a hardware project's time comes from its journal, not Hackatime.
// Usually that's entries written on Crossroads: each says how long it took,
// and each ship claims every entry no ship has claimed yet (an entry a
// rejected ship claimed is free again). Claimed entries can't change.
//
// A project in JOURNAL.md mode, chosen when it's made, for makers who bring
// a journal from another program, keeps its journal in the JOURNAL.md in its
// repo instead. Its ships claim no time: each pins the commit of its JOURNAL.md
// (journalmd.go), and reviewers read it and set the hours.

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/projectkind"
	"github.com/scherepi/crossroads-backend/respond"
)

// maxEntrySeconds is the most one entry written on the platform can claim.
// Longer sessions are split into several entries.
const maxEntrySeconds = 10 * 3600

type journalEntryJSON struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"` // Markdown
	Seconds   int32     `json:"seconds"`
	Claimed   bool      `json:"claimed"` // a ship in review or approved claimed it, so it can't change
	CreatedAt time.Time `json:"created_at"`
}

func toJournalEntryJSON(e db.JournalEntry, claimed bool) journalEntryJSON {
	return journalEntryJSON{
		ID: e.ID, Title: e.Title, Body: e.Body,
		Seconds: e.Seconds, Claimed: claimed, CreatedAt: e.CreatedAt,
	}
}

// lockJournal locks the person and their project for changing its journal,
// like shipping does, so a ship never counts an entry that's changing. If
// something's wrong, it answers the request itself and ok is false.
func (a *API) lockJournal(w http.ResponseWriter, r *http.Request, q *db.Queries, user *db.User) (project db.Project, ok bool) {
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return project, false
	}
	if _, err := q.LockUser(r.Context(), user.ID); err != nil {
		respond.ServerError(w, r, err)
		return project, false
	}
	project, err := q.LockProject(r.Context(), db.LockProjectParams{ID: id, UserID: user.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
	case err != nil:
		respond.ServerError(w, r, err)
	// Its journal is kept on any kind, but only written on a hardware project
	// that keeps it on Crossroads (projectkind).
	case projectkind.Of(project) == projectkind.Software:
		respond.Error(w, http.StatusConflict, "This is a software project, so its journal is read-only: its time comes from Hackatime.")
	case projectkind.Of(project) == projectkind.HardwareJournalMd:
		respond.Error(w, http.StatusConflict, "This project is in JOURNAL.md mode, so its journal is the JOURNAL.md in its repo, and its entries on Crossroads are read-only.")
	case projectkind.Of(project) == projectkind.HardwareHackatime:
		respond.Error(w, http.StatusConflict, "This project tracks its time with Lapse / Hackatime, so it has no journal on Crossroads.")
	case projectkind.Of(project) == projectkind.HardwareUnchosen:
		respond.Error(w, http.StatusConflict, pickModeFirst)
	// A hard reject keeps its evidence as reviewers saw it.
	case project.ResubmitBlockedAt != nil:
		respond.Error(w, http.StatusForbidden, hardRejectedProblem)
	default:
		return project, true
	}
	return project, false
}

// mediaTag is a picture or video written as HTML.
var mediaTag = regexp.MustCompile(`(?i)<(img|video)\b`)

// showsWork is whether an entry's Markdown has a picture or video in it, which
// the editor writes as ![…](…) for both. One in code is only text.
func showsWork(body string) (found bool) {
	src := []byte(body)
	ast.Walk(goldmark.DefaultParser().Parse(text.NewReader(src)), func(n ast.Node, _ bool) (ast.WalkStatus, error) {
		switch n := n.(type) {
		case *ast.Image:
			found = found || len(n.Destination) > 0
		case *ast.RawHTML:
			found = found || mediaTag.Match(n.Segments.Value(src))
		case *ast.HTMLBlock:
			found = found || mediaTag.Match(n.Lines().Value(src))
		}
		return ast.WalkContinue, nil
	})
	return found
}

// saveJournalEntry is POST /projects/{projectID}/journal, which writes an
// entry, and PATCH /projects/{projectID}/journal/{entryID}, which changes one.
func (a *API) saveJournalEntry(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	var f struct {
		Title   string `json:"title"`
		Body    string `json:"body"`
		Seconds int    `json:"seconds"`
	}
	if !decode(w, r, &f) {
		return
	}
	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)
	project, ok := a.lockJournal(w, r, q, user)
	if !ok {
		return
	}
	// Checked after its mode, so a project with no journal here is told why
	// first.
	f.Title, f.Body = strings.TrimSpace(f.Title), strings.TrimSpace(f.Body)
	problem := ""
	switch {
	case f.Title == "":
		problem = "Give the entry a title."
	case utf8.RuneCountInString(f.Title) > 200:
		problem = "Keep the title under 200 characters."
	case f.Body == "":
		problem = "Write what you did, why, and what went wrong."
	case utf8.RuneCountInString(f.Body) > 50_000:
		problem = "Keep an entry under 50,000 characters. Split it into two."
	case f.Seconds < 60:
		problem = "Say how long you worked on this: at least a minute."
	case f.Seconds > maxEntrySeconds:
		problem = "One entry can claim at most 10 hours. Split longer work into several entries."
	case !showsWork(f.Body):
		problem = "Add at least one picture or video of your work."
	}
	if problem != "" {
		respond.Error(w, http.StatusUnprocessableEntity, problem)
		return
	}
	entry, status := db.JournalEntry{}, http.StatusCreated
	if chi.URLParam(r, "entryID") == "" {
		// Sent again because the answer got lost on the way: it's saved already.
		var rows []db.ListJournalEntriesRow
		if rows, err = q.ListJournalEntries(r.Context(), project.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if len(rows) > 0 {
			last := rows[len(rows)-1]
			if e := last.JournalEntry; !last.Claimed && e.Title == f.Title && e.Body == f.Body && e.Seconds == int32(f.Seconds) {
				respond.JSON(w, http.StatusOK, toJournalEntryJSON(e, false))
				return
			}
		}
		entry, err = q.CreateJournalEntry(r.Context(), db.CreateJournalEntryParams{
			ProjectID: project.ID, Title: f.Title, Body: f.Body, Seconds: int32(f.Seconds),
		})
	} else {
		id, ok := lockEntry(w, r, q, project)
		if !ok {
			return
		}
		entry, err = q.UpdateJournalEntry(r.Context(), db.UpdateJournalEntryParams{
			ID: id, Title: f.Title, Body: f.Body, Seconds: int32(f.Seconds),
		})
		status = http.StatusOK
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, status, toJournalEntryJSON(entry, false))
}

// lockEntry locks one of a project's entries for changing it: only an
// unclaimed one.
func lockEntry(w http.ResponseWriter, r *http.Request, q *db.Queries, project db.Project) (id int64, ok bool) {
	if id, ok = idParam(w, r, "entryID"); !ok {
		return 0, false
	}
	claimed, err := q.LockJournalEntry(r.Context(), db.LockJournalEntryParams{ID: id, ProjectID: project.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respond.Error(w, http.StatusNotFound, "That journal entry doesn't exist.")
	case err != nil:
		respond.ServerError(w, r, err)
	case claimed:
		respond.Error(w, http.StatusConflict, "This entry was shipped, so it can't change anymore.")
	default:
		return id, true
	}
	return 0, false
}

func (a *API) deleteJournalEntry(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	tx, err := a.Pool.Begin(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	defer tx.Rollback(r.Context())
	q := a.Queries.WithTx(tx)
	project, ok := a.lockJournal(w, r, q, user)
	if !ok {
		return
	}
	id, ok := lockEntry(w, r, q, project)
	if !ok {
		return
	}
	if err := q.DeleteJournalEntry(r.Context(), id); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if err := tx.Commit(r.Context()); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// unclaimedSeconds is the time in entries that no ship has claimed.
func unclaimedSeconds(entries []db.ListJournalEntriesRow) (seconds int) {
	for _, e := range entries {
		if !e.Claimed {
			seconds += int(e.JournalEntry.Seconds)
		}
	}
	return seconds
}

// submissionJournal is the entries a ship claimed, oldest first.
func (a *API) submissionJournal(ctx context.Context, submissionID int64) ([]journalEntryJSON, error) {
	entries, err := a.Queries.ListSubmissionJournalEntries(ctx, &submissionID)
	if err != nil {
		return nil, err
	}
	out := []journalEntryJSON{}
	for _, e := range entries {
		out = append(out, toJournalEntryJSON(e, true))
	}
	return out, nil
}
