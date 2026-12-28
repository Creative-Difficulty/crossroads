package api_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

// kinds is a maker and a reviewer moving projects between software and
// hardware.
type kinds struct {
	*env
	t        *testing.T
	user     *db.User
	reviewer *db.User
}

func newKinds(t *testing.T) kinds {
	e := newEnv(t)
	e.withOutsideChecks(t)
	return kinds{e, t, e.newUser(t, "U1"), e.newReviewer(t)}
}

func (k kinds) get(id int64) project {
	k.t.Helper()
	return k.getProject(k.t, k.user, id)
}

// shipHackatime makes a software project linked to the Hackatime project
// name, with seconds on it, and ships it.
func (k kinds) shipHackatime(name string, seconds int) (project, ship int64) {
	k.t.Helper()
	k.hackatime.set("U1", name, seconds)
	project = k.createProject(k.t, k.user, projectNamed(name, name)).ID
	return project, k.ship(k.t, k.user, project).ID
}

// move has who move project id to hardware or software (with a category,
// which shipping software needs), and returns the status and any problem.
func (k kinds) move(who *db.User, id int64, hardware bool) (int, string) {
	k.t.Helper()
	path := "/api/projects/"
	if who == k.reviewer {
		path = "/api/review/projects/"
	}
	body := map[string]any{"hardware": hardware}
	if !hardware {
		body["category"] = "game"
	}
	var problem apiError
	status := k.call(k.t, who, "PATCH", path+itoa(id), body, &problem)
	return status, problem.Error
}

// notes are the comments on project id's ships its maker sees, oldest
// first: what reviewers' moves and rejections of moved ships told them.
func (k kinds) notes(id int64) []string {
	k.t.Helper()
	var out []string
	for _, s := range slices.Backward(k.get(id).Submissions) {
		for _, m := range s.Messages {
			if m.Kind == "note" {
				out = append(out, m.Message)
			}
		}
	}
	return out
}

func (k kinds) mustMove(who *db.User, id int64, hardware bool) {
	k.t.Helper()
	if status, problem := k.move(who, id, hardware); status != http.StatusOK {
		k.t.Fatalf("moving project %d to hardware=%v: %d %q", id, hardware, status, problem)
	}
}

func (k kinds) refused(who *db.User, id int64, hardware bool, why string) {
	k.t.Helper()
	if status, problem := k.move(who, id, hardware); status/100 != 4 || !strings.Contains(problem, why) {
		k.t.Errorf("moving project %d to hardware=%v: got %d %q, want a refusal with %q", id, hardware, status, problem, why)
	}
}

// A maker can move a project between software and hardware until it's first
// shipped, but has to unlink its Hackatime projects to make software
// hardware. Then only a reviewer can, until a ship has its final approval;
// after that, nobody.
func TestMakersCommitToAKind(t *testing.T) {
	k := newKinds(t)
	path := func(id int64) string { return "/api/projects/" + itoa(id) }

	// Nothing linked or written yet: free either way.
	racer := k.createProject(t, k.user, projectNamed("racer")).ID
	k.mustMove(k.user, racer, true)
	k.mustMove(k.user, racer, false)

	// Linking a Hackatime project keeps it software, until it's unlinked.
	k.hackatime.set("U1", "racer", 3600)
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(racer), map[string]any{"hackatime_projects": []string{"racer"}}, nil)
	if p := k.get(racer); !strings.Contains(p.KindLocked, "unlink all its Hackatime projects") {
		t.Errorf("kind_locked with Hackatime linked: %q", p.KindLocked)
	}
	k.refused(k.user, racer, true, "To move this project to hardware, unlink all its Hackatime projects and save first.")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(racer), map[string]any{"hackatime_projects": []string{}}, nil)
	k.mustMove(k.user, racer, true)

	// Hardware can become software however it tracks its time. Journal entries
	// stay, and count again if it goes back.
	var entry journalEntry
	k.mustCall(t, k.user, http.StatusCreated, "POST", path(racer)+"/journal", entryBody("Wired it", 3600), &entry)
	k.mustMove(k.user, racer, false)
	if p := k.get(racer); deref(p.UnsubmittedSeconds) != 0 {
		t.Errorf("journal time on software: %v, want none", p.UnsubmittedSeconds)
	}
	k.mustMove(k.user, racer, true)
	if p := k.get(racer); p.UnsubmittedSeconds == nil || *p.UnsubmittedSeconds != 3600 {
		t.Errorf("journal time back on hardware: %v, want 3600", p.UnsubmittedSeconds)
	}
	k.mustCall(t, k.user, http.StatusNoContent, "DELETE", path(racer)+"/journal/"+itoa(entry.ID), nil, nil)
	k.mustMove(k.user, racer, false)

	// Lapse / Hackatime time keeps counting as software.
	blinker := k.newHardware(t, k.user, "blinker", false)
	k.hackatime.set("U1", "blinker", 7200)
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(blinker), map[string]any{"journal_mode": "hackatime", "hackatime_projects": []string{"blinker"}}, nil)
	k.mustMove(k.user, blinker, false)
	if p := k.get(blinker); !slices.Equal(p.HackatimeProjects, []string{"blinker"}) || p.UnsubmittedSeconds == nil || *p.UnsubmittedSeconds != 7200 {
		t.Errorf("Lapse / Hackatime time on software: %v of %v, want 7200", p.UnsubmittedSeconds, p.HackatimeProjects)
	}

	// So can one in JOURNAL.md mode.
	stand := k.newHardware(t, k.user, "stand", true)
	k.mustMove(k.user, stand, false)
	k.mustMove(k.user, stand, true)

	// Once a reviewer moved it, only a reviewer moves it back.
	kart, _ := k.shipHackatime("kart", 3600)
	k.mustMove(k.reviewer, kart, true)
	k.review(t, kart, "rejected")
	if p := k.get(kart); p.MovedByReviewerAt == nil || !strings.Contains(p.KindLocked, "A reviewer moved it to hardware") {
		t.Errorf("after a reviewer's move: %+v", p)
	}
	k.refused(k.user, kart, false, "A reviewer moved it to hardware")
	k.mustMove(k.reviewer, kart, false)

	// The fraud check and HQ can still move one its first reviewer approved,
	// and change its category. Its ship goes with it.
	boat, ship := k.shipHackatime("boat", 3600)
	approve := func(want string) {
		t.Helper()
		if status, d := k.decide(t, k.reviewer, ship, map[string]any{"action": "approve", "send_to_fraud": want == "fraud_check"}); status != http.StatusOK || d.Submission.Status != want {
			t.Fatalf("approving to %s: %d %q %+v", want, status, d.Error, d.Submission)
		}
	}
	for _, next := range []string{"fraud_check", "awaiting_hq"} {
		approve(next)
		k.mustCall(t, k.reviewer, http.StatusOK, "PATCH", "/api/review/projects/"+itoa(boat), map[string]any{"category": "cli"}, nil)
		k.mustMove(k.reviewer, boat, true)
		if notes := k.notes(boat); !strings.Contains(notes[len(notes)-1], "this ship from software to hardware. Ship #1 is still reviewed on its time from Hackatime") {
			t.Errorf("moving it at %s told the maker: %q", next, notes)
		}
		k.mustMove(k.reviewer, boat, false)
	}
	approve("approved")
	k.refused(k.reviewer, boat, true, "approved ship as software")
	k.refuses(t, k.reviewer, http.StatusUnprocessableEntity, "PATCH", "/api/review/projects/"+itoa(boat), map[string]any{"category": "cli"}, "its category can't change")

	// Once a ship's approved, nobody can.
	k.mustMove(k.user, racer, true)
	k.shipJournal(t, k.user, racer, 3600)
	k.review(t, racer, "approved")
	k.refused(k.user, racer, false, "approved ship, so it stays hardware")
	k.refused(k.reviewer, racer, false, "approved ship as hardware")
	if p := k.get(racer); !p.TypeFixed {
		t.Errorf("type_fixed after approval: %+v", p)
	}

	// Nor its category, except one from before categories existed getting its first.
	old, _ := k.shipHackatime("old", 3600)
	if _, err := k.pool.Exec(context.Background(), "update projects set category = null where id = $1", old); err != nil {
		t.Fatal(err)
	}
	k.review(t, old, "approved")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(old), map[string]any{"category": "game"}, nil)
	k.refuses(t, k.user, http.StatusUnprocessableEntity, "PATCH", path(old), map[string]any{"category": "cli"}, "its category can't change")

	// A hard reject freezes it.
	cart, _ := k.shipHackatime("cart", 3600)
	k.review(t, cart, "rejected")
	if _, err := k.pool.Exec(context.Background(), "update projects set resubmit_blocked_at = now() where id = $1", cart); err != nil {
		t.Fatal(err)
	}
	if status, _ := k.move(k.user, cart, true); status != http.StatusForbidden {
		t.Errorf("moving a hard-rejected project: got %d", status)
	}

	van, _ := k.shipHackatime("van", 3600)
	k.review(t, van, "rejected")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(van), map[string]any{"hackatime_projects": []string{}}, nil)

	// The database holds the same rules, whatever code writes.
	ctx := context.Background()
	for _, c := range []struct {
		what, sql, rule string
		project         int64
	}{
		{"a maker's move of a project a reviewer moved", "update projects set hardware = true, journal_mode = 'crossroads' where id = $1", "projects_maker_kind_locked", kart},
		{"a maker's move of a shipped project", "update projects set hardware = true, category = null, journal_mode = 'crossroads' where id = $1", "projects_maker_kind_locked", van},
		{"a maker's move of software with Hackatime linked", "update projects set hardware = true, category = null, journal_mode = 'crossroads' where id = $1", "projects_maker_kind_locked", blinker},
		{"moving an approved project", "update projects set hardware = false, category = 'game', moved_by_reviewer_at = now() where id = $1", "projects_kind_fixed", racer},
		{"linking Hackatime to a hardware project", "insert into project_hackatime_projects (user_id, hackatime_project, project_id) select user_id, 'x', id from projects where id = $1", "project_hackatime_projects_software_only", racer},
		{"a journal entry on a JOURNAL.md project", "insert into journal_entries (project_id, title, body, seconds) values ($1, 'x', 'x', 60)", "journal_entries_on_platform_only", stand},
		{"a journal entry on a software project", "insert into journal_entries (project_id, title, body, seconds) values ($1, 'x', 'x', 60)", "journal_entries_on_platform_only", kart},
		{"changing a chosen journal mode", "update projects set journal_mode = 'journal_md' where id = $1", "projects_journal_mode_fixed", racer},
	} {
		if _, err := k.pool.Exec(ctx, c.sql, c.project); !db.IsViolation(err, c.rule) {
			t.Errorf("%s: got %v, want %s", c.what, err, c.rule)
		}
	}
}

// A reviewer moving a project keeps its journal, read-only on any kind but
// hardware with its journal on Crossroads; moving one to hardware keeps its
// Hackatime links, counting for nothing until it's software again, and its
// ship waiting for review moves with it, keeping the Hackatime hours it
// claimed.
func TestReviewersMoveProjects(t *testing.T) {
	k := newKinds(t)

	// Hardware to software: the journal stays, read-only, even for its maker.
	arm := k.newHardware(t, k.user, "pcb-arm", false)
	k.shipJournal(t, k.user, arm, 3600)
	k.mustMove(k.reviewer, arm, false)
	p := k.get(arm)
	if p.Hardware || len(p.Journal) != 1 || p.MovedByReviewerAt == nil {
		t.Fatalf("moved to software: %+v", p)
	}
	if got, want := k.notes(arm), []string{"A reviewer moved this project and this ship from hardware to software. Ship #1 is still reviewed on its time from your journal."}; !slices.Equal(got, want) {
		t.Errorf("what the maker was told:\n%q\nwant\n%q", got, want)
	}
	journal := "/api/projects/" + itoa(arm) + "/journal"
	k.refuses(t, k.user, http.StatusConflict, "POST", journal, entryBody("More", 600), "read-only")
	k.refuses(t, k.user, http.StatusConflict, "PATCH", journal+"/"+itoa(p.Journal[0].ID), entryBody("Changed", 600), "read-only")
	k.refuses(t, k.user, http.StatusConflict, "DELETE", journal+"/"+itoa(p.Journal[0].ID), nil, "read-only")

	// Back to hardware, it returns to the journal mode it chose.
	k.mustMove(k.reviewer, arm, true)
	if p := k.get(arm); !p.Hardware || p.JournalMd {
		t.Fatalf("moved back to hardware: %+v", p)
	}
	if notes := k.notes(arm); notes[len(notes)-1] != "A reviewer moved this project and this ship from software to hardware. Ship #1 is still reviewed on its time from your journal." {
		t.Errorf("what moving it back told the maker: %q", notes[len(notes)-1])
	}

	// With no ship in review, only the project moves.
	leg := k.newHardware(t, k.user, "pcb-leg", false)
	k.shipJournal(t, k.user, leg, 5400)
	k.review(t, leg, "rejected")
	k.mustMove(k.reviewer, leg, false)
	if notes := k.notes(leg); !slices.Contains(notes, "A reviewer moved this project from hardware to software. Time from your journal doesn't count on a software project, so it can't be shipped.") {
		t.Errorf("what moving it to software told the maker: %q", notes)
	}
	k.mustMove(k.reviewer, leg, true)
	if notes := k.notes(leg); notes[len(notes)-1] != "A reviewer moved this project from software to hardware. Your journal counts again." {
		t.Errorf("what moving it back told the maker: %q", notes[len(notes)-1])
	}
	pad := k.newHardware(t, k.user, "journal-pad", true)
	k.ship(t, k.user, pad)
	k.review(t, pad, "rejected")
	k.mustMove(k.reviewer, pad, false)
	k.mustMove(k.reviewer, pad, true)
	if notes := k.notes(pad); notes[len(notes)-1] != "A reviewer moved this project from software to hardware. Your JOURNAL.md counts again." {
		t.Errorf("what moving it back told the maker: %q", notes[len(notes)-1])
	}

	// Software to hardware: the ship waiting for review moves with the hours
	// it claimed. Its Hackatime projects stay linked, but while it's hardware
	// it shows no Hackatime time, and no other project can link them.
	kart, _ := k.shipHackatime("kart", 3600)
	k.mustMove(k.reviewer, kart, true)
	if p := k.get(kart); !p.Hardware || p.JournalMd || len(p.HackatimeProjects) != 0 || p.HackatimeSeconds != nil || p.UnsubmittedSeconds != nil {
		t.Fatalf("moved to hardware: %+v", p)
	}
	if status := k.call(t, k.user, "POST", "/api/projects", projectNamed("other", "kart"), nil); status != http.StatusConflict {
		t.Errorf("linking its Hackatime project to another project: %d", status)
	}

	// Back to software, its links count again: the hours since its ship.
	k.hackatime.set("U1", "kart", 5400)
	k.mustMove(k.reviewer, kart, false)
	if p := k.get(kart); p.Hardware || !slices.Equal(p.HackatimeProjects, []string{"kart"}) ||
		p.HackatimeSeconds == nil || *p.HackatimeSeconds != 5400 || p.UnsubmittedSeconds == nil || *p.UnsubmittedSeconds != 1800 {
		t.Errorf("moved back to software: %+v", p)
	}
	if notes := k.notes(kart); notes[len(notes)-1] != "A reviewer moved this project and this ship from hardware to software. Ship #1 is still reviewed on its time from Hackatime (kart)." {
		t.Errorf("what moving it back told the maker: %q", notes[len(notes)-1])
	}
}

// Once a project's been shipped, only a reviewer moves it, even if the ship was
// returned and its Hackatime projects are unlinked.
func TestShippedProjectsStayTheirKind(t *testing.T) {
	k := newKinds(t)
	check := func(id int64, hardware bool, why string) {
		t.Helper()
		k.review(t, id, "rejected")
		k.refused(k.user, id, hardware, why)
		k.mustCall(t, k.user, http.StatusOK, "PATCH", "/api/projects/"+itoa(id), map[string]any{"hackatime_projects": []string{}}, nil)
		k.refused(k.user, id, hardware, why)
		if p := k.get(id); p.KindLocked != why {
			t.Errorf("kind_locked once shipped: %q, want %q", p.KindLocked, why)
		}
		k.mustMove(k.reviewer, id, hardware)
	}
	kart, _ := k.shipHackatime("kart", 3600)
	check(kart, true, "It's been shipped, so only a reviewer can move it to hardware.")

	k.hackatime.set("U1", "lamp", 3600)
	body := projectNamed("lamp")
	body["hardware"], body["journal_mode"], body["hackatime_projects"] = true, "hackatime", []string{"lamp"}
	delete(body, "category")
	lamp := k.createProject(t, k.user, body).ID
	k.ship(t, k.user, lamp)
	check(lamp, false, "It's been shipped, so only a reviewer can move it to software.")
}

// A ship a reviewer moved with its project and then rejected: its maker is
// told, once, that its time can't be shipped now, and where to write it up
// unless the project can't be shipped again. It only goes back in review as
// the kind its project is now.
func TestMovedShipsRejected(t *testing.T) {
	k := newKinds(t)
	kart, kartShip := k.shipHackatime("kart", 3600)
	buggy, buggyShip := k.shipHackatime("buggy", 7200)
	arm := k.newHardware(t, k.user, "pcb-arm", false)
	armShip := k.shipJournal(t, k.user, arm, 3600)
	for _, c := range []struct {
		project, ship int64
		hardware      bool
		reject        map[string]any
		want          string
	}{
		// Its maker hasn't picked how it tracks its time since the move.
		{kart, kartShip, true, map[string]any{"action": "reject", "feedback": "Show the board."},
			"Ship #1 was rejected. Its 1h from Hackatime (kart) can only be shipped again if you pick Lapse / Hackatime for this project on the project page. Otherwise, write that work up in your journal or JOURNAL.md."},
		// Hard-rejected, nothing can be shipped, so there's nowhere to write it up.
		{buggy, buggyShip, true, map[string]any{"action": "reject", "feedback": "Copied.", "block_resubmit": true, "internal_notes": "Copied."},
			"Ship #1 was rejected, so its 2h from Hackatime (buggy) can't be shipped now."},
		{arm, armShip, false, map[string]any{"action": "reject", "feedback": "No code."},
			"Ship #1 was rejected, and its 1h from your journal can't be shipped now that this is a software project."},
	} {
		k.mustMove(k.reviewer, c.project, c.hardware)
		if status, _ := k.decide(t, k.reviewer, c.ship, c.reject); status != http.StatusOK {
			t.Fatalf("rejecting ship %d: %d", c.ship, status)
		}
		if notes := k.notes(c.project); notes[len(notes)-1] != c.want {
			t.Errorf("what the maker was told:\n%q\nwant\n%q", notes[len(notes)-1], c.want)
		}
	}

	hq := k.newStageReviewer(t, "UHQ", true, true, true)
	k.refuses(t, hq, http.StatusConflict, "POST", "/api/review/submissions/"+itoa(kartShip)+"/reopen", map[string]any{"reason": "Oops."}, "until its maker picks how the project tracks its time")

	// Its maker unlinked it and made it hardware, once it was rejected, when
	// makers still could.
	sled, sledShip := k.shipHackatime("sled", 3600)
	k.decide(t, k.reviewer, sledShip, map[string]any{"action": "reject", "feedback": "No code."})
	k.mustCall(t, k.user, http.StatusOK, "PATCH", "/api/projects/"+itoa(sled), map[string]any{"hackatime_projects": []string{}}, nil)
	if _, err := k.pool.Exec(context.Background(), "begin; set local session_replication_role = replica; update projects set hardware = true, category = null, journal_mode = 'crossroads' where id = "+itoa(sled)+"; commit"); err != nil {
		t.Fatal(err)
	}
	k.refuses(t, hq, http.StatusConflict, "POST", "/api/review/submissions/"+itoa(sledShip)+"/reopen", map[string]any{"reason": "Oops."}, "The project's maker changed how it tracks its time since")
	// The database refuses too, whatever code writes.
	if _, err := k.pool.Exec(context.Background(), "update submissions set status = 'pending' where id = $1", sledShip); !db.IsViolation(err, "submissions_match_kind") {
		t.Errorf("reopening a ship of another kind: got %v, want submissions_match_kind", err)
	}
}

// A moved ship's hard reject that nobody checks takes effect by itself: its
// maker is told the same, as from the reviewer who made it (or Robert), and
// reviewers that it was automatic.
func TestMovedShipUpheldAutomatically(t *testing.T) {
	k := newKinds(t)
	ctx := context.Background()
	k.setReviewSettings(t, map[string]any{"auto_uphold_hard_rejects": true})
	reviewer := k.newStageReviewer(t, "UREV", true, false, false)
	for _, robert := range []bool{false, true} {
		name := map[bool]string{false: "kart", true: "sled"}[robert]
		id, ship := k.shipHackatime(name, 3600)
		k.mustMove(k.reviewer, id, true)
		if status, result := k.decide(t, reviewer, ship, scriptReject); status != http.StatusOK || result.Submission.Status != "reject_check" {
			t.Fatalf("hard reject: %d %+v", status, result)
		}
		if robert {
			if _, err := k.pool.Exec(ctx, "update ship_events set robert = true, actor_id = null where submission_id = $1 and kind = 'rejection'", ship); err != nil {
				t.Fatal(err)
			}
		}
		if err := k.api.AutoUpholdHardRejects(ctx, time.Now().Add(49*time.Hour)); err != nil {
			t.Fatal(err)
		}
		if notes := k.notes(id); notes[len(notes)-1] != "Ship #1 was rejected, so its 1h from Hackatime ("+name+") can't be shipped now." {
			t.Errorf("what the maker was told: %q", notes)
		}
		var actor *int64
		var internal string
		if err := k.pool.QueryRow(ctx, "select actor_id, coalesce(internal, '') from ship_events where submission_id = $1 and kind = 'note' order by id desc limit 1", ship).Scan(&actor, &internal); err != nil {
			t.Fatal(err)
		}
		if internal != "This hard reject was confirmed automatically: nobody checked it within two days." {
			t.Errorf("reviewers see %q", internal)
		}
		if robert != (actor == nil) || !robert && *actor != reviewer.ID {
			t.Errorf("robert %v: from %v, want the reviewer who made it", robert, actor)
		}
	}
}

// Lapse / Hackatime: a hardware project whose time comes from its linked
// Hackatime projects, like software's. Its ships claim Hackatime time and
// are reviewed in the hardware queue. A software project a reviewer moves to
// hardware before it ever chose how to track its time waits for its maker to
// pick: until then its links count for nothing and it can't be shipped or
// journaled.
func TestLapseHackatime(t *testing.T) {
	k := newKinds(t)
	ctx := context.Background()
	path := func(id int64) string { return "/api/projects/" + itoa(id) }

	// Made as Lapse / Hackatime, it links Hackatime projects and ships their
	// time, which the activity poller tracks.
	k.hackatime.set("U1", "lamp", 2*3600)
	body := projectNamed("lamp", "lamp")
	body["hardware"], body["journal_mode"] = true, "hackatime"
	delete(body, "category")
	lamp := k.createProject(t, k.user, body).ID
	if p := k.get(lamp); !p.Hardware || p.JournalMd || deref(p.JournalMode) != "hackatime" || !slices.Equal(p.HackatimeProjects, []string{"lamp"}) ||
		p.UnsubmittedSeconds == nil || *p.UnsubmittedSeconds != 2*3600 {
		t.Fatalf("a Lapse / Hackatime project: %+v", p)
	}
	tracked, err := k.queries.ListTrackedProjects(ctx)
	if err != nil || !slices.ContainsFunc(tracked, func(r db.ListTrackedProjectsRow) bool { return r.ID == lamp }) {
		t.Errorf("the activity poller's projects: %+v (%v), want %d", tracked, err, lamp)
	}
	k.refuses(t, k.user, http.StatusConflict, "POST", path(lamp)+"/journal", entryBody("Soldered", 600), "Lapse / Hackatime")
	s := k.ship(t, k.user, lamp)
	if s.Journal || s.NewSeconds != 2*3600 || !slices.Equal(s.HackatimeProjects, []string{"lamp"}) {
		t.Errorf("its ship: %+v", s)
	}
	var queue struct {
		Items []struct {
			ID       int64 `json:"id"`
			Hardware bool  `json:"hardware"`
			Journal  bool  `json:"journal"`
		} `json:"items"`
	}
	k.mustCall(t, k.reviewer, http.StatusOK, "GET", "/api/review/queue?stage=hardware", nil, &queue)
	if !slices.ContainsFunc(queue.Items, func(q struct {
		ID       int64 `json:"id"`
		Hardware bool  `json:"hardware"`
		Journal  bool  `json:"journal"`
	}) bool {
		return q.ID == s.ID && q.Hardware && !q.Journal
	}) {
		t.Errorf("the hardware queue: %+v, want Hackatime ship %d", queue.Items, s.ID)
	}
	k.review(t, lamp, "approved")
	k.refuses(t, k.user, http.StatusConflict, "PATCH", path(lamp), map[string]any{"journal_mode": "crossroads"}, "since you've linked a Hackatime project")

	// A hardware project from before journals waits for its maker to pick,
	// once: Lapse / Hackatime counts its unclaimed time as before, for good.
	old, _ := k.shipHackatime("stand", 3600)
	k.review(t, old, "rejected")
	if _, err := k.pool.Exec(ctx, "begin; set local session_replication_role = replica; update projects set hardware = true, category = null, journals_live_at = now() where id = "+itoa(old)+"; commit"); err != nil {
		t.Fatal(err)
	}
	if p := k.get(old); p.JournalMode != nil || len(p.HackatimeProjects) != 0 {
		t.Fatalf("from before journals: %+v", p)
	}
	k.refuses(t, k.user, http.StatusConflict, "POST", path(old)+"/submissions", nil, "Pick how this project tracks its time first")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(old), map[string]any{"journal_mode": "hackatime"}, nil)
	if p := k.get(old); p.UnsubmittedSeconds == nil || *p.UnsubmittedSeconds != 3600 {
		t.Errorf("picking Lapse / Hackatime: %+v", p)
	}
	k.refuses(t, k.user, http.StatusConflict, "PATCH", path(old), map[string]any{"journal_mode": "journal_md"}, "since you've linked a Hackatime project")

	// Moved by a reviewer before it ever chose: nothing's promised about its
	// links, and until its maker picks, it can't be shipped or journaled, and
	// its links count for nothing.
	kart, _ := k.shipHackatime("kart", 3600)
	k.mustMove(k.reviewer, kart, true)
	if p := k.get(kart); !p.Hardware || p.JournalMode != nil || len(p.HackatimeProjects) != 0 || p.UnsubmittedSeconds != nil {
		t.Fatalf("moved before choosing: %+v", p)
	}
	if got, want := k.notes(kart), []string{"A reviewer moved this project and this ship from software to hardware. Ship #1 is still reviewed on its time from Hackatime (kart)."}; !slices.Equal(got, want) {
		t.Errorf("what the maker was told:\n%q\nwant\n%q", got, want)
	}
	k.review(t, kart, "rejected")
	k.refuses(t, k.user, http.StatusConflict, "POST", path(kart)+"/submissions", map[string]any{}, "Pick how this project tracks its time first.")
	k.refuses(t, k.user, http.StatusConflict, "POST", path(kart)+"/journal", entryBody("Wired it", 600), "Pick how this project tracks its time first.")
	k.refuses(t, k.user, http.StatusUnprocessableEntity, "PATCH", path(kart), map[string]any{"hackatime_projects": []string{"kart"}}, "Hackatime projects can only be linked in Lapse / Hackatime mode")
	// Changing anything else doesn't pick for them.
	if k.mustCall(t, k.user, http.StatusOK, "PATCH", path(kart), map[string]any{"name": "kart 2"}, nil); k.get(kart).JournalMode != nil {
		t.Errorf("renaming it picked how it tracks its time: %+v", k.get(kart))
	}

	// Picking Lapse / Hackatime counts them again.
	k.hackatime.set("U1", "kart", 5400)
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(kart), map[string]any{"journal_mode": "hackatime"}, nil)
	if p := k.get(kart); deref(p.JournalMode) != "hackatime" || !slices.Equal(p.HackatimeProjects, []string{"kart"}) || p.UnsubmittedSeconds == nil || *p.UnsubmittedSeconds != 5400 {
		t.Errorf("after picking Lapse / Hackatime: %+v", p)
	}
	if s := k.ship(t, k.user, kart); s.Journal || s.NewSeconds != 5400 {
		t.Errorf("its ship after picking Lapse / Hackatime: %+v", s)
	}
	if notes := k.notes(kart); notes[len(notes)-1] != "You picked Lapse / Hackatime, so kart counts again: its 1.5h that no ship claims can be shipped." {
		t.Errorf("what picking told the maker: %q", notes[len(notes)-1])
	}

	// Picking another way locks them to it.
	buggy, _ := k.shipHackatime("buggy", 3600)
	k.mustMove(k.reviewer, buggy, true)
	k.review(t, buggy, "rejected")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(buggy), map[string]any{"journal_mode": "crossroads"}, nil)
	if p := k.get(buggy); deref(p.JournalMode) != "crossroads" || len(p.HackatimeProjects) != 0 || p.UnsubmittedSeconds == nil || *p.UnsubmittedSeconds != 0 {
		t.Errorf("after picking a journal: %+v", p)
	}
	if notes := k.notes(buggy); notes[len(notes)-1] != "You picked your journal on Crossroads. buggy's 1h that no ship claims won't count on this hardware project. "+
		"Write that work up in your journal instead. buggy stays locked to this project, so no other project can use it." {
		t.Errorf("what picking told the maker: %q", notes[len(notes)-1])
	}
	k.refuses(t, k.user, http.StatusConflict, "POST", "/api/projects", projectNamed("other", "buggy"), "buggy is locked to another of your projects.")
	k.refuses(t, k.user, http.StatusConflict, "POST", "/api/projects", projectNamed("other", "lamp"), "lamp already counts toward another of your projects.")
	k.mustCall(t, k.user, http.StatusCreated, "POST", path(buggy)+"/journal", entryBody("Wired it", 600), nil)
	k.refuses(t, k.user, http.StatusConflict, "PATCH", path(buggy), map[string]any{"journal_mode": "hackatime"}, "since you've written a journal entry")
	k.shipJournal(t, k.user, buggy, 600)

	// Picking JOURNAL.md, none of its Hackatime time counts.
	trike, _ := k.shipHackatime("trike", 7*3600)
	k.mustMove(k.reviewer, trike, true)
	k.review(t, trike, "rejected")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(trike), map[string]any{"journal_mode": "journal_md"}, nil)
	if p := k.get(trike); !p.JournalMd || p.UnsubmittedSeconds != nil || len(p.HackatimeProjects) != 0 {
		t.Errorf("a moved project that picked JOURNAL.md: %+v", p)
	}

	// One that chose before returns to its mode, which locks its links.
	loom := k.newHardware(t, k.user, "loom", false)
	k.hackatime.set("U1", "loom", 3600)
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(loom), map[string]any{"hardware": false, "category": "game", "hackatime_projects": []string{"loom"}}, nil)
	k.ship(t, k.user, loom)
	k.mustMove(k.reviewer, loom, true)
	if got, want := k.notes(loom), []string{"A reviewer moved this project and this ship from software to hardware. Ship #1 is still reviewed on its time from Hackatime (loom)."}; !slices.Equal(got, want) {
		t.Errorf("what the maker was told:\n%q\nwant\n%q", got, want)
	}

	// The database holds the same rules, whatever code writes.
	cart, _ := k.shipHackatime("cart", 3600)
	k.mustMove(k.reviewer, cart, true)
	for _, c := range []struct {
		what, sql, rule string
		project         int64
	}{
		{"linking Hackatime before its maker picks", "insert into project_hackatime_projects (user_id, hackatime_project, project_id) select user_id, 'x', id from projects where id = $1", "project_hackatime_projects_software_only", cart},
		{"a ship before its maker picks", "insert into submissions (project_id, status, hackatime_projects, hackatime_seconds, new_seconds) values ($1, 'rejected', '{}', 0, 0)", "submissions_match_kind", cart},
		{"a journal ship of a Lapse / Hackatime project", "insert into submissions (project_id, status, hackatime_projects, hackatime_seconds, new_seconds, journal) values ($1, 'rejected', '{}', 0, 0, true)", "submissions_match_kind", lamp},
		{"a journal entry on a Lapse / Hackatime project", "insert into journal_entries (project_id, title, body, seconds) values ($1, 'x', 'x', 60)", "journal_entries_on_platform_only", lamp},
		{"changing Lapse / Hackatime", "update projects set journal_mode = 'crossroads' where id = $1", "projects_journal_mode_fixed", lamp},
		{"hardware with no mode that no reviewer moved", "insert into projects (user_id, name, hardware) select user_id, 'x', true from projects where id = $1", "projects_hardware_has_journal_mode", lamp},
	} {
		if _, err := k.pool.Exec(ctx, c.sql, c.project); !db.IsViolation(err, c.rule) {
			t.Errorf("%s: got %v, want %s", c.what, err, c.rule)
		}
	}
	if _, err := k.pool.Exec(ctx, "insert into project_hackatime_projects (user_id, hackatime_project, project_id) select user_id, 'lamp-fw', id from projects where id = $1", lamp); err != nil {
		t.Errorf("linking Hackatime to a Lapse / Hackatime project: %v", err)
	}
}

// A hardware project's maker can switch how it tracks its time until the
// project's committed to it: a journal entry, a linked Hackatime project or a
// JOURNAL.md ship. Old hardware projects stay in JOURNAL.md mode (above). A
// project a reviewer moved behaves like a new one once its maker picks.
func TestSwitchingJournalModes(t *testing.T) {
	k := newKinds(t)
	ctx := context.Background()
	path := func(id int64) string { return "/api/projects/" + itoa(id) }
	switchTo := func(id int64, mode string) {
		t.Helper()
		k.mustCall(t, k.user, http.StatusOK, "PATCH", path(id), map[string]any{"journal_mode": mode}, nil)
		if p := k.get(id); deref(p.JournalMode) != mode || p.JournalModeFixed != "" {
			t.Errorf("after switching to %s: %+v", mode, p)
		}
	}
	fixed := func(id int64, to, why string) {
		t.Helper()
		k.refuses(t, k.user, http.StatusConflict, "PATCH", path(id), map[string]any{"journal_mode": to}, "since "+why)
		if p := k.get(id); p.JournalModeFixed != why {
			t.Errorf("journal_mode_fixed: %q, want %q", p.JournalModeFixed, why)
		}
	}

	// Nothing written, linked or shipped: any way to any other.
	board := k.newHardware(t, k.user, "journal-board", false)
	switchTo(board, "hackatime")
	switchTo(board, "journal_md")
	switchTo(board, "crossroads")

	// A journal entry commits it to its journal on Crossroads.
	k.mustCall(t, k.user, http.StatusCreated, "POST", path(board)+"/journal", entryBody("Routed it", 600), nil)
	fixed(board, "hackatime", "you've written a journal entry")

	// A linked Hackatime project commits it to Lapse / Hackatime.
	k.hackatime.set("U1", "lamp", 3600)
	body := projectNamed("lamp")
	body["hardware"], body["journal_mode"] = true, "hackatime"
	delete(body, "category")
	lamp := k.createProject(t, k.user, body).ID
	switchTo(lamp, "crossroads")
	switchTo(lamp, "hackatime")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(lamp), map[string]any{"hackatime_projects": []string{"lamp"}}, nil)
	fixed(lamp, "journal_md", "you've linked a Hackatime project")

	// A JOURNAL.md ship commits it to JOURNAL.md mode, even once rejected.
	pcb := k.newHardware(t, k.user, "journal-board", true)
	k.ship(t, k.user, pcb)
	k.review(t, pcb, "rejected")
	fixed(pcb, "crossroads", "you've shipped it")

	// Moved by a reviewer and picked: switching to Lapse / Hackatime counts
	// its links again, and says so.
	kart, _ := k.shipHackatime("kart", 3600)
	k.mustMove(k.reviewer, kart, true)
	k.review(t, kart, "rejected")
	switchTo(kart, "crossroads")
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(kart), map[string]any{"journal_mode": "hackatime"}, nil)
	if p := k.get(kart); !slices.Equal(p.HackatimeProjects, []string{"kart"}) || p.JournalModeFixed != "you've linked a Hackatime project" {
		t.Errorf("after switching a moved project to Lapse / Hackatime: %+v", p)
	}
	if notes := k.notes(kart); notes[len(notes)-1] != "You picked Lapse / Hackatime, so kart counts again: its 1h that no ship claims can be shipped." {
		t.Errorf("what switching told the maker: %q", notes[len(notes)-1])
	}

	// Committed is for good: deleting the entries or unlinking the Hackatime
	// projects that committed it doesn't free it, or the same time could be
	// counted again from another place.
	unlink := func(id int64) {
		t.Helper()
		k.mustCall(t, k.user, http.StatusOK, "PATCH", path(id), map[string]any{"hackatime_projects": []string{}}, nil)
	}
	for _, id := range []int64{lamp, kart} {
		unlink(id)
		fixed(id, "crossroads", "you've linked a Hackatime project")
	}
	// Its maker moved it to hardware with Lapse / Hackatime, linked and
	// unlinked; nor does going through software free it.
	fan := k.createProject(t, k.user, projectNamed("fan")).ID
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(fan), map[string]any{"hardware": true, "journal_mode": "hackatime"}, nil)
	k.hackatime.set("U1", "fan", 3600)
	k.mustCall(t, k.user, http.StatusOK, "PATCH", path(fan), map[string]any{"hackatime_projects": []string{"fan"}}, nil)
	unlink(fan)
	fixed(fan, "crossroads", "you've linked a Hackatime project")
	k.mustMove(k.user, fan, false)
	k.refuses(t, k.user, http.StatusConflict, "PATCH", path(fan), map[string]any{"hardware": true, "journal_mode": "crossroads"}, "since you've linked a Hackatime project")
	// A journal on Crossroads deletes its only entry.
	desk := k.newHardware(t, k.user, "desk", false)
	var entry journalEntry
	k.mustCall(t, k.user, http.StatusCreated, "POST", path(desk)+"/journal", entryBody("Sanded it", 600), &entry)
	k.mustCall(t, k.user, http.StatusNoContent, "DELETE", path(desk)+"/journal/"+itoa(entry.ID), nil, nil)
	fixed(desk, "hackatime", "you've written a journal entry")

	// The database holds the same rule, whatever code writes.
	free := k.newHardware(t, k.user, "free", false)
	if _, err := k.pool.Exec(ctx, "update projects set journal_mode = 'journal_md' where id = $1", free); err != nil {
		t.Errorf("switching a project that isn't committed: %v", err)
	}
	for _, c := range []struct {
		what, sql string
		project   int64
	}{
		{"switching from a journal with entries", "update projects set journal_mode = 'hackatime' where id = $1", board},
		{"switching from JOURNAL.md after a ship", "update projects set journal_mode = 'crossroads' where id = $1", pcb},
		{"switching back to none", "update projects set journal_mode = null where id = $1", free},
		{"switching once its entries are deleted", "update projects set journal_mode = 'hackatime' where id = $1", desk},
		{"switching once its Hackatime projects are unlinked", "update projects set journal_mode = 'crossroads' where id = $1", lamp},
		{"unfixing it", "update projects set journal_mode_fixed_at = null where id = $1", desk},
	} {
		if _, err := k.pool.Exec(ctx, c.sql, c.project); !db.IsViolation(err, "projects_journal_mode_fixed") {
			t.Errorf("%s: got %v, want projects_journal_mode_fixed", c.what, err)
		}
	}
}
