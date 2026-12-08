package api_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

type profile struct {
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	SlackID         *string `json:"slack_id"`
	ApprovedSeconds int     `json:"approved_seconds"`
	Mine            bool    `json:"mine"`
	Projects        []struct {
		ID              int64  `json:"id"`
		Name            string `json:"name"`
		Status          string `json:"status"`
		ApprovedSeconds int    `json:"approved_seconds"`
		Stamps          []any  `json:"stamps"`
	} `json:"projects"`
}

type personCard struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Projects        int    `json:"projects"`
	ApprovedSeconds int    `json:"approved_seconds"`
}

func (e *env) setName(t *testing.T, id int64, name string, customized bool) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), "update users set name = $2, name_customized = $3 where id = $1", id, name, customized); err != nil {
		t.Fatal(err)
	}
}

func TestProfiles(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	viewer := e.newUser(t, "UVIEWER")

	// Ada has an approved project, one rejected, one in review and one not
	// shipped; and one hard-rejected, which nobody sees.
	ada, approved := e.shipFor(t, "UADA", 3)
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
	statuses := map[string]string{}
	for _, pr := range p.Projects {
		statuses[pr.Name] = pr.Status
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
	viewer := e.newAdmin(t)
	ada, ship := e.shipFor(t, "UADA", 3)
	e.setName(t, ada.ID, "Ada Lovelace", false)
	e.approveAllTheWay(t, reviewer, ship)
	grace, _ := e.shipFor(t, "UGRACE", 1)
	e.setName(t, grace.ID, "Grace_100% Hopper", true)
	e.newUser(t, "UNOPROJECTS") // nothing to show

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

	// Hidden from everyone else for now: they get to a profile by its link.
	if status := e.call(t, e.newUser(t, "UCURIOUS"), "GET", "/api/people", nil, nil); status != http.StatusForbidden {
		t.Errorf("a participant listing everyone: %d, want 403", status)
	}
}
