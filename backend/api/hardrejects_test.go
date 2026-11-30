package api_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
)

// upholdHardReject has checker (HQ or an admin) uphold the hard reject
// waiting on a ship.
func (e *env) upholdHardReject(t *testing.T, checker *db.User, submissionID int64) {
	t.Helper()
	e.mustCall(t, checker, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(submissionID)+"/hard-reject-check",
		map[string]any{"verdict": "uphold"}, nil)
}

type waitingHardReject struct {
	SubmissionID int64   `json:"submission_id"`
	ReviewerName string  `json:"reviewer_name"`
	Stage        string  `json:"stage"`
	Feedback     *string `json:"feedback"`
	Reason       *string `json:"reason"`
	Held         bool    `json:"held"`
}

func (e *env) waitingHardRejects(t *testing.T, checker *db.User) []waitingHardReject {
	t.Helper()
	var out []waitingHardReject
	e.mustCall(t, checker, http.StatusOK, "GET", "/api/review/hard-rejects", nil, &out)
	return out
}

// What the owner sees of a project's ships: status, feedback, messages.
type ownerShip struct {
	Status          string  `json:"status"`
	ApprovedSeconds *int    `json:"approved_seconds"`
	Feedback        *string `json:"feedback"`
	Messages        []struct {
		Kind    string `json:"kind"`
		Message string `json:"message"`
	} `json:"messages"`
}

func (e *env) ownerView(t *testing.T, user *db.User, projectID int64) (blocked bool, ships []ownerShip) {
	t.Helper()
	var p struct {
		ResubmitBlocked bool        `json:"resubmit_blocked"`
		Submissions     []ownerShip `json:"submissions"`
	}
	e.mustCall(t, user, http.StatusOK, "GET", "/api/projects/"+itoa(projectID), nil, &p)
	return p.ResubmitBlocked, p.Submissions
}

var scriptReject = map[string]any{"action": "reject", "feedback": "This time was made by a script.", "internal_notes": "Heartbeats every second.",
	"block_resubmit": true}

// A reviewer's hard reject waits for HQ or an admin, and its owner hears
// nothing until then. Upheld, it takes effect.
func TestHardRejectWaitsForItsCheck(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	fraud := e.newStageReviewer(t, "UFRAUD", true, true, false)
	hq := e.newStageReviewer(t, "UHQ", true, true, true)
	user, id := e.shipFor(t, "U1", 3)
	projectID := e.projectOf(t, id)

	if status, result := e.decide(t, reviewer, id, map[string]any{"action": "reject", "feedback": "Script.", "internal_notes": "Script.", "block_resubmit": true}); status != http.StatusOK || result.Submission.Status != "reject_check" {
		t.Fatalf("hard reject: %d %+v", status, result)
	}

	// The owner sees it still waiting for review, as it was, with no
	// feedback and no DM.
	blocked, ships := e.ownerView(t, user, projectID)
	if blocked || ships[0].Status != "pending" || ships[0].Feedback != nil || len(ships[0].Messages) != 0 {
		t.Errorf("the owner sees %v %+v", blocked, ships[0])
	}
	if dms := e.projectDMs(t, projectID); len(dms) != 0 {
		t.Errorf("DMs before the check: %v", dmKinds(dms))
	}
	if status, _, _ := e.submit(t, user, projectID); status != http.StatusConflict {
		t.Errorf("shipping again while it's checked: %d, want 409", status)
	}

	// Nobody can decide it, and only HQ and admins can see the queue or check it.
	if status, _ := e.decide(t, hq, id, map[string]any{"action": "approve"}); status != http.StatusConflict {
		t.Errorf("deciding a ship waiting for its check: %d, want 409", status)
	}
	for _, who := range []*db.User{reviewer, fraud} {
		if status := e.call(t, who, "GET", "/api/review/hard-rejects", nil, nil); status != http.StatusForbidden {
			t.Errorf("%s listing the check queue: %d, want 403", deref(who.SlackID), status)
		}
		if status := e.call(t, who, "POST", "/api/review/submissions/"+itoa(id)+"/hard-reject-check", map[string]any{"verdict": "uphold"}, nil); status != http.StatusForbidden {
			t.Errorf("%s checking: %d, want 403", deref(who.SlackID), status)
		}
	}
	waiting := e.waitingHardRejects(t, hq)
	if len(waiting) != 1 || waiting[0].SubmissionID != id || !waiting[0].Held || waiting[0].Stage != "review" || deref(waiting[0].Reason) != "Script." {
		t.Fatalf("waiting: %+v", waiting)
	}
	if status := e.call(t, hq, "POST", "/api/review/submissions/"+itoa(id)+"/hard-reject-check", map[string]any{"verdict": "maybe"}, nil); status != http.StatusUnprocessableEntity {
		t.Errorf("a made-up verdict: %d, want 422", status)
	}

	e.upholdHardReject(t, hq, id)
	blocked, ships = e.ownerView(t, user, projectID)
	if !blocked || ships[0].Status != "rejected" || deref(ships[0].Feedback) != "Script." || len(ships[0].Messages) != 1 {
		t.Errorf("after upholding, the owner sees %v %+v", blocked, ships[0])
	}
	if got := dmKinds(e.projectDMs(t, projectID)); !slices.Equal(got, []string{"rejected"}) {
		t.Errorf("DMs: %v", got)
	}
	if len(e.waitingHardRejects(t, hq)) != 0 {
		t.Error("still waiting after it was checked")
	}
	if status := e.call(t, hq, "POST", "/api/review/submissions/"+itoa(id)+"/hard-reject-check", map[string]any{"verdict": "uphold"}, nil); status != http.StatusConflict {
		t.Errorf("checking it twice: %d, want 409", status)
	}
}

// Softened, it goes out as a soft reject: they can ship it again.
func TestSofteningAHardReject(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	admin := e.newAdmin(t)
	user, id := e.shipFor(t, "U1", 3)
	projectID := e.projectOf(t, id)
	e.decide(t, reviewer, id, scriptReject)
	e.mustCall(t, admin, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(id)+"/hard-reject-check", map[string]any{"verdict": "soften"}, nil)

	blocked, ships := e.ownerView(t, user, projectID)
	if blocked || ships[0].Status != "rejected" || deref(ships[0].Feedback) != "This time was made by a script." {
		t.Errorf("after softening, the owner sees %v %+v", blocked, ships[0])
	}
	dms := e.projectDMs(t, projectID)
	if len(dms) != 1 || dms[0].Kind != db.ProjectDmKindRejected || !strings.Contains(dms[0].Text, "ship it again") {
		t.Errorf("DMs: %+v", dms)
	}
	if status, _, _ := e.submit(t, user, projectID); status != http.StatusCreated {
		t.Errorf("shipping again after a softened hard reject: %d", status)
	}
}

// Requeued, the ship goes back for a fresh review, and its owner never
// hears of the rejection.
func TestRequeueingAHardReject(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	hq := e.newStageReviewer(t, "UHQ", true, true, true)
	user, id := e.shipFor(t, "U1", 3)
	projectID := e.projectOf(t, id)
	e.decide(t, reviewer, id, scriptReject)
	check := "/api/review/submissions/" + itoa(id) + "/hard-reject-check"
	if status := e.call(t, hq, "POST", check, map[string]any{"verdict": "requeue"}, nil); status != http.StatusUnprocessableEntity {
		t.Errorf("requeueing without a note: %d, want 422", status)
	}
	e.mustCall(t, hq, http.StatusNoContent, "POST", check, map[string]any{"verdict": "requeue", "note": "Looks real to me: check the commits."}, nil)

	if d := e.detail(t, hq, id); d.Submission.Status != "pending" {
		t.Errorf("after requeueing: %+v", d.Submission)
	}
	blocked, ships := e.ownerView(t, user, projectID)
	if blocked || ships[0].Status != "pending" || ships[0].Feedback != nil || len(ships[0].Messages) != 0 {
		t.Errorf("after requeueing, the owner sees %v %+v", blocked, ships[0])
	}
	if dms := e.projectDMs(t, projectID); len(dms) != 0 {
		t.Errorf("DMs: %v", dmKinds(dms))
	}
	// Someone else can review it now.
	e.approveAllTheWay(t, hq, id)
}

// HQ's and admins' own hard rejects need no check.
func TestHQHardRejectsTakeEffectAtOnce(t *testing.T) {
	e := newEnv(t)
	hq := e.newStageReviewer(t, "UHQ", true, true, true)
	user, id := e.shipFor(t, "U1", 3)
	projectID := e.projectOf(t, id)
	if status, result := e.decide(t, hq, id, scriptReject); status != http.StatusOK || result.Submission.Status != "rejected" {
		t.Fatalf("HQ's hard reject: %d %+v", status, result)
	}
	if blocked, _ := e.ownerView(t, user, projectID); !blocked {
		t.Error("HQ's hard reject didn't block the project")
	}
	if len(e.waitingHardRejects(t, hq)) != 0 {
		t.Error("HQ's hard reject is waiting for a check")
	}
	var verdict string
	if err := e.pool.QueryRow(context.Background(), "select verdict from hard_reject_checks where submission_id = $1", id).Scan(&verdict); err != nil || verdict != "upheld" {
		t.Errorf("its check: %q %v", verdict, err)
	}
}

// A hard reject from before checks existed already took effect: softening it
// lets the project back in, and letting the project back in any other way
// counts as softening it.
func TestCheckingAnOldHardReject(t *testing.T) {
	e := newEnv(t)
	hq := e.newStageReviewer(t, "UHQ", true, true, true)
	user, id := e.shipFor(t, "U1", 3)
	projectID := e.projectOf(t, id)
	e.decide(t, hq, id, scriptReject)
	// As migration 46 leaves one nobody had checked.
	if _, err := e.pool.Exec(context.Background(), "update hard_reject_checks set verdict = null, checked_by = null, checked_at = null where submission_id = $1", id); err != nil {
		t.Fatal(err)
	}
	waiting := e.waitingHardRejects(t, hq)
	if len(waiting) != 1 || waiting[0].Held {
		t.Fatalf("waiting: %+v", waiting)
	}
	e.mustCall(t, hq, http.StatusNoContent, "POST", "/api/review/submissions/"+itoa(id)+"/hard-reject-check", map[string]any{"verdict": "soften"}, nil)
	if blocked, ships := e.ownerView(t, user, projectID); blocked || ships[0].Status != "rejected" {
		t.Errorf("after softening an old hard reject: %v %+v", blocked, ships)
	}
	if got := dmKinds(e.projectDMs(t, projectID)); !slices.Equal(got, []string{"rejected", "resubmit_allowed"}) {
		t.Errorf("DMs: %v", got)
	}
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

// Held at the fraud check, a ship keeps the hours it showed at the final
// check: nothing in what its owner sees changes until it's checked.
func TestHardRejectAtTheFraudCheckLooksUnchanged(t *testing.T) {
	e := newEnv(t)
	e.setReviewSettings(t, map[string]any{"fraud_check_everything": true})
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	fraud := e.newStageReviewer(t, "UFRAUD", false, true, false)
	user, id := e.shipFor(t, "U1", 3)
	projectID := e.projectOf(t, id)
	if status, result := e.decide(t, reviewer, id, map[string]any{"action": "approve"}); status != http.StatusOK || result.Submission.Status != "fraud_check" {
		t.Fatalf("approving: %d %+v", status, result)
	}
	_, before := e.ownerView(t, user, projectID)
	if status, result := e.decide(t, fraud, id, scriptReject); status != http.StatusOK || result.Submission.Status != "reject_check" {
		t.Fatalf("hard reject: %d %+v", status, result)
	}
	_, after := e.ownerView(t, user, projectID)
	if after[0].Status != "final_check" || after[0].Status != before[0].Status || deref(after[0].ApprovedSeconds) == 0 ||
		deref(after[0].ApprovedSeconds) != deref(before[0].ApprovedSeconds) || len(after[0].Messages) != len(before[0].Messages) {
		t.Errorf("before %+v, after %+v", before[0], after[0])
	}
}
