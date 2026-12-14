package api_test

import (
	"net/http"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
)

func TestStarringProfiles(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	ada, ship := e.shipFor(t, "UADA", 3)
	e.approveAllTheWay(t, reviewer, ship)
	grace, _ := e.shipFor(t, "UGRACE", 1)
	viewer := e.newUser(t, "UVIEWER")
	other := e.newUser(t, "UOTHER")
	hidden := e.newUser(t, "UHIDDEN") // never goes public
	e.goPublic(t, ada, grace, viewer, other)

	type stars struct {
		Stars   int64 `json:"stars"`
		Starred bool  `json:"starred"`
	}
	star := func(who *db.User, id int64, on bool, want int) stars {
		t.Helper()
		var out stars
		e.mustCall(t, who, want, "PUT", "/api/people/"+itoa(id)+"/star", map[string]bool{"starred": on}, &out)
		return out
	}
	profile := func(who *db.User, id int64) stars {
		t.Helper()
		var out stars
		e.mustCall(t, who, http.StatusOK, "GET", "/api/people/"+itoa(id), nil, &out)
		return out
	}

	if got := profile(viewer, grace.ID); got != (stars{0, false}) {
		t.Errorf("before any stars: %+v", got)
	}
	if got := star(viewer, grace.ID, true, http.StatusOK); got != (stars{1, true}) {
		t.Errorf("after starring: %+v", got)
	}
	// Starring again doesn't count twice.
	if got := star(viewer, grace.ID, true, http.StatusOK); got != (stars{1, true}) {
		t.Errorf("after starring twice: %+v", got)
	}
	star(other, grace.ID, true, http.StatusOK)
	if got := profile(viewer, grace.ID); got != (stars{2, true}) {
		t.Errorf("the viewer sees %+v, want 2 and their own", got)
	}
	if got := profile(grace, grace.ID); got != (stars{2, false}) {
		t.Errorf("Grace sees %+v on her own", got)
	}

	// The list counts them, and sorts by them: Grace first, though Ada has
	// more hours.
	var people []personCard
	e.mustCall(t, viewer, http.StatusOK, "GET", "/api/people?sort=stars", nil, &people)
	if len(people) != 2 || people[0].ID != grace.ID || people[0].Stars != 2 || people[1].Stars != 0 {
		t.Errorf("by stars: %+v, want Grace (2) first", people)
	}

	if got := star(viewer, grace.ID, false, http.StatusOK); got != (stars{1, false}) {
		t.Errorf("after taking it back: %+v", got)
	}
	// Taking back one they never gave does nothing.
	if got := star(viewer, ada.ID, false, http.StatusOK); got != (stars{0, false}) {
		t.Errorf("unstarring one never starred: %+v", got)
	}

	// Not their own, nor one that isn't public, nor nobody.
	star(grace, grace.ID, true, http.StatusUnprocessableEntity)
	star(viewer, hidden.ID, true, http.StatusNotFound)
	star(viewer, 999999, true, http.StatusNotFound)
	if got := profile(grace, grace.ID); got.Stars != 1 {
		t.Errorf("Grace has %d stars, want 1", got.Stars)
	}
}
