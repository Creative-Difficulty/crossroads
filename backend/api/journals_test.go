package api_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

type journalEntry struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Body    string `json:"body"`
	Seconds int    `json:"seconds"`
	Claimed bool   `json:"claimed"`
}

func entryBody(title string, seconds int) map[string]any {
	return map[string]any{"title": title, "body": "What I did, and why.\n\n![the board](https://example.com/board.png)", "seconds": seconds}
}

// newHardware makes a hardware project, with no Hackatime projects, on repo,
// in JOURNAL.md mode if journalMd.
func (e *env) newHardware(t *testing.T, user *db.User, repo string, journalMd bool) int64 {
	t.Helper()
	body := projectNamed("hw-"+repo, "unused")
	body["repo_url"] = "https://github.com/dev-example/" + repo
	body["hardware"], body["journal_mode"] = true, map[bool]string{true: "journal_md", false: "crossroads"}[journalMd]
	body["hackatime_projects"] = []string{}
	delete(body, "category")
	return e.createProject(t, user, body).ID
}

func (e *env) getProject(t *testing.T, user *db.User, id int64) project {
	t.Helper()
	var p project
	e.mustCall(t, user, http.StatusOK, "GET", "/api/projects/"+itoa(id), nil, &p)
	return p
}

// ship ships a project, which has to work.
func (e *env) ship(t *testing.T, user *db.User, projectID int64) submission {
	t.Helper()
	status, s, problem := e.submit(t, user, projectID)
	if status != http.StatusCreated {
		t.Fatalf("shipping project %d: got %d %q", projectID, status, problem.Error)
	}
	return s
}

// shipJournal writes a journal entry of seconds on a hardware project and
// ships it.
func (e *env) shipJournal(t *testing.T, user *db.User, projectID int64, seconds int) int64 {
	t.Helper()
	e.mustCall(t, user, http.StatusCreated, "POST", "/api/projects/"+itoa(projectID)+"/journal", entryBody("Work", seconds), nil)
	return e.ship(t, user, projectID).ID
}

// refuses checks user's request is refused with status want and a problem
// containing contains.
func (e *env) refuses(t *testing.T, user *db.User, want int, method, url string, body any, contains string) {
	t.Helper()
	var problem apiError
	if status := e.call(t, user, method, url, body, &problem); status != want || !strings.Contains(problem.Error, contains) {
		t.Errorf("%s %s: got %d %q, want %d with %q", method, url, status, problem.Error, want, contains)
	}
}

func TestJournals(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	id := e.newHardware(t, user, "pcb-board", false)
	path := "/api/projects/" + itoa(id)

	// Software projects have no journal.
	software := e.createProject(t, user, projectNamed("racer", "racer"))
	e.refuses(t, user, http.StatusConflict, "POST", "/api/projects/"+itoa(software.ID)+"/journal", entryBody("x", 3600), "software project")

	// Nor is it anyone else's to write in.
	e.refuses(t, e.newUser(t, "U2"), http.StatusNotFound, "POST", path+"/journal", entryBody("x", 3600), "")

	// Nothing to ship before an entry, and an entry has to say how long.
	e.refuses(t, user, http.StatusUnprocessableEntity, "POST", path+"/submissions", map[string]any{}, "Write a journal entry")
	e.refuses(t, user, http.StatusUnprocessableEntity, "POST", path+"/journal", entryBody("Nothing", 0), "how long")
	e.refuses(t, user, http.StatusUnprocessableEntity, "POST", path+"/journal", entryBody("Marathon", 11*3600), "at most 10 hours")
	var first journalEntry
	e.mustCall(t, user, http.StatusCreated, "POST", path+"/journal", entryBody("Schematic", 2*3600), &first)
	e.mustCall(t, user, http.StatusOK, "PATCH", path+"/journal/"+itoa(first.ID), entryBody("Schematic", 3*3600), &first)
	if p := e.getProject(t, user, id); len(p.Journal) != 1 || *p.UnsubmittedSeconds != 3*3600 || p.JournalMd || p.HackatimeSeconds != nil {
		t.Fatalf("before shipping: %+v", p)
	}

	// Its own Hackatime time on a software project isn't touched by journal
	// time, and the other way round.
	e.hackatime.set("U1", "racer", 3600)

	// Shipping claims the entries, without Hackatime projects, which locks
	// them.
	ship := e.ship(t, user, id)
	p := e.getProject(t, user, id)
	if s := p.Submissions[0]; ship.NewSeconds != 3*3600 || !s.Journal || len(s.HackatimeProjects) != 0 || !p.Journal[0].Claimed || *p.UnsubmittedSeconds != 0 {
		t.Errorf("after shipping: %+v %+v", ship, p)
	}
	e.refuses(t, user, http.StatusConflict, "PATCH", path+"/journal/"+itoa(first.ID), entryBody("More", 3600), "shipped")
	e.refuses(t, user, http.StatusConflict, "DELETE", path+"/journal/"+itoa(first.ID), nil, "shipped")
	if s := e.ship(t, user, software.ID); s.NewSeconds != 3600 {
		t.Errorf("shipping the software project's hour: %+v", s)
	}

	// An entry written while it waits can be added to the ship.
	recount := path + "/submissions/" + itoa(ship.ID) + "/recount"
	e.refuses(t, user, http.StatusUnprocessableEntity, "POST", recount, nil, "no new journal time")
	// An entry needs a picture or video, when it's written and when it's changed.
	e.refuses(t, user, http.StatusUnprocessableEntity, "POST", path+"/journal",
		map[string]any{"title": "Routing", "body": "No pictures.", "seconds": 3600}, "at least one picture or video")
	e.refuses(t, user, http.StatusUnprocessableEntity, "POST", path+"/journal",
		map[string]any{"title": "Routing", "body": "Only code: `![x](y.png)` and `<img>`.", "seconds": 3600}, "at least one picture or video")
	var second journalEntry
	e.mustCall(t, user, http.StatusCreated, "POST", path+"/journal", entryBody("Routing", 3600), &second)
	// Pictures that show count, and limits are in characters, not bytes.
	for _, body := range []string{"![rev [2] board](https://example.com/b.png)", "The ` key broke.\n\n![x](https://example.com/b.png)\n\nThen the ` key worked.",
		"![x][1]\n\n[1]: https://example.com/b.png", "<VIDEO src='https://example.com/b.mp4'></VIDEO>",
		"```pio run```\n\n![x](https://example.com/b.png)\n\n```pio upload```", "1. ```\n   code\n   ```\n\n![my\nboard](https://example.com/b.png)"} {
		e.mustCall(t, user, http.StatusOK, "PATCH", path+"/journal/"+itoa(second.ID), map[string]any{"title": strings.Repeat("🔧", 200), "body": body, "seconds": 3600}, nil)
	}
	e.refuses(t, user, http.StatusUnprocessableEntity, "PATCH", path+"/journal/"+itoa(second.ID), map[string]any{"title": "Routing", "body": "![]()", "seconds": 3600}, "at least one picture or video")
	e.refuses(t, user, http.StatusUnprocessableEntity, "PATCH", path+"/journal/"+itoa(second.ID),
		map[string]any{"title": "Routing", "body": "Picture taken out.", "seconds": 3600}, "at least one picture or video")
	if _, err := e.pool.Exec(context.Background(), "update journal_entries set body = 'No pictures.' where id = $1", second.ID); err != nil {
		t.Fatal(err) // for the journal_pictures check
	}
	var counted submission
	if e.mustCall(t, user, http.StatusOK, "POST", recount, nil, &counted); counted.NewSeconds != 4*3600 {
		t.Errorf("after adding the new entry: %d seconds", counted.NewSeconds)
	}

	// Reviewers see the entries it claimed, with checks for journal ships.
	if detail, checks := e.checks(t, reviewer, ship.ID); len(detail.Journal) != 2 || checks["journal_pictures"] != "fail" || checks["hackatime_dropped"] != "" {
		t.Errorf("the review page: %d entries, checks %v", len(detail.Journal), checks)
	}
	var timeline struct {
		Events []struct {
			DisplayFields []struct {
				Label string `json:"label"`
				Value string `json:"value"`
			} `json:"displayFields"`
		} `json:"events"`
	}
	if status := e.sidekick(t, "FETCH_PROJECT_TIMELINE", map[string]any{"projectId": itoa(id)}, &timeline); status != http.StatusOK || len(timeline.Events) == 0 {
		t.Fatalf("Sidekick's timeline: got %d %+v", status, timeline)
	}
	if f := timeline.Events[0].DisplayFields; len(f) != 3 || f[1].Label != "Journal: Schematic (3h)" || !strings.HasPrefix(f[1].Value, "What I did, and why.") {
		t.Errorf("Sidekick's ship fields: %+v", f)
	}

	// A rejection frees the entries. Undoing it needs them as they were.
	e.decide(t, reviewer, ship.ID, map[string]any{"action": "reject", "feedback": "Show the board."})
	e.mustCall(t, user, http.StatusOK, "PATCH", path+"/journal/"+itoa(second.ID), entryBody("Routing, with pictures", 3600), nil)
	e.refuses(t, reviewer, http.StatusConflict, "POST", "/api/review/submissions/"+itoa(ship.ID)+"/reopen", map[string]any{"reason": "Oops."}, "journal entries have changed")

	// Shipping again claims them all again, and an approval pays them. A
	// rejection undone with the entries as they were claims them again.
	again := e.shipJournal(t, user, id, 1800)
	e.decide(t, reviewer, again, map[string]any{"action": "reject", "feedback": "Show the board."})
	if p := e.getProject(t, user, id); p.Journal[0].Claimed {
		t.Error("a rejected ship's entries are still claimed")
	}
	e.mustCall(t, reviewer, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(again)+"/reopen", map[string]any{"reason": "Oops."}, nil)
	if p := e.getProject(t, user, id); !p.Journal[0].Claimed || p.Submissions[0].NewSeconds != 4*3600+1800 {
		t.Errorf("after undoing the rejection: %+v", p)
	}
	e.approveAllTheWay(t, reviewer, again)
	if p := e.getProject(t, user, id); p.Submissions[0].NewSeconds != 4*3600+1800 || *p.UnsubmittedSeconds != 0 {
		t.Errorf("after shipping again: %+v", p.Submissions[0])
	}
}

// JOURNAL.md mode: the project's journal is the JOURNAL.md in its repo. A ship
// claims no time and pins the commit it was made at; the review page names it
// and the last ship's before it, and reviewers set the hours. Anyone can read
// the JOURNAL.md at a pinned commit, sent to be cached for good; nothing else
// is read from GitHub, and errors aren't cached.
func TestJournalMd(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	id := e.newHardware(t, user, "journal-board", true)
	path := "/api/projects/" + itoa(id)
	type pin struct {
		Repo   string `json:"repo"`
		Commit string `json:"commit"`
		Last   *struct {
			Commit string `json:"commit"`
		} `json:"last"`
	}
	// pinned is a ship's pinned JOURNAL.md, checking it claims no time and
	// has no entries.
	pinned := func(shipID int64) pin {
		t.Helper()
		var page struct {
			Submission struct {
				NewSeconds int `json:"new_seconds"`
			} `json:"submission"`
			Journal   []journalEntry `json:"journal"`
			JournalMd *pin           `json:"journal_md"`
		}
		e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(shipID), nil, &page)
		if page.JournalMd == nil || page.Submission.NewSeconds != 0 || len(page.Journal) != 0 {
			t.Fatalf("ship %d: %+v", shipID, page)
		}
		return *page.JournalMd
	}
	read := func(sha string) (status int, text string, header http.Header) {
		rec := httptest.NewRecorder()
		e.router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/journal-md/"+sha, nil))
		return rec.Code, rec.Body.String(), rec.Header()
	}
	const forGood = "public, max-age=31536000, immutable"

	// Once a project's committed to its journal, it can't switch to the
	// other, so a project never has both; software projects can't have it;
	// and it turns off writing entries on the platform.
	platform := "/api/projects/" + itoa(e.newHardware(t, user, "pcb-board", false))
	e.mustCall(t, user, http.StatusCreated, "POST", platform+"/journal", entryBody("Routed it", 600), nil)
	e.refuses(t, user, http.StatusConflict, "PATCH", platform, map[string]any{"journal_mode": "journal_md"}, "since you've written a journal entry")
	software := projectNamed("racer", "racer")
	software["journal_mode"] = "journal_md"
	e.refuses(t, user, http.StatusUnprocessableEntity, "POST", "/api/projects", software, "Only hardware")
	e.refuses(t, user, http.StatusConflict, "POST", path+"/journal", entryBody("x", 3600), "JOURNAL.md")

	// Shipping needs a JOURNAL.md, in the main folder (any capitalisation),
	// of a public repo on GitHub.
	e.github.Files = map[string]map[string]string{
		"nested-board": {"docs/JOURNAL.md": "# Nested\n"},
		"lower-board":  {"Journal.MD": "# Lower case\n", "docs/journal.md": "not this one"},
	}
	for repo, why := range map[string]string{"https://gitlab.com/someone/board": "on GitHub",
		"https://github.com/dev-example/pcb-board": "no JOURNAL.md", "https://github.com/dev-example/nested-board": "no JOURNAL.md"} {
		e.mustCall(t, user, http.StatusOK, "PATCH", path, map[string]any{"repo_url": repo}, nil)
		e.refuses(t, user, http.StatusUnprocessableEntity, "POST", path+"/submissions", map[string]any{}, why)
	}
	e.mustCall(t, user, http.StatusOK, "PATCH", path, map[string]any{"repo_url": "https://github.com/dev-example/journal-board"}, nil)
	if p := e.getProject(t, user, id); !p.JournalMd || len(p.Journal) != 0 || p.UnsubmittedSeconds != nil {
		t.Errorf("the project: %+v", p)
	}

	// The first ship: nothing before it to compare with. Read without signing in.
	firstID := e.ship(t, user, id).ID
	first := pinned(firstID)
	if first.Repo != "https://github.com/dev-example/journal-board" || len(first.Commit) != 40 || first.Last != nil {
		t.Fatalf("first ship: %+v", first)
	}
	status, old, header := read(first.Commit)
	if status != http.StatusOK || !strings.Contains(old, "Total time spent") || header.Get("Cache-Control") != forGood {
		t.Fatalf("reading the first: %d %v %q", status, header, old)
	}
	// GitHub's rendering of it, cached the same way.
	if status, html, header := read(first.Commit + "/html"); status != http.StatusOK || !strings.Contains(html, `class="markdown-body"`) || header.Get("Cache-Control") != forGood {
		t.Errorf("reading the first rendered: %d %v %.40q", status, header, html)
	}

	// The reviewer sets the hours, which go over its claim, so they say why
	// and someone else signs it off.
	if status, result := e.decide(t, reviewer, firstID, map[string]any{"action": "approve", "approved_seconds": 3 * 3600}); status != http.StatusUnprocessableEntity || !strings.Contains(result.Error, "Say how you counted") {
		t.Errorf("approving hours without a reason: got %d %q, want 422", status, result.Error)
	}
	status, result := e.decide(t, reviewer, firstID, map[string]any{"action": "approve", "approved_seconds": 3 * 3600,
		"override_reason": "Counted 3 hours in the JOURNAL.md: parts and schematic."})
	if status != http.StatusOK || *result.Submission.ApprovedSeconds != 3*3600 {
		t.Fatalf("approving: got %d %+v", status, result.Submission)
	}
	if result.Submission.Status == "fraud_check" {
		e.decide(t, reviewer, firstID, map[string]any{"action": "approve"})
	}
	hq := e.newStageReviewer(t, "UHQ", false, false, true)
	if status, result := e.decide(t, hq, firstID, map[string]any{"action": "approve"}); status != http.StatusOK || result.Submission.Status != "approved" {
		t.Fatalf("signing off: got %d %+v", status, result.Submission)
	}

	// The maker writes more, in a new commit: it's compared with the first.
	const signed = "https://private-user-images.githubusercontent.com/107307994/629272127-d08eb092-acad-4209-be25-c966cc5bad15.png?jwt=eyJhbGciOiJIUzI1NiJ9.e30.sig"
	e.github.Files["journal-board"] = map[string]string{"JOURNAL.md": old + "\n# Later: soldering\n\n![board](" + signed + ")\n"}
	secondID := e.ship(t, user, id).ID
	second := pinned(secondID)
	if second.Commit == first.Commit || second.Last == nil || second.Last.Commit != first.Commit {
		t.Fatalf("second ship: %+v, first %s", second, first.Commit)
	}
	if _, text, _ := read(second.Commit); !strings.Contains(text, "Later: soldering") {
		t.Errorf("reading the second: %q", text)
	}
	// A picture GitHub signed for 5 minutes is read as its own link, which
	// lasts.
	if _, html, _ := read(second.Commit + "/html"); strings.Contains(html, "private-user-images") ||
		!strings.Contains(html, "(https://github.com/user-attachments/assets/d08eb092-acad-4209-be25-c966cc5bad15") {
		t.Errorf("a signed picture in the rendering: %q", html)
	}

	// Rejected, it's never compared with: the next is compared with the first.
	if status, result := e.decide(t, reviewer, secondID, map[string]any{"action": "reject", "feedback": "Add more pictures."}); status != http.StatusOK {
		t.Fatalf("rejecting: got %d %q", status, result.Error)
	}
	if third := pinned(e.ship(t, user, id).ID); third.Last == nil || third.Last.Commit != first.Commit {
		t.Errorf("after a rejection: %+v", third)
	}

	// A commit no ship pinned isn't read from GitHub, and isn't cached.
	for _, sha := range []string{strings.Repeat("a", 40), "HEAD", strings.ToUpper(first.Commit)} {
		if status, _, header := read(sha); status != http.StatusNotFound || header.Get("Cache-Control") != "no-store" {
			t.Errorf("reading %s: got %d %v", sha, status, header)
		}
	}
	// Nor is one whose repo is gone.
	if _, err := e.pool.Exec(context.Background(), "update submissions set journal_repo = 'https://github.com/dev-example/missing-journal' where journal_commit = $1", second.Commit); err != nil {
		t.Fatal(err)
	}
	if status, _, header := read(second.Commit); status != http.StatusNotFound || header.Get("Cache-Control") != "no-store" {
		t.Errorf("reading from a repo that's gone: got %d %v", status, header)
	}

	// Any capitalisation is read under the name it has.
	lower := pinned(e.ship(t, user, e.newHardware(t, user, "lower-board", true)).ID)
	if status, text, header := read(lower.Commit); status != http.StatusOK || text != "# Lower case\n" || header.Get("X-Journal-Path") != "Journal.MD" {
		t.Errorf("reading a journal.md: %d %v %q", status, header, text)
	}
}

// A JOURNAL.md ship can be approved at 0h, but its reviewer says how they
// counted, as cutting any other ship to 0h takes a reason.
func TestJournalMdZeroHours(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	user, reviewer := e.newUser(t, "UMAKER"), e.newStageReviewer(t, "UREVIEWER", true, false, false)
	fraud, hq := e.newStageReviewer(t, "UFRAUD", false, true, false), e.newStageReviewer(t, "UHQ", true, false, true)
	if _, err := e.pool.Exec(context.Background(), "update users set can_hardware_fraud_review = true where id = $1", fraud.ID); err != nil {
		t.Fatal(err)
	}
	fraud.CanHardwareFraudReview = true
	project := e.newHardware(t, user, "journal-board", true)
	const why = "Only the readme changed."
	step := func(what string, by *db.User, id int64, hours int, reason string, fields map[string]any, want string) {
		t.Helper()
		body := map[string]any{"action": "approve", "approved_seconds": hours * 3600, "override_reason": reason}
		for k, v := range fields {
			body[k] = v
		}
		status, result := e.decide(t, by, id, body)
		if want == "" {
			if status != http.StatusUnprocessableEntity || !strings.Contains(result.Error, "Say how you counted") {
				t.Fatalf("%s: got %d %q, want 422", what, status, result.Error)
			}
			return
		}
		if status != http.StatusOK || result.Submission.Status != want {
			t.Fatalf("%s: got %d %q %+v, want %s", what, status, result.Error, result.Submission, want)
		}
	}

	id := e.ship(t, user, project).ID
	step("0h without saying why", reviewer, id, 0, "", nil, "")
	step("0h", reviewer, id, 0, why, nil, "awaiting_hq")
	// Sent back, the reviewer starts from what they wrote.
	if _, result := e.decide(t, hq, id, map[string]any{"action": "send_back", "internal_notes": "Look again."}); result.Submission.Status != "pending" {
		t.Fatalf("sending back: %q %+v", result.Error, result.Submission)
	}
	var kept string
	if e.pool.QueryRow(context.Background(), "select coalesce(override_reason, '') from submissions where id = $1", id).Scan(&kept); kept != why {
		t.Errorf("after the send-back the reason is %q, want %q", kept, why)
	}
	step("0h again", reviewer, id, 0, why, nil, "awaiting_hq")
	step("HQ going up without a reason of its own", hq, id, 2, "", nil, "")
	step("HQ signing off 0h", hq, id, 0, "", nil, "approved")

	// Nothing's over what it claimed, so HQ's own review is still final.
	step("HQ's own 0h", hq, e.ship(t, user, project).ID, 0, why, nil, "approved")

	id = e.ship(t, user, project).ID
	step("3h, to the fraud check", reviewer, id, 3, "Three entries.", map[string]any{"send_to_fraud": true}, "fraud_check")
	step("the fraud check cutting it to 0h", fraud, id, 0, "", nil, "awaiting_hq")
	step("HQ going back up without a reason", hq, id, 3, "", nil, "")
	step("HQ signing off the cut", hq, id, 0, "", nil, "approved")
}

// A JOURNAL.md ship claims no time, so whether it's big enough for the fraud
// check goes by the hours its reviewer approves.
func TestJournalMdBigShip(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "UMAKER")
	project := e.newHardware(t, user, "journal-board", true)
	check := func(id int64) string {
		t.Helper()
		for _, c := range e.detail(t, reviewer, id).Checks {
			if c.ID == "large_ship" {
				return c.Status
			}
		}
		return "none"
	}
	for _, c := range []struct {
		seconds             int
		status, check, flag string
	}{{20 * 3600, "awaiting_hq", "pass", ""}, {20*3600 + 1, "fraud_check", "fail", "large_ship"}} {
		id := e.ship(t, user, project).ID
		if got := check(id); got != "none" {
			t.Errorf("before anyone counted its hours, the check says %s", got)
		}
		status, result := e.decide(t, reviewer, id, map[string]any{"action": "approve", "approved_seconds": c.seconds, "override_reason": "Counted its entries."})
		if status != http.StatusOK || result.Submission.Status != c.status {
			t.Fatalf("approving %ds: got %d %q at %s, want %s", c.seconds, status, result.Error, result.Submission.Status, c.status)
		}
		if flags := strings.Join(e.detail(t, reviewer, id).Submission.FraudReasons, " "); flags != c.flag || check(id) != c.check {
			t.Errorf("approved for %ds: flagged for %q, the check says %s", c.seconds, flags, check(id))
		}
		if c.status == "awaiting_hq" { // so it can be shipped again
			e.decide(t, reviewer, id, map[string]any{"action": "reject", "feedback": "Add pictures."})
		}
	}
}

// A project that tracked on Hackatime before journals, whose maker picks
// JOURNAL.md: its Hackatime time from before then that no ship claimed
// counts once, on its first approved JOURNAL.md ship (a rejected one doesn't
// use it up). Hackatime time tracked after never counts.
func TestLegacyHackatime(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	body := projectNamed("board", "board-fw")
	body["repo_url"] = "https://github.com/dev-example/journal-board"
	id := e.createProject(t, user, body).ID
	e.hackatime.set("U1", "board-fw", 2*3600)
	e.ship(t, user, id)
	e.review(t, id, "approved")
	// 5 hours before journals (just below), 2 of them
	// shipped, and 4 after, which don't count.
	e.hackatime.addSpan("U1", "board-fw", time.Now().AddDate(0, 0, -5), 5*3600)
	e.hackatime.addSpan("U1", "board-fw", time.Now().Add(time.Minute), 4*3600)
	e.hackatime.set("U1", "board-fw", 9*3600)
	// What migration 87 did, past the rules that came with it.
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, "begin; set local session_replication_role = replica; update projects set hardware = true, journal_mode = null, journals_live_at = now(), category = null where id = "+itoa(id)+"; commit"); err != nil {
		t.Fatal(err)
	}

	legacy := func() (bool, *int) {
		t.Helper()
		p := e.getProject(t, user, id)
		if p.LegacyHackatimeCutoff != nil && time.Since(*p.LegacyHackatimeCutoff) > time.Minute {
			t.Errorf("the cutoff: %v", p.LegacyHackatimeCutoff)
		}
		return p.LegacyHackatimeCutoff != nil, p.LegacyHackatimeSeconds
	}
	ship := func() submission {
		t.Helper()
		s := e.ship(t, user, id)
		if s.NewSeconds != 0 {
			t.Fatalf("shipping claimed time: %+v", s)
		}
		return s
	}

	if on, seconds := legacy(); !on || seconds == nil || *seconds != 3*3600 {
		t.Fatalf("the maker's page before picking: %v %v", on, seconds)
	}
	e.mustCall(t, user, http.StatusConflict, "POST", "/api/projects/"+itoa(id)+"/submissions", nil, nil)
	e.mustCall(t, user, http.StatusOK, "PATCH", "/api/projects/"+itoa(id), map[string]any{"journal_mode": "journal_md"}, nil)
	picked := "You picked your JOURNAL.md. board-fw's 3h from before " + time.Now().Format("January 2") + " that no ship claimed still counts once, on your next ship. " +
		"After it, Hackatime doesn't count on this hardware project. board-fw stays locked to this project, so no other project can use it."
	if m := e.getProject(t, user, id).Submissions[0].Messages; len(m) == 0 || m[len(m)-1].Message != picked {
		t.Errorf("what picking told the maker: %+v, want %q", m, picked)
	}
	if on, seconds := legacy(); !on || seconds == nil || *seconds != 3*3600 {
		t.Fatalf("the maker's page before shipping: %v %v", on, seconds)
	}
	// Its ship keeps its Hackatime projects and those 3 hours, and reviewers
	// get Hackatime's numbers. Rejecting it leaves them to count.
	first := ship()
	if len(first.HackatimeProjects) != 1 || first.LegacyHackatimeSeconds == nil || *first.LegacyHackatimeSeconds != 3*3600 {
		t.Fatalf("the first JOURNAL.md ship: %+v", first)
	}
	if on, _ := legacy(); on {
		t.Errorf("the maker's page while it's in review still says it's to come")
	}
	var d struct {
		Submission submission `json:"submission"`
		Hackatime  *struct {
			Seconds int `json:"seconds"`
		} `json:"hackatime"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(first.ID), nil, &d)
	if d.Hackatime == nil || d.Hackatime.Seconds != 9*3600 || *d.Submission.LegacyHackatimeSeconds != 3*3600 {
		t.Errorf("the review page: %+v %+v", d.Submission, d.Hackatime)
	}
	e.decide(t, reviewer, first.ID, map[string]any{"action": "reject", "feedback": "Add pictures."})
	if _, seconds := legacy(); seconds == nil || *seconds != 3*3600 {
		t.Fatalf("after a rejection: %v", seconds)
	}
	var told []string
	for _, m := range e.getProject(t, user, id).Submissions[0].Messages {
		if m.Kind == "note" {
			told = append(told, m.Message)
		}
	}
	if want := "Ship #2 was rejected. Its 3h carried over from Hackatime still counts once, on your next ship."; len(told) != 1 || told[0] != want {
		t.Errorf("what the rejection told the maker: %q, want %q", told, want)
	}
	second := ship()
	if *second.LegacyHackatimeSeconds != 3*3600 {
		t.Fatalf("shipping again after the rejection: %+v", second)
	}
	// Its hours have to be said, even 0: it claims none.
	if status, _ := e.decide(t, reviewer, second.ID, map[string]any{"action": "approve", "override_reason": "It shows 4h."}); status != http.StatusUnprocessableEntity {
		t.Fatalf("approving without the hours: got %d", status)
	}
	if status, result := e.decide(t, reviewer, second.ID, map[string]any{"action": "approve", "approved_seconds": 0, "override_reason": "All of it was a tutorial."}); status != http.StatusOK || result.Submission.Status != "approved" {
		t.Fatalf("approving: got %d %q %+v", status, result.Error, result.Submission)
	}
	// Once one is approved, that time has been claimed, on their Hackatime
	// too, and never counts again.
	if on, seconds := legacy(); on || seconds != nil {
		t.Errorf("after approval: %v %v", on, seconds)
	}
	if claimed := must(e.queries.ClaimedSecondsForUser(ctx, user.ID)); claimed != 5*3600 {
		t.Errorf("their claimed Hackatime time: %d", claimed)
	}
	third := ship()
	if len(third.HackatimeProjects) != 0 || third.LegacyHackatimeSeconds != nil {
		t.Errorf("the next ship: %+v", third)
	}
	// Hackatime's long days are only checked on a ship with Hackatime time.
	for id, want := range map[int64]bool{first.ID: true, third.ID: false} {
		var d struct {
			Checks []struct {
				ID string `json:"id"`
			} `json:"checks"`
		}
		e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(id), nil, &d)
		got := false
		for _, c := range d.Checks {
			got = got || c.ID == "long_day"
		}
		if len(d.Checks) == 0 || got != want {
			t.Errorf("ship %d has the long day check: %v of %d checks, want %v", id, got, len(d.Checks), want)
		}
	}
}
