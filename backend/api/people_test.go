package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

type profile struct {
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	SlackID         *string `json:"slack_id"`
	ApprovedSeconds int     `json:"approved_seconds"`
	TicketsEarned   int     `json:"tickets_earned"`
	Mine            bool    `json:"mine"`
	Collection      []any   `json:"collection"`
	Projects        []struct {
		ID              int64  `json:"id"`
		Name            string `json:"name"`
		Status          string `json:"status"`
		ApprovedSeconds int    `json:"approved_seconds"`
		Stamps          []any  `json:"stamps"`
		Ships           []struct {
			Number          int    `json:"number"`
			Status          string `json:"status"`
			ApprovedSeconds *int   `json:"approved_seconds"`
		} `json:"ships"`
	} `json:"projects"`
}

type personCard struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	Projects        int       `json:"projects"`
	ApprovedSeconds int       `json:"approved_seconds"`
	Stamps          int       `json:"stamps"`
	Tickets         int       `json:"tickets"`
	Stars           int       `json:"stars"`
	JoinedAt        time.Time `json:"joined_at"`
}

func (e *env) setName(t *testing.T, id int64, name string, customized bool) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), "update users set name = $2, name_customized = $3 where id = $1", id, name, customized); err != nil {
		t.Fatal(err)
	}
}

// goPublic makes users' profiles public, the way they would after being
// told profiles are public (POST /me/profile-public). Until then nobody else
// sees them or their projects.
func (e *env) goPublic(t *testing.T, users ...*db.User) {
	t.Helper()
	for _, u := range users {
		e.mustCall(t, u, http.StatusOK, "POST", "/api/me/profile-public", map[string]any{}, nil)
	}
}

func TestProfiles(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	viewer := e.newUser(t, "UVIEWER")

	// Ada has an approved project, one rejected, one in review and one not
	// shipped; and one hard-rejected, which nobody sees.
	ada, approved := e.shipFor(t, "UADA", 3)
	e.goPublic(t, ada)
	e.setName(t, ada.ID, "Ada Lovelace", false)
	e.approveAllTheWay(t, reviewer, approved)

	rejected := e.createProject(t, ada, projectNamed("rejected-one", "ht-rej"))
	rejectedShip := e.submitHours(t, ada, "UADA", rejected, "ht-rej", 3600)
	if status, result := e.decide(t, reviewer, rejectedShip, map[string]any{"action": "reject", "feedback": "The demo is broken."}); status != http.StatusOK {
		t.Fatalf("rejecting: %d %q", status, result.Error)
	}
	inReview := e.createProject(t, ada, projectNamed("waiting-one", "ht-wait"))
	e.submitHours(t, ada, "UADA", inReview, "ht-wait", 3600)
	e.createProject(t, ada, projectNamed("draft-one", "ht-draft"))
	blocked := e.createProject(t, ada, projectNamed("blocked-one", "ht-blocked"))
	if _, err := e.pool.Exec(context.Background(), "update projects set resubmit_blocked_at = now() where id = $1", blocked.ID); err != nil {
		t.Fatal(err)
	}

	var p profile
	e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people/"+itoa(ada.ID), nil, &p)
	if p.Name != "Ada" {
		t.Errorf("name %q, want just Ada: other people don't see a last name", p.Name)
	}
	if p.Mine || p.ApprovedSeconds != 3*3600 || p.SlackID == nil || *p.SlackID != "UADA" {
		t.Errorf("profile %+v", p)
	}
	if p.TicketsEarned <= 0 || p.Collection == nil {
		t.Errorf("tickets earned %d, collection %v", p.TicketsEarned, p.Collection)
	}
	statuses := map[string]string{}
	ships := map[string]string{}
	for _, pr := range p.Projects {
		statuses[pr.Name] = pr.Status
		for _, sh := range pr.Ships {
			ships[pr.Name] += sh.Status
			if sh.Number != 1 || (sh.Status == "approved") != (sh.ApprovedSeconds != nil) {
				t.Errorf("%s's ship %+v", pr.Name, sh)
			}
		}
		if pr.Stamps == nil {
			t.Errorf("%s has no stamps list", pr.Name)
		}
	}
	want := map[string]string{"p-UADA": "approved", "rejected-one": "building", "waiting-one": "in_review", "draft-one": "building"}
	if len(statuses) != len(want) {
		t.Errorf("projects shown: %v, want %v", statuses, want)
	}
	for name, status := range want {
		if statuses[name] != status {
			t.Errorf("%s is %q, want %q", name, statuses[name], status)
		}
	}

	// Only approved ships and one in review: not the rejected one.
	if want := map[string]string{"p-UADA": "approved", "waiting-one": "in_review"}; len(ships) != len(want) || ships["p-UADA"] != want["p-UADA"] || ships["waiting-one"] != want["waiting-one"] {
		t.Errorf("ships shown %v, want %v", ships, want)
	}

	// Their own, a name they chose in full.
	e.setName(t, ada.ID, "Countess of Lovelace", true)
	e.mustCall(t, ada, http.StatusOK, "GET", "/api/people/"+itoa(ada.ID), nil, &p)
	if !p.Mine || p.Name != "Countess of Lovelace" {
		t.Errorf("their own profile: mine %v, name %q", p.Mine, p.Name)
	}

	if status := e.call(t, viewer, "GET", "/api/people/999999", nil, nil); status != http.StatusNotFound {
		t.Errorf("nobody's profile: %d, want 404", status)
	}
	if status := e.call(t, nil, "GET", "/api/people/"+itoa(ada.ID), nil, nil); status != http.StatusUnauthorized {
		t.Errorf("signed out: %d, want 401", status)
	}
}

func TestFindingPeople(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	viewer := e.newUser(t, "UCURIOUS") // anyone signed in, not just admins
	ada, ship := e.shipFor(t, "UADA", 3)
	e.setName(t, ada.ID, "Ada Lovelace", false)
	e.approveAllTheWay(t, reviewer, ship)
	grace, _ := e.shipFor(t, "UGRACE", 1)
	e.setName(t, grace.ID, "Grace_100% Hopper", true)
	e.goPublic(t, viewer, ada, grace, e.newUser(t, "UNOPROJECTS")) // that one has nothing to show

	find := func(q string) []personCard {
		t.Helper()
		var out []personCard
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people?q="+url.QueryEscape(q), nil, &out)
		return out
	}
	everyone := find("")
	if len(everyone) != 2 || everyone[0].ID != ada.ID || everyone[0].ApprovedSeconds != 3*3600 || everyone[0].Projects != 1 {
		t.Fatalf("everyone: %+v, want Ada then Grace", everyone)
	}
	if got := find("ada"); len(got) != 1 || got[0].Name != "Ada" {
		t.Errorf("searching ada: %+v", got)
	}
	// Not by the last name profiles don't show.
	if got := find("Lovelace"); len(got) != 0 {
		t.Errorf("found %+v by a last name", got)
	}
	// What's typed is searched for as it is.
	if got := find("_100%"); len(got) != 1 || !strings.HasPrefix(got[0].Name, "Grace") {
		t.Errorf("searching _100%%: %+v", got)
	}
	if got := find("%"); len(got) != 1 {
		t.Errorf("searching %%: %+v, want only Grace", got)
	}

	// Sorted other ways: Grace joined last and has two stamps, Ada none; Ada's
	// approved ship earned her tickets, Grace's in review hasn't yet.
	admin := e.newAdmin(t)
	var olive int64
	if err := e.pool.QueryRow(context.Background(), "insert into special_stamp_types (name, description, image_url, rarity, effect) values ('Olive', '', '/x.webp', 'common', 'none') returning id").Scan(&olive); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.pool.Exec(context.Background(), "insert into special_stamps (user_id, special_stamp_type_id, granted_by) values ($1, $2, $3)", grace.ID, olive, admin.ID); err != nil {
			t.Fatal(err)
		}
	}
	sorted := func(sort string) []personCard {
		t.Helper()
		var out []personCard
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people?sort="+sort, nil, &out)
		if len(out) != 2 {
			t.Fatalf("sorted by %s: %+v", sort, out)
		}
		return out
	}
	if got := sorted("stamps"); got[0].ID != grace.ID || got[0].Stamps != 2 || got[1].Stamps != 0 {
		t.Errorf("by stamps: %+v, want Grace (2) first", got)
	}
	if got := sorted("tickets"); got[0].ID != ada.ID || got[0].Tickets <= 0 || got[1].Tickets != 0 {
		t.Errorf("by tickets: %+v, want Ada first", got)
	}
	if got := sorted("joined"); got[0].ID != grace.ID || !got[0].JoinedAt.After(got[1].JoinedAt) {
		t.Errorf("by date joined: %+v, want Grace, the newest, first", got)
	}
	if got := sorted("hours"); got[0].ID != ada.ID {
		t.Errorf("by hours: %+v, want Ada first", got)
	}
	if status := e.call(t, viewer, "GET", "/api/people?sort=height", nil, nil); status != http.StatusBadRequest {
		t.Errorf("an unknown sort: %d, want 400", status)
	}
}

func TestRandomPerson(t *testing.T) {
	e := newEnv(t)
	viewer := e.newUser(t, "UVIEWER")
	e.createProject(t, viewer, projectNamed("mine", "ht-mine"))
	ada := e.newUser(t, "UADA")
	e.createProject(t, ada, projectNamed("adas", "ht-ada"))
	bob := e.newUser(t, "UBOB") // no projects: nothing to see
	carol := e.newUser(t, "UCAROL")
	blocked := e.createProject(t, carol, projectNamed("blocked", "ht-carol"))
	if _, err := e.pool.Exec(context.Background(), "update projects set resubmit_blocked_at = now() where id = $1", blocked.ID); err != nil {
		t.Fatal(err)
	}
	e.goPublic(t, viewer, ada, bob, carol)

	// On Ada's profile, there's nobody else: not the viewer, nor Bob or Carol.
	e.mustCall(t, viewer, http.StatusNotFound, "GET", "/api/people/random?not="+itoa(ada.ID), nil, nil)
	e.mustCall(t, viewer, http.StatusBadRequest, "GET", "/api/people/random?not=ada", nil, nil)

	dave := e.newUser(t, "UDAVE")
	e.createProject(t, dave, projectNamed("daves", "ht-dave"))
	e.goPublic(t, dave)
	for range 5 {
		var got struct{ ID int64 }
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people/random?not="+itoa(ada.ID), nil, &got)
		if got.ID != dave.ID {
			t.Fatalf("random person %d, want Dave (%d)", got.ID, dave.ID)
		}
	}
	// Without not, Ada or Dave, never the viewer.
	for range 10 {
		var got struct{ ID int64 }
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people/random", nil, &got)
		if got.ID != ada.ID && got.ID != dave.ID {
			t.Fatalf("random person %d, want Ada or Dave", got.ID)
		}
	}
}

type projectTile struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Status          string `json:"status"`
	ApprovedSeconds int    `json:"approved_seconds"`
	Ships           int    `json:"ships"`
	Stamps          []any  `json:"stamps"`
	Owner           struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	} `json:"owner"`
}

func TestEveryonesProjects(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	viewer := e.newUser(t, "UCURIOUS")
	ada, ship := e.shipFor(t, "UADA", 3)
	e.setName(t, ada.ID, "Ada Lovelace", false)
	e.approveAllTheWay(t, reviewer, ship)
	grace, _ := e.shipFor(t, "UGRACE", 1) // in review
	sketch := e.createProject(t, grace, projectNamed("sketch", "ht-sketch"))
	carol := e.newUser(t, "UCAROL")
	blocked := e.createProject(t, carol, projectNamed("blocked", "ht-carol"))
	ctx := context.Background()
	if _, err := e.pool.Exec(ctx, "update projects set resubmit_blocked_at = now() where id = $1", blocked.ID); err != nil {
		t.Fatal(err)
	}
	e.goPublic(t, viewer, ada, grace, carol)
	// Two stamps stuck on Grace's sketch.
	admin := e.newAdmin(t)
	var olive int64
	if err := e.pool.QueryRow(ctx, "insert into special_stamp_types (name, description, image_url, rarity, effect) values ('Olive', '', '/x.webp', 'common', 'none') returning id").Scan(&olive); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := e.pool.Exec(ctx, "insert into special_stamps (user_id, special_stamp_type_id, granted_by, project_id, pos_x, pos_y, placed_at) values ($1, $2, $3, $4, 0.5, 0.5, now())", grace.ID, olive, admin.ID, sketch.ID); err != nil {
			t.Fatal(err)
		}
	}

	list := func(query string) []projectTile {
		t.Helper()
		var out []projectTile
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people/projects"+query, nil, &out)
		return out
	}
	names := func(tiles []projectTile) string {
		var n []string
		for _, p := range tiles {
			n = append(n, p.Name)
		}
		return strings.Join(n, ",")
	}

	// The most approved hours first; not the hard-rejected one.
	all := list("")
	if got := names(all); got != "p-UADA,sketch,p-UGRACE" && got != "p-UADA,p-UGRACE,sketch" {
		t.Fatalf("everyone's projects: %s", got)
	}
	adas := all[0]
	if adas.Status != "approved" || adas.ApprovedSeconds != 3*3600 || adas.Ships != 1 || adas.Owner.ID != ada.ID || adas.Owner.Name != "Ada" {
		t.Errorf("Ada's project: %+v", adas)
	}
	for _, p := range all {
		switch p.Name {
		case "p-UGRACE":
			if p.Status != "in_review" || p.Ships != 1 || p.ApprovedSeconds != 0 {
				t.Errorf("Grace's shipped project: %+v", p)
			}
		case "sketch":
			if p.Status != "building" || p.Ships != 0 || len(p.Stamps) != 2 {
				t.Errorf("Grace's sketch: %+v", p)
			}
		}
	}

	if got := names(list("?sort=stamps")); !strings.HasPrefix(got, "sketch,") {
		t.Errorf("by stamps: %s, want the sketch first", got)
	}
	if got := names(list("?sort=newest")); !strings.HasPrefix(got, "sketch,") {
		t.Errorf("newest: %s, want the sketch first", got)
	}
	// Grace's ship went in after Ada's; the sketch was never shipped.
	if got := names(list("?sort=shipped")); got != "p-UGRACE,p-UADA,sketch" {
		t.Errorf("recently shipped: %s", got)
	}
	if got := names(list("?q=sket")); got != "sketch" {
		t.Errorf("searching sket: %s", got)
	}
	if status := e.call(t, viewer, "GET", "/api/people/projects?sort=height", nil, nil); status != http.StatusBadRequest {
		t.Errorf("an unknown sort: %d, want 400", status)
	}
}

func TestProfilesArePrivateUntilPublic(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	admin := e.newAdmin(t)
	viewer := e.newUser(t, "UVIEWER")
	ada, ship := e.shipFor(t, "UADA", 3)
	e.approveAllTheWay(t, reviewer, ship)
	adas := "/api/people/" + itoa(ada.ID)

	type me struct {
		ProfilePublic *bool `json:"profile_public"`
	}
	publicNow := func() bool {
		t.Helper()
		var m me
		// The session loads them afresh each request; so does this.
		e.mustCall(t, e.reload(t, ada), http.StatusOK, "GET", "/api/me", nil, &m)
		if m.ProfilePublic == nil {
			t.Fatal("/api/me has no profile_public")
		}
		return *m.ProfilePublic
	}
	// Whether Ada is on each list other people see.
	listed := func() map[string]bool {
		t.Helper()
		on := map[string]bool{}
		var people []personCard
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people", nil, &people)
		for _, p := range people {
			if p.ID == ada.ID {
				on["people"] = true
			}
		}
		var projects []projectTile
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people/projects", nil, &projects)
		for _, p := range projects {
			if p.Owner.ID == ada.ID {
				on["projects"] = true
			}
		}
		var random struct{ ID int64 }
		status := e.call(t, viewer, "GET", "/api/people/random", nil, &random)
		if status == http.StatusOK && random.ID == ada.ID {
			on["random"] = true
		}
		var train []featuredProject
		e.mustCall(t, viewer, http.StatusOK, "GET", "/api/featured-projects", nil, &train)
		for _, p := range train {
			if p.Owner.ID == ada.ID {
				on["featured"] = true
			}
		}
		return on
	}

	// Private to start with: on no list, and nobody else can see or report it.
	if publicNow() {
		t.Error("profile_public is true before going public")
	}
	if on := listed(); len(on) != 0 {
		t.Errorf("a private profile is listed: %v", on)
	}
	// Nobody else to pick, either.
	e.mustCall(t, viewer, http.StatusNotFound, "GET", "/api/people/random", nil, nil)
	e.mustCall(t, viewer, http.StatusNotFound, "GET", adas, nil, nil)
	e.mustCall(t, viewer, http.StatusNotFound, "POST", adas+"/report", map[string]string{"reason": "Rude words"}, nil)
	var reports int
	e.pool.QueryRow(context.Background(), "select count(*) from profile_reports where user_id = $1", ada.ID).Scan(&reports)
	if reports != 0 {
		t.Errorf("%d reports of a private profile, want 0", reports)
	}
	// Except them, and admins.
	var p profile
	e.mustCall(t, ada, http.StatusOK, "GET", adas, nil, &p)
	if !p.Mine || len(p.Projects) != 1 {
		t.Errorf("their own private profile: %+v", p)
	}
	e.mustCall(t, admin, http.StatusOK, "GET", adas, nil, nil)

	// Going public: the answer is /me, now public.
	var after me
	e.mustCall(t, ada, http.StatusOK, "POST", "/api/me/profile-public", map[string]any{}, &after)
	if after.ProfilePublic == nil || !*after.ProfilePublic {
		t.Errorf("going public answered profile_public %v, want true", after.ProfilePublic)
	}
	if !publicNow() {
		t.Error("profile_public is false after going public")
	}
	var first time.Time
	e.pool.QueryRow(context.Background(), "select profile_public_at from users where id = $1", ada.ID).Scan(&first)

	on := listed()
	for _, list := range []string{"people", "projects", "random", "featured"} {
		if !on[list] {
			t.Errorf("public now, but not on %s: %v", list, on)
		}
	}
	var seen profile
	e.mustCall(t, viewer, http.StatusOK, "GET", adas, nil, &seen)
	if seen.ID != ada.ID || seen.Mine {
		t.Errorf("their public profile, to someone else: %+v", seen)
	}
	e.mustCall(t, viewer, http.StatusOK, "POST", adas+"/report", map[string]string{"reason": "Rude words"}, nil)

	// Going public again is fine and keeps when they first did.
	e.mustCall(t, ada, http.StatusOK, "POST", "/api/me/profile-public", map[string]any{}, nil)
	var again time.Time
	e.pool.QueryRow(context.Background(), "select profile_public_at from users where id = $1", ada.ID).Scan(&again)
	if first.IsZero() || !again.Equal(first) {
		t.Errorf("profile_public_at %v after going public again, want %v", again, first)
	}
	if !publicNow() {
		t.Error("profile_public is false after going public twice")
	}
}
