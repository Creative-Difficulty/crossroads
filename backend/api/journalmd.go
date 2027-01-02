package api

// JOURNAL.md mode. A JOURNAL.md mode submission pins its repo and the commit
// it was made at (submissions.journal_repo, journal_commit). Reviewers read
// its JOURNAL.md at that commit, compared with the last ship's, through
// GET /api/journal-md/{sha}. What's at a commit never changes, so the answer
// is sent to be cached for a year by Cloudflare, in front of the site, and
// nothing is copied or kept here. So is GitHub's rendering of it, which the
// review page shows.

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/github"
	"github.com/scherepi/crossroads-backend/respond"
)

// journalName is the name of the JOURNAL.md in repo's main folder at commit:
// any capitalisation of journal.md, since GitHub's names are case-sensitive
// and makers write it every way. It returns github.ErrNotFound if there's none.
func (a *API) journalName(ctx context.Context, repo, commit string) (string, error) {
	names, err := a.GitHub.Files(ctx, repo, commit, false)
	if err != nil {
		return "", err
	}
	if i := slices.IndexFunc(names, func(name string) bool { return strings.EqualFold(name, "journal.md") }); i >= 0 {
		return names[i], nil
	}
	return "", github.ErrNotFound
}

// readJournalMd is the JOURNAL.md in repo's main folder at commit, as text or
// as GitHub renders it (html), and its name there. Most are called JOURNAL.md,
// so that's asked for first.
func (a *API) readJournalMd(ctx context.Context, repo, commit string, html bool) (text []byte, name string, err error) {
	name = "JOURNAL.md"
	if text, err = a.GitHub.File(ctx, repo, commit, name, html); errors.Is(err, github.ErrNotFound) {
		if name, err = a.journalName(ctx, repo, commit); err == nil {
			text, err = a.GitHub.File(ctx, repo, commit, name, html)
		}
	}
	return text, name, err
}

var (
	commitSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// signedImage is a picture's link in GitHub's rendering, signed to work
	// for 5 minutes. The rendering is cached for a year, so it's changed back
	// to the picture's own link, which signs a fresh one each time it's opened.
	signedImage = regexp.MustCompile(`https://private-user-images\.githubusercontent\.com/\d+/\d+-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.[A-Za-z0-9]+\?jwt=[^"'\s<>]*`)
)

// journalPin is where a JOURNAL.md mode submission's JOURNAL.md is.
type journalPin struct {
	Repo, Commit string // https://github.com/<owner>/<repo>, and a commit SHA
}

// pinJournalMd finds the newest commit of the GitHub repo at repoURL, and
// checks it has a JOURNAL.md in its main folder, for a JOURNAL.md mode
// submission. If not, or GitHub can't say, it returns a problem to show them,
// and its status.
func (a *API) pinJournalMd(ctx context.Context, repoURL string) (pin journalPin, status int, problem string) {
	owner, repo, ok := github.ParseRepo(repoURL)
	if !ok || a.GitHub == nil {
		return pin, http.StatusUnprocessableEntity, "JOURNAL.md mode needs the project's repo link to be a public repo on GitHub."
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	pin.Repo = "https://github.com/" + owner + "/" + repo
	commit, err := a.GitHub.HeadCommit(ctx, pin.Repo)
	if err == nil {
		_, err = a.journalName(ctx, pin.Repo, commit)
	}
	if err != nil {
		status, problem = journalProblem(pin.Repo, err)
		return pin, status, problem
	}
	pin.Commit = commit
	return pin, 0, ""
}

// journalProblem is what to tell someone when a JOURNAL.md couldn't be read
// from repo, and its status.
func journalProblem(repo string, err error) (int, string) {
	switch {
	case errors.Is(err, github.ErrNotFound):
		return http.StatusUnprocessableEntity, "There's no JOURNAL.md in the main folder of your repo on GitHub, or the repo is private. It has to be called JOURNAL.md (journal.md works too)."
	case errors.Is(err, github.ErrRateLimited):
		log.Printf("JOURNAL.md in %s: %v", repo, err)
		return http.StatusTooManyRequests, "GitHub isn't letting Crossroads read repos right now: it has had too many requests from us this hour. Try again in a few minutes."
	default:
		log.Printf("JOURNAL.md in %s: %v", repo, err)
		return http.StatusBadGateway, "Couldn't read the repo on GitHub just now. Try again in a bit."
	}
}

// getJournalMd is GET /api/journal-md/{sha}: the JOURNAL.md, as text (its
// name in the repo in X-Journal-Path), at a commit a JOURNAL.md mode
// submission pinned. GET /api/journal-md/{sha}/html is the same file as
// GitHub renders it, which the review page sanitises again and shows. Both are
// read from the repo on GitHub, on our rate limit, so only reviewers can ask; a
// commit no submission pinned is 404 without asking GitHub. The repo is public,
// so it's fine for Cloudflare to answer anyone from its cache. A commit never changes,
// so the answer is sent to be cached for a year; errors aren't.
func (a *API) getJournalMd(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	sha := chi.URLParam(r, "sha")
	repo, err := "", pgx.ErrNoRows
	if commitSHA.MatchString(sha) {
		repo, err = a.Queries.JournalRepoAt(r.Context(), &sha)
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		respond.Error(w, http.StatusNotFound, "That isn't a commit a JOURNAL.md was shipped at.")
		return
	case err != nil:
		respond.ServerError(w, r, err)
		return
	case a.GitHub == nil:
		respond.Error(w, http.StatusServiceUnavailable, "Crossroads can't read GitHub right now.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	html := strings.HasSuffix(r.URL.Path, "/html")
	text, path, err := a.readJournalMd(ctx, repo, sha, html)
	switch {
	case errors.Is(err, github.ErrNotFound):
		respond.Error(w, http.StatusNotFound, "Couldn't read the JOURNAL.md at that commit: the repo, the commit or the file is gone, or the repo is private now.")
		return
	case err != nil:
		status, problem := journalProblem(repo, err)
		respond.Error(w, status, problem)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	contentType := "text/markdown; charset=utf-8"
	if html {
		contentType = "text/plain; charset=utf-8" // not a page of ours
		text = signedImage.ReplaceAll(text, []byte("https://github.com/user-attachments/assets/$1"))
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Journal-Path", path) // its name in the repo, for links to it
	w.Write(text)
}
