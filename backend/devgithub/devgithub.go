// Package devgithub is a stand-in for GitHub's API for local development, so
// the review page's GitHub stats and checks work on the made-up example
// projects. It's only mounted when DEV_MODE=1 (see main.go), and serves the
// few endpoints the github package reads.
//
// Other repos are read from GitHub itself when Real is set, as main.go does,
// so a real public repo can be tried in dev mode too.
//
// Repos whose owner starts with "dev-" exist, with commits made up from the
// repo's name, so they're the same every time. Words in the repo name pick a
// case to try:
//
//	private, missing, broken   the repo doesn't exist or is private
//	stale                      no commits since the event started
//	template                   the README is a framework's template
//	no-readme                  there's no README
//	team                       someone else made a third of the commits
//	cad                        only CAD models (a word of its own: not "arcade")
//	pcb                        a KiCad board, its gerbers and firmware, with a
//	                           picture in the README
//	mesh                       only STL meshes: no CAD source, no PCB
//	journal                    a JOURNAL.md in the main folder, an entry a
//	                           commit
package devgithub

import (
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/httputil"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/scherepi/crossroads-backend/respond"
)

type Fake struct {
	// Where reads of repos not owned by "dev-…" go, like
	// https://api.github.com, with Token if it's set. Empty: they don't exist.
	Real, Token string
	// When the example repos were started, and when time starts counting.
	Created, HoursStart time.Time
	// For tests: files by repo name, then path, added to or replacing the
	// made-up ones, in a commit of their own.
	Files map[string]map[string]string
}

func (f *Fake) Routes() chi.Router {
	r := chi.NewRouter()
	r.Use(f.passThrough)
	r.Route("/repos/{owner}/{repo}", func(r chi.Router) {
		r.Get("/", f.repo)
		r.Get("/commits", f.commits)
		r.Get("/commits/{sha}", f.commit)
		r.Get("/readme", f.readme)
		r.Get("/git/trees/{sha}", f.tree)
		r.Get("/contents/*", f.contents)
	})
	return r
}

// passThrough sends reads of a repo whose owner doesn't start with "dev-" to
// Real, and answers with what it said.
func (f *Fake) passThrough(next http.Handler) http.Handler {
	real, _ := url.Parse(f.Real)
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.Out.URL.Path, r.Out.URL.RawPath = routePath(r.In), ""
		r.SetURL(real)
		if f.Token != "" {
			r.Out.Header.Set("Authorization", "Bearer "+f.Token)
		}
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.SplitN(strings.TrimPrefix(routePath(r), "/"), "/", 3)
		if f.Real == "" || r.Method != http.MethodGet || len(parts) < 2 || parts[0] != "repos" ||
			strings.HasPrefix(strings.ToLower(parts[1]), "dev-") {
			next.ServeHTTP(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

// routePath is r's path after where the fake is mounted.
func routePath(r *http.Request) string {
	if rctx := chi.RouteContext(r.Context()); rctx != nil && rctx.RoutePath != "" {
		return rctx.RoutePath
	}
	return r.URL.Path
}

func has(r *http.Request, word string) bool {
	return strings.Contains(strings.ToLower(chi.URLParam(r, "repo")), word)
}

func exists(r *http.Request) bool {
	return strings.HasPrefix(strings.ToLower(chi.URLParam(r, "owner")), "dev-") &&
		!has(r, "private") && !has(r, "missing") && !has(r, "broken")
}

func notFound(w http.ResponseWriter) {
	respond.JSON(w, http.StatusNotFound, map[string]string{"message": "Not Found"})
}

func (f *Fake) repo(w http.ResponseWriter, r *http.Request) {
	if !exists(r) {
		notFound(w)
		return
	}
	owner, repo := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	commits := f.all(r)
	pushed := f.Created
	if len(commits) > 0 {
		pushed = commits[0].date
	}
	respond.JSON(w, http.StatusOK, map[string]any{
		"full_name":        owner + "/" + repo,
		"html_url":         "https://github.com/" + owner + "/" + repo,
		"description":      "An example project (dev mode)",
		"language":         []string{"TypeScript", "Rust", "Python", "C", "Go", "Svelte"}[hash(repo)%6],
		"stargazers_count": hash(repo) % 40,
		"private":          false,
		"fork":             false,
		"archived":         false,
		"created_at":       f.Created,
		"pushed_at":        pushed,
		"default_branch":   "main",
	})
}

type commit struct {
	sha, message, author string
	date                 time.Time
}

var messages = []string{
	"Add the first screen", "Fix crash on start", "Tidy up the README", "Make it faster", "Add settings",
	"Handle empty input", "Style the buttons", "Add tests", "Fix typo", "Save progress between runs",
	"Refactor the main loop", "Add a dark theme", "Fix off-by-one in the parser", "Deploy config",
}

// all makes up a repo's commits, newest first: one every 9 to 19 hours from
// Created until now.
func (f *Fake) all(r *http.Request) []commit {
	owner, repo := chi.URLParam(r, "owner"), chi.URLParam(r, "repo")
	end := time.Now()
	if has(r, "stale") {
		end = f.HoursStart.Add(-24 * time.Hour)
	}
	var out []commit
	t := f.Created
	for i := 0; ; i++ {
		h := hash(fmt.Sprintf("%s/%s#%d", owner, repo, i))
		t = t.Add(time.Duration(9+h%11) * time.Hour)
		if t.After(end) {
			break
		}
		author := owner
		if has(r, "team") && i%3 == 2 {
			author = "dev-friend"
		}
		out = append(out, commit{
			sha: fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("%s/%s#%d", owner, repo, i)))), message: messages[h%uint32(len(messages))],
			author: author, date: t.UTC(),
		})
	}
	// Files set for the repo are its newest commit, made now.
	if extra := f.Files[repo]; len(extra) > 0 {
		h := sha1.New()
		for _, path := range slices.Sorted(maps.Keys(extra)) {
			fmt.Fprintf(h, "%s\x00%s\x00", path, extra[path])
		}
		out = append(out, commit{sha: fmt.Sprintf("%x", h.Sum(nil)), message: "Update the files", author: owner, date: time.Now().UTC()})
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out
}

func (f *Fake) commits(w http.ResponseWriter, r *http.Request) {
	if !exists(r) {
		notFound(w)
		return
	}
	var matching []commit
	since, _ := time.Parse(time.RFC3339, r.URL.Query().Get("since"))
	until, _ := time.Parse(time.RFC3339, r.URL.Query().Get("until"))
	for _, c := range f.all(r) {
		if (since.IsZero() || !c.date.Before(since)) && (until.IsZero() || !c.date.After(until)) {
			matching = append(matching, c)
		}
	}
	perPage, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	perPage, page = max(perPage, 1), max(page, 1)
	if pages := (len(matching) + perPage - 1) / perPage; pages > 1 {
		w.Header().Set("Link", fmt.Sprintf(`<%s?per_page=%d&page=%d>; rel="last"`, r.URL.Path, perPage, pages))
	}
	body := []map[string]any{}
	for i := (page - 1) * perPage; i < min(page*perPage, len(matching)); i++ {
		c := matching[i]
		body = append(body, map[string]any{
			"sha":    c.sha,
			"commit": map[string]any{"message": c.message, "author": map[string]any{"name": c.author, "date": c.date}},
			"author": map[string]any{"login": c.author},
		})
	}
	respond.JSON(w, http.StatusOK, body)
}

func (f *Fake) commit(w http.ResponseWriter, r *http.Request) {
	if !exists(r) {
		notFound(w)
		return
	}
	h := hash(chi.URLParam(r, "sha"))
	respond.JSON(w, http.StatusOK, map[string]any{
		"stats": map[string]int{"additions": 4 + int(h%140), "deletions": int(h % 45)},
	})
}

const readme = `# %s

A small project made during Crossroads. It does one thing well, and this
README says how to run it, what it does, and what's next.

## Running it

Clone it, install the dependencies, and start it.
`

const templateReadme = `# React + Vite

This template provides a minimal setup to get React working in Vite with HMR and some ESLint rules.
`

func (f *Fake) readme(w http.ResponseWriter, r *http.Request) {
	if !exists(r) || has(r, "no-readme") {
		notFound(w)
		return
	}
	text := fmt.Sprintf(readme, chi.URLParam(r, "repo"))
	if words(r, "pcb") {
		text += "\n![The board, assembled](renders/board.png)\n"
	}
	if has(r, "template") {
		text = templateReadme
	}
	respond.JSON(w, http.StatusOK, map[string]string{
		"content": base64.StdEncoding.EncodeToString([]byte(text)), "encoding": "base64",
	})
}

// files is the repo's files by path, made up from the words in its name: a
// README, plus CAD models, meshes, a board and its firmware, or code, and
// with "journal" a JOURNAL.md.
func (f *Fake) files(r *http.Request) map[string]string {
	repo := chi.URLParam(r, "repo")
	paths := []string{"README.md", "src/main.ts", "src/app.ts", "package.json"}
	switch {
	case words(r, "cad"):
		paths = []string{"README.md", "LICENSE", "models/body.step", "models/body.stl", "renders/front.png"}
	case words(r, "pcb"):
		paths = []string{"README.md", "pcb/board.kicad_pcb", "pcb/board.kicad_sch", "pcb/board.kicad_pro", "production/gerbers.zip",
			"firmware/main.c", "case/case.stl", "case/case.f3d", "renders/board.png"}
	case words(r, "mesh"):
		paths = []string{"README.md", "models/thing.stl", "models/thing-lid.stl"}
	}
	files := map[string]string{}
	for _, path := range paths {
		files[path] = path + " of " + repo
	}
	if has(r, "journal") {
		files["JOURNAL.md"] = f.journal(r)
	}
	for path, contents := range f.Files[repo] {
		files[path] = contents
	}
	return files
}

// journal makes up a JOURNAL.md, an entry for each commit since time started
// counting, so it grows as time goes by.
func (f *Fake) journal(r *http.Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "---\ntitle: %q\n---\n", chi.URLParam(r, "repo"))
	commits := f.all(r)
	slices.Reverse(commits) // oldest first
	for _, c := range commits {
		if !c.date.Before(f.HoursStart) {
			fmt.Fprintf(&b, "\n# %s: %s\n\nWorked on it: %s.\n\n**Total time spent: %dh**\n",
				c.date.Format("January 2"), c.message, strings.ToLower(c.message), 1+hash(c.sha)%4)
		}
	}
	return b.String()
}

// tree lists the repo's files, at any commit: the fake only has them as they
// are now.
func (f *Fake) tree(w http.ResponseWriter, r *http.Request) {
	if !exists(r) {
		notFound(w)
		return
	}
	tree := []map[string]any{}
	for _, path := range slices.Sorted(maps.Keys(f.files(r))) {
		if r.URL.Query().Has("recursive") || !strings.Contains(path, "/") {
			tree = append(tree, map[string]any{"path": path, "type": "blob"})
		}
	}
	respond.JSON(w, http.StatusOK, map[string]any{"tree": tree, "truncated": false})
}

// words is whether word is one of the words of the repo's name, split at
// dashes: "cad" isn't in "arcade".
func words(r *http.Request, word string) bool {
	return slices.Contains(strings.Split(strings.ToLower(chi.URLParam(r, "repo")), "-"), word)
}

// contents is a file, at any commit (the fake only has them as they are
// now): as it is, or as GitHub renders it, roughly, for an Accept with html.
func (f *Fake) contents(w http.ResponseWriter, r *http.Request) {
	path := chi.URLParam(r, "*")
	contents, ok := f.files(r)[path]
	if !exists(r) || !ok {
		notFound(w)
		return
	}
	if strings.Contains(r.Header.Get("Accept"), "html") {
		fmt.Fprintf(w, `<article class="markdown-body"><pre>%s</pre></article>`, html.EscapeString(contents))
	} else {
		io.WriteString(w, contents)
	}
}

func hash(s string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()
}
