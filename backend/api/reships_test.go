package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
)

func (e *env) recount(t *testing.T, user *db.User, projectID, submissionID int64) (int, submission, apiError) {
	t.Helper()
	var raw json.RawMessage
	status := e.call(t, user, "POST", "/api/projects/"+itoa(projectID)+"/submissions/"+itoa(submissionID)+"/recount", nil, &raw)
	var s submission
	var problem apiError
	json.Unmarshal(raw, &s)
	json.Unmarshal(raw, &problem)
	return status, s, problem
}

func TestReshipSaysWhatChanged(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	reviewer := e.newReviewer(t)
	e.hackatime.set("U1", "racer", 3*3600)
	p := e.createProject(t, user, completeProject("racer"))

	_, first, _ := e.submit(t, user, p.ID)
	if first.Changes != nil {
		t.Errorf("a first ship kept changes %q; only re-ships have them", *first.Changes)
	}
	var queue queueResponse
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/queue", nil, &queue)
	if len(queue.Items) != 1 || queue.Items[0].Reship {
		t.Fatalf("queue %+v, want one ship that isn't a re-ship", queue.Items)
	}
	e.review(t, p.ID, "approved")
	e.hackatime.set("U1", "racer", 5*3600)

	path := "/api/projects/" + itoa(p.ID) + "/submissions"
	for _, body := range []map[string]any{nil, {"changes": "   "}, {"changes": strings.Repeat("x", 501)}} {
		var problem apiError
		if status := e.call(t, user, "POST", path, body, &problem); status != http.StatusUnprocessableEntity {
			t.Errorf("re-shipping with %v: got %d, want 422", body, status)
		}
		if problem.Error == "" {
			t.Errorf("re-shipping with %v: no error message", body)
		}
	}

	var second submission
	e.mustCall(t, user, http.StatusCreated, "POST", path, map[string]any{"changes": " Added a level editor. "}, &second)
	if second.Changes == nil || *second.Changes != "Added a level editor." || second.NewSeconds != 2*3600 {
		t.Errorf("re-ship %+v, want the trimmed changes and the 2 new hours", second)
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/queue", nil, &queue)
	if len(queue.Items) != 1 || !queue.Items[0].Reship || queue.Items[0].Changes == nil || *queue.Items[0].Changes != "Added a level editor." {
		t.Errorf("queue %+v, want the re-ship tagged, with what changed", queue.Items)
	}
}

func TestRecountAddsTimeAndKeepsItsPlace(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	reviewer := e.newReviewer(t)
	e.hackatime.set("U1", "racer", 3*3600)
	e.hackatime.set("U2", "other", 1*3600)
	p := e.createProject(t, user, completeProject("racer"))
	_, ship, _ := e.submit(t, user, p.ID)
	// Someone else ships after them.
	other := e.newUser(t, "U2")
	op := e.createProject(t, other, completeProject("other"))
	e.submit(t, other, op.ID)

	if status, _, problem := e.recount(t, user, p.ID, ship.ID); status != http.StatusUnprocessableEntity || !strings.Contains(problem.Error, "no new") {
		t.Errorf("recounting with nothing new: got %d %q, want 422", status, problem.Error)
	}
	if status, _, _ := e.recount(t, other, p.ID, ship.ID); status != http.StatusNotFound {
		t.Errorf("recounting someone else's ship: got %d, want 404", status)
	}

	e.hackatime.set("U1", "racer", 5*3600)
	status, updated, problem := e.recount(t, user, p.ID, ship.ID)
	if status != http.StatusOK {
		t.Fatalf("recounting: got %d %q", status, problem.Error)
	}
	if updated.ID != ship.ID || updated.NewSeconds != 5*3600 || updated.Status != "pending" {
		t.Errorf("recounted ship %+v, want the same pending ship with 5 hours", updated)
	}
	if !updated.SubmittedAt.Equal(ship.SubmittedAt) || updated.CountedAt.Before(ship.CountedAt) {
		t.Errorf("shipped at %v and counted at %v, want shipped at %v as before and counted later", updated.SubmittedAt, updated.CountedAt, ship.SubmittedAt)
	}
	var detail project
	e.call(t, user, "GET", "/api/projects/"+itoa(p.ID), nil, &detail)
	if detail.UnsubmittedSeconds == nil || *detail.UnsubmittedSeconds != 0 {
		t.Errorf("unsubmitted time is %v after recounting, want 0", detail.UnsubmittedSeconds)
	}
	var queue queueResponse
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/queue", nil, &queue)
	if len(queue.Items) != 2 || queue.Items[0].ID != ship.ID {
		t.Errorf("queue %+v, want the recounted ship still first", queue.Items)
	}
	var seconds *int32
	if err := e.pool.QueryRow(context.Background(),
		"select seconds from ship_events where submission_id = $1 and kind = 'time_updated' and actor_id = $2", ship.ID, user.ID).Scan(&seconds); err != nil {
		t.Fatalf("finding the time_updated event: %v", err)
	}
	if seconds == nil || *seconds != 5*3600 {
		t.Errorf("time_updated event has %v seconds, want 5 hours", seconds)
	}

	// Not while a reviewer has it.
	e.hackatime.set("U1", "racer", 6*3600)
	e.mustCall(t, reviewer, http.StatusOK, "POST", "/api/review/submissions/"+itoa(ship.ID)+"/claim", nil, nil)
	if status, _, problem := e.recount(t, user, p.ID, ship.ID); status != http.StatusConflict || !strings.Contains(problem.Error, "reviewer") {
		t.Errorf("recounting while claimed: got %d %q, want 409", status, problem.Error)
	}
	e.mustCall(t, reviewer, http.StatusNoContent, "DELETE", "/api/review/submissions/"+itoa(ship.ID)+"/claim", nil, nil)
	if status, updated, _ := e.recount(t, user, p.ID, ship.ID); status != http.StatusOK || updated.NewSeconds != 6*3600 {
		t.Errorf("recounting once let go: got %d %+v, want 6 hours", status, updated)
	}

	// Not once it's been reviewed.
	e.review(t, p.ID, "approved")
	e.hackatime.set("U1", "racer", 7*3600)
	if status, _, _ := e.recount(t, user, p.ID, ship.ID); status != http.StatusConflict {
		t.Errorf("recounting an approved ship: got %d, want 409", status)
	}
}

// A hard reject waiting for its check looks like it's still waiting for
// review to its owner, and recounting it mustn't say otherwise.
func TestRecountDoesNotGiveAwayAHardRejectCheck(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	user, id := e.shipFor(t, "U1", 3)
	if status, result := e.decide(t, reviewer, id, scriptReject); status != http.StatusOK || result.Submission.Status != "reject_check" {
		t.Fatalf("hard reject: %d %+v", status, result)
	}
	e.hackatime.set("U1", "ht-U1", 5*3600)
	status, _, problem := e.recount(t, user, e.projectOf(t, id), id)
	if status != http.StatusConflict || !strings.Contains(problem.Error, "reviewer is looking") {
		t.Errorf("recounting during a hard reject check: got %d %q, want the same 409 as a claimed ship", status, problem.Error)
	}
}

// Recounting takes its own time out before counting again, but not anyone
// else's: time another project already claimed stays claimed.
func TestRecountCannotTakeTimeAnotherProjectClaimed(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	e.hackatime.set("U1", "client", 2*3600)
	e.hackatime.set("U1", "server", 2*3600)
	// An hour counted toward both, so 3 hours in all.
	e.hackatime.overlaps = []fakeOverlap{{"U1", "client", "server", 3600}}
	client := e.createProject(t, user, completeProject("client"))
	server := e.createProject(t, user, completeProject("server"))

	_, a, _ := e.submit(t, user, client.ID)
	_, b, _ := e.submit(t, user, server.ID)
	if a.NewSeconds != 2*3600 || b.NewSeconds != 3600 {
		t.Fatalf("ships claim %d and %d seconds, want 2 hours and 1", a.NewSeconds, b.NewSeconds)
	}
	if status, _, _ := e.recount(t, user, server.ID, b.ID); status != http.StatusUnprocessableEntity {
		t.Errorf("recounting the server ship: got %d, want 422: the shared hour is the client's", status)
	}

	e.hackatime.set("U1", "server", 4*3600)
	status, updated, problem := e.recount(t, user, server.ID, b.ID)
	if status != http.StatusOK || updated.NewSeconds != 3*3600 {
		t.Errorf("recounting after 2 new server hours: got %d %+v %q, want 3 hours", status, updated, problem.Error)
	}
}

// A reviewer who opened a ship before its maker added time can't approve or
// cut hours they never saw.
func TestDecisionOnAnOldClaimIsRefused(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user, id := e.shipFor(t, "U1", 3)
	e.hackatime.set("U1", "ht-U1", 5*3600)
	if status, _, problem := e.recount(t, user, e.projectOf(t, id), id); status != http.StatusOK {
		t.Fatalf("recounting: got %d %q", status, problem.Error)
	}

	saw := map[string]any{"action": "approve", "new_seconds": 3 * 3600, "approved_seconds": 2 * 3600,
		"deflation_reason": "An hour of it was setup.", "technical_features": "A parser."}
	if status, _ := e.decide(t, reviewer, id, saw); status != http.StatusConflict {
		t.Errorf("deciding on the old claim: got %d, want 409", status)
	}
	saw["new_seconds"] = 5 * 3600
	if status, result := e.decide(t, reviewer, id, saw); status != http.StatusOK || result.Submission.ApprovedSeconds == nil || *result.Submission.ApprovedSeconds != 2*3600 {
		t.Errorf("deciding on the new claim: got %d %+v, want 2 hours approved", status, result)
	}
}

// A first ship and a ship after an approval need an hour of new time; shipping
// again after a soft reject doesn't.
func TestShipsNeedAnHour(t *testing.T) {
	e := newEnv(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))
	path := "/api/projects/" + itoa(p.ID) + "/submissions"
	var detail struct {
		UnsubmittedSeconds *int `json:"unsubmitted_seconds"`
		MinShipSeconds     *int `json:"min_ship_seconds"`
	}
	minimum := func(want int) {
		t.Helper()
		e.mustCall(t, user, http.StatusOK, "GET", "/api/projects/"+itoa(p.ID), nil, &detail)
		if detail.MinShipSeconds == nil || *detail.MinShipSeconds != want {
			t.Errorf("min_ship_seconds is %v, want %d", detail.MinShipSeconds, want)
		}
	}

	// A first ship.
	e.hackatime.set("U1", "racer", 59*60)
	minimum(3600)
	status, _, problem := e.submit(t, user, p.ID)
	if status != http.StatusUnprocessableEntity || !strings.Contains(problem.Error, "at least 1h") || !strings.Contains(problem.Error, "59m") {
		t.Errorf("a first ship of 59 minutes: got %d %q, want 422 saying it needs 1h", status, problem.Error)
	}
	e.hackatime.set("U1", "racer", 3600)
	if status, _, problem := e.submit(t, user, p.ID); status != http.StatusCreated {
		t.Fatalf("a first ship of an hour: got %d %q", status, problem.Error)
	}

	// Soft rejected: shipping it again needs no hour, even with less time
	// than before (Hackatime can lose some).
	e.review(t, p.ID, "rejected")
	e.hackatime.set("U1", "racer", 30*60)
	minimum(0)
	if status, _, problem := e.submit(t, user, p.ID); status != http.StatusCreated {
		t.Fatalf("shipping 30 minutes again after a soft reject: got %d %q", status, problem.Error)
	}

	// Approved: an update ship needs an hour more.
	e.review(t, p.ID, "approved")
	e.hackatime.set("U1", "racer", 30*60+45*60)
	minimum(3600)
	if status := e.call(t, user, "POST", path, map[string]any{"changes": "More levels."}, &problem); status != http.StatusUnprocessableEntity || !strings.Contains(problem.Error, "45m") {
		t.Errorf("an update ship of 45 minutes: got %d %q, want 422", status, problem.Error)
	}
	e.hackatime.set("U1", "racer", 30*60+3600)
	if status := e.call(t, user, "POST", path, map[string]any{"changes": "More levels."}, nil); status != http.StatusCreated {
		t.Errorf("an update ship of an hour: got %d, want 201", status)
	}
}
