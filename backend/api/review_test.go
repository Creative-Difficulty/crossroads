package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
)

// newReviewer is a reviewer who can decide every stage, so their approvals
// are signed off straight away unless a check flags them.
func (e *env) newReviewer(t *testing.T) *db.User {
	t.Helper()
	return e.newStageReviewer(t, "UREVIEWER", true, true, true)
}

// newStageReviewer is a reviewer who can decide only some stages. review is
// first reviews of both kinds, software and hardware.
func (e *env) newStageReviewer(t *testing.T, slackID string, review, fraud, hq bool) *db.User {
	t.Helper()
	reviewer := e.newUser(t, slackID)
	if _, err := e.pool.Exec(context.Background(),
		"update users set role = 'reviewer', can_review = $2, can_hardware_review = $2, can_fraud_review = $3, can_hq_review = $4 where id = $1",
		reviewer.ID, review, fraud, hq); err != nil {
		t.Fatal(err)
	}
	reviewer.Role, reviewer.CanReview, reviewer.CanHardwareReview, reviewer.CanFraudReview, reviewer.CanHqReview = db.UserRoleReviewer, review, review, fraud, hq
	return reviewer
}

// queue is GET /api/review/queue?stage=…, decoded.
type queueResponse struct {
	Counts struct {
		Review, Fraud, HQ int
	} `json:"counts"`
	Items []struct {
		ID           int64    `json:"id"`
		ProjectID    int64    `json:"project_id"`
		Priority     bool     `json:"priority"`
		Reship       bool     `json:"reship"`
		Changes      *string  `json:"changes"`
		Status       string   `json:"status"`
		FraudReasons []string `json:"fraud_reasons"`
		Claim        *struct {
			UserID int64 `json:"user_id"`
		} `json:"claim"`
		SkippedByMe bool `json:"skipped_by_me"`
		Returned    *struct {
			To struct {
				ID int64 `json:"id"`
			} `json:"to"`
			By   string `json:"by"`
			From string `json:"from"`
			Note string `json:"note"`
			ToMe bool   `json:"to_me"`
		} `json:"returned"`
	} `json:"items"`
}

type decisionResult struct {
	Submission struct {
		Status          string  `json:"status"`
		ApprovedSeconds *int    `json:"approved_seconds"`
		ReviewerID      *int64  `json:"reviewer_id"`
		InternalNotes   *string `json:"internal_notes"`
	} `json:"submission"`
	StampsPaid      int `json:"stamps_paid"`
	StampsForfeited int `json:"stamps_forfeited"`
	BoxesGranted    []struct {
		MilestoneID *int64 `json:"milestone_id"`
		ProjectID   *int64 `json:"project_id"`
	} `json:"boxes_granted"`
	Error string `json:"error"`
}

func (e *env) decide(t *testing.T, reviewer *db.User, submissionID int64, body map[string]any) (int, decisionResult) {
	t.Helper()
	withReviewText(body)
	var result decisionResult
	status := e.call(t, reviewer, "POST", "/api/review/submissions/"+itoa(submissionID), body, &result)
	return status, result
}

// approveAllTheWay approves a ship at every stage it reaches, as a reviewer
// who can decide them all, until it's signed off.
func (e *env) approveAllTheWay(t *testing.T, reviewer *db.User, submissionID int64) {
	t.Helper()
	for range 3 {
		status, result := e.decide(t, reviewer, submissionID, map[string]any{"action": "approve"})
		if status != http.StatusOK {
			t.Fatalf("approving: got %d %q", status, result.Error)
		}
		if result.Submission.Status == "approved" {
			return
		}
	}
	t.Fatal("still not signed off after three approvals")
}

func (e *env) stamps(t *testing.T, user *db.User) int {
	t.Helper()
	var stamps int
	if err := e.pool.QueryRow(context.Background(), "select stamps from users where id = $1", user.ID).Scan(&stamps); err != nil {
		t.Fatal(err)
	}
	return stamps
}

// submitHours sets the project's Hackatime time to hours and submits it.
func (e *env) submitHours(t *testing.T, user *db.User, slackID string, p project, hackatimeProject string, seconds int) int64 {
	t.Helper()
	e.hackatime.set(slackID, hackatimeProject, seconds)
	status, s, problem := e.submit(t, user, p.ID)
	if status != http.StatusCreated {
		t.Fatalf("submitting: got %d %q", status, problem.Error)
	}
	return s.ID
}

func TestReviewNeedsAReviewer(t *testing.T) {
	e := newEnv(t)
	participant := e.newUser(t, "U1")
	if status := e.call(t, participant, "GET", "/api/review/queue", nil, nil); status != http.StatusForbidden {
		t.Errorf("participant on the review queue: got %d, want 403", status)
	}
	if status := e.call(t, e.newReviewer(t), "GET", "/api/review/queue", nil, nil); status != http.StatusOK {
		t.Errorf("reviewer on the review queue: got %d, want 200", status)
	}
}

// A link to someone's project takes a reviewer to its latest ship, whatever
// stage that's at.
func TestReviewersFindAProjectsLatestShip(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user, first := e.shipFor(t, "U1", 3)
	projectID := e.projectOf(t, first)
	path := "/api/review/projects/" + itoa(projectID)
	latest := func() int64 {
		t.Helper()
		var got struct {
			SubmissionID int64 `json:"submission_id"`
		}
		e.mustCall(t, reviewer, http.StatusOK, "GET", path, nil, &got)
		return got.SubmissionID
	}

	if got := latest(); got != first {
		t.Errorf("in review: got ship %d, want %d", got, first)
	}
	e.review(t, projectID, "rejected")
	if got := latest(); got != first {
		t.Errorf("rejected: got ship %d, want %d", got, first)
	}
	status, second, _ := e.submit(t, user, projectID)
	if status != http.StatusCreated {
		t.Fatalf("shipping again: got %d", status)
	}
	if got := latest(); got != second.ID {
		t.Errorf("shipped again: got ship %d, want the new one, %d", got, second.ID)
	}

	if status := e.call(t, user, "GET", path, nil, nil); status != http.StatusForbidden {
		t.Errorf("a participant: got %d, want 403", status)
	}
	draft := e.createProject(t, user, projectNamed("draft", "ht-draft"))
	var problem apiError
	if status := e.call(t, reviewer, "GET", "/api/review/projects/"+itoa(draft.ID), nil, &problem); status != http.StatusNotFound || !strings.Contains(problem.Error, "shipped") {
		t.Errorf("never shipped: got %d %q, want 404 saying so", status, problem.Error)
	}
	if status := e.call(t, reviewer, "GET", "/api/review/projects/999999", nil, nil); status != http.StatusNotFound {
		t.Errorf("no such project: got %d, want 404", status)
	}
}

func TestReviewQueueOrder(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	var ids []int64
	for _, slackID := range []string{"UA", "UB", "UC"} {
		user := e.newUser(t, slackID)
		p := e.createProject(t, user, completeProject("racer"))
		ids = append(ids, e.submitHours(t, user, slackID, p, "racer", 3600))
	}
	// The last one used a priority review stamp.
	ctx := context.Background()
	var stampType int64
	e.pool.QueryRow(ctx, `insert into special_stamp_types (name, rarity, effect) values ('Express', 'rare', 'priority_review') returning id`).Scan(&stampType)
	if _, err := e.pool.Exec(ctx, `insert into special_stamps (user_id, special_stamp_type_id, granted_by, submission_id)
		select projects.user_id, $1, $2, submissions.id from submissions join projects on projects.id = submissions.project_id
		where submissions.id = $3`, stampType, reviewer.ID, ids[2]); err != nil {
		t.Fatal(err)
	}

	var resp queueResponse
	e.call(t, reviewer, "GET", "/api/review/queue", nil, &resp)
	queue := resp.Items
	if len(queue) != 3 || queue[0].ID != ids[2] || !queue[0].Priority || queue[1].ID != ids[0] || queue[2].ID != ids[1] {
		t.Errorf("queue is %+v, want the priority one, then oldest first", queue)
	}
}

// Reviewers judge whether a maker's name is real, so review gives the legal
// one from Hack Club Auth, which the Unified YSWS DB gets, beside the name
// they chose for the site.
func TestReviewGivesTheLegalName(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	if _, err := e.pool.Exec(context.Background(),
		"update users set name = 'orpheus', name_customized = true, first_name = 'Ada', last_name = 'Lovelace' where id = $1", user.ID); err != nil {
		t.Fatal(err)
	}
	p := e.createProject(t, user, completeProject("racer"))
	id := e.submitHours(t, user, "U1", p, "racer", 3600)
	type named struct {
		UserName  string `json:"user_name"`
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
	}
	want := named{"orpheus", "Ada", "Lovelace"}

	var queue struct {
		Items []named `json:"items"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/queue", nil, &queue)
	if len(queue.Items) != 1 || queue.Items[0] != want {
		t.Errorf("queue: got %+v, want %+v", queue.Items, want)
	}
	var ship struct {
		User struct {
			Name      string `json:"name"`
			FirstName string `json:"first_name"`
			LastName  string `json:"last_name"`
		} `json:"user"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(id)+"?evidence=0", nil, &ship)
	if got := (named{ship.User.Name, ship.User.FirstName, ship.User.LastName}); got != want {
		t.Errorf("review page: got %+v, want %+v", got, want)
	}

	e.approveAllTheWay(t, reviewer, id)
	var past struct {
		Items []named `json:"items"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/past", nil, &past)
	if len(past.Items) != 1 || past.Items[0] != want {
		t.Errorf("past reviews: got %+v, want %+v", past.Items, want)
	}
	var log []struct {
		MakerName      string `json:"maker_name"`
		MakerFirstName string `json:"maker_first_name"`
		MakerLastName  string `json:"maker_last_name"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/reviews", nil, &log)
	if len(log) == 0 {
		t.Fatal("review log is empty")
	}
	for _, r := range log {
		if got := (named{r.MakerName, r.MakerFirstName, r.MakerLastName}); got != want {
			t.Errorf("review log: got %+v, want %+v", got, want)
		}
	}
}

func TestApprovalPaysStamps(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))
	id := e.submitHours(t, user, "U1", p, "racer", 3*3600)

	status, result := e.decide(t, reviewer, id, map[string]any{"action": "approve", "internal_notes": "looks legit"})
	if status != http.StatusOK {
		t.Fatalf("approving: got %d %q", status, result.Error)
	}
	if result.StampsPaid != 30 || e.stamps(t, user) != 30 {
		t.Errorf("paid %d, balance %d, want 30 for 3 hours at 10 an hour", result.StampsPaid, e.stamps(t, user))
	}
	if s := result.Submission; s.Status != "approved" || s.ApprovedSeconds == nil || *s.ApprovedSeconds != 3*3600 || s.ReviewerID == nil || *s.ReviewerID != reviewer.ID {
		t.Errorf("submission is %+v", s)
	}

	var kind string
	e.pool.QueryRow(context.Background(), "select kind from stamp_ledger where submission_id = $1", id).Scan(&kind)
	if kind != "payout" {
		t.Errorf("ledger entry kind is %q, want payout", kind)
	}
}

func TestApprovingPartOfTheTime(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))
	id := e.submitHours(t, user, "U1", p, "racer", 3*3600)

	if status, _ := e.decide(t, reviewer, id, map[string]any{"action": "approve", "approved_seconds": 4 * 3600}); status != http.StatusUnprocessableEntity {
		t.Errorf("approving more than was submitted: got %d, want 422", status)
	}
	status, result := e.decide(t, reviewer, id, map[string]any{"action": "approve", "approved_seconds": 3600, "feedback": "Only counted the first hour"})
	if status != http.StatusOK || result.StampsPaid != 10 {
		t.Errorf("approving 1 of 3 hours: got %d, paid %d, want 10", status, result.StampsPaid)
	}
}

func TestRoundingNeverLosesStamps(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))

	// Three 20-minute approvals at 10 stamps an hour are worth 3.33 each.
	// (Each ship claims an hour, the least one can; the reviewer approves 20
	// minutes of it.)
	var paid []int
	for _, total := range []int{3600, 7200, 10800} {
		id := e.submitHours(t, user, "U1", p, "racer", total)
		_, result := e.decide(t, reviewer, id, map[string]any{"action": "approve", "approved_seconds": 1200, "feedback": "Only counted 20 minutes"})
		paid = append(paid, result.StampsPaid)
	}
	if paid[0] != 3 || paid[1] != 3 || paid[2] != 4 || e.stamps(t, user) != 10 {
		t.Errorf("paid %v for a balance of %d, want [3 3 4] for exactly 10", paid, e.stamps(t, user))
	}
}

func TestRejection(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))
	id := e.submitHours(t, user, "U1", p, "racer", 3*3600)

	if status, _ := e.decide(t, reviewer, id, map[string]any{"action": "reject"}); status != http.StatusUnprocessableEntity {
		t.Errorf("rejecting without feedback: got %d, want 422", status)
	}
	status, result := e.decide(t, reviewer, id, map[string]any{
		"action": "reject", "feedback": "The demo link is broken.", "internal_notes": "probably fine otherwise",
	})
	if status != http.StatusOK || result.StampsPaid != 0 || e.stamps(t, user) != 0 {
		t.Errorf("rejecting: got %d, paid %d", status, result.StampsPaid)
	}

	// They see the feedback but not the internal notes.
	var detail struct {
		Submissions []map[string]any `json:"submissions"`
	}
	e.call(t, user, "GET", "/api/projects/"+itoa(p.ID), nil, &detail)
	got := detail.Submissions[0]
	if got["feedback"] != "The demo link is broken." {
		t.Errorf("feedback is %v", got["feedback"])
	}
	if _, ok := got["internal_notes"]; ok {
		t.Error("the participant can see internal notes")
	}
	if _, ok := got["reviewer_id"]; ok {
		t.Error("the participant can see who reviewed it")
	}
}

func TestReviewingTwiceOrYourOwn(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))
	id := e.submitHours(t, user, "U1", p, "racer", 3*3600)

	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	if status, _ := e.decide(t, reviewer, id, map[string]any{"action": "approve"}); status != http.StatusConflict {
		t.Errorf("approving twice: got %d, want 409", status)
	}
	if e.stamps(t, user) != 30 {
		t.Errorf("balance is %d after a double approval, want 30", e.stamps(t, user))
	}

	ownProject := e.createProject(t, reviewer, completeProject("my-game"))
	ownID := e.submitHours(t, reviewer, "UREVIEWER", ownProject, "my-game", 3600)
	if status, _ := e.decide(t, reviewer, ownID, map[string]any{"action": "approve"}); status != http.StatusForbidden {
		t.Errorf("reviewing your own project: got %d, want 403", status)
	}
}

func TestMilestoneBoxes(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var boxType, ten, twenty int64
	e.pool.QueryRow(ctx, "insert into box_types (name) values ('Starter') returning id").Scan(&boxType)
	e.pool.QueryRow(ctx, "insert into milestones (name, approved_seconds, box_type_id) values ('10 hours', 36000, $1) returning id", boxType).Scan(&ten)
	e.pool.QueryRow(ctx, "insert into milestones (name, approved_seconds, box_type_id) values ('20 hours', 72000, $1) returning id", boxType).Scan(&twenty)

	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))

	id := e.submitHours(t, user, "U1", p, "racer", 12*3600)
	_, result := e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	if len(result.BoxesGranted) != 1 || *result.BoxesGranted[0].MilestoneID != ten {
		t.Errorf("at 12 hours got %+v, want the 10 hour box", result.BoxesGranted)
	}

	id = e.submitHours(t, user, "U1", p, "racer", 24*3600)
	_, result = e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	if len(result.BoxesGranted) != 1 || *result.BoxesGranted[0].MilestoneID != twenty {
		t.Errorf("at 24 hours got %+v, want just the 20 hour box", result.BoxesGranted)
	}

	// Trimmed time doesn't count toward milestones.
	other := e.newUser(t, "U2")
	op := e.createProject(t, other, completeProject("racer"))
	id = e.submitHours(t, other, "U2", op, "racer", 12*3600)
	_, result = e.decide(t, reviewer, id, map[string]any{"action": "approve", "approved_seconds": 9 * 3600})
	if len(result.BoxesGranted) != 0 {
		t.Errorf("at 9 approved hours got %+v, want no boxes", result.BoxesGranted)
	}
}

func TestProjectMilestoneBoxes(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var boxType, ten, perProject int64
	e.pool.QueryRow(ctx, "insert into box_types (name) values ('Starter') returning id").Scan(&boxType)
	e.pool.QueryRow(ctx, "insert into milestones (name, approved_seconds, box_type_id) values ('10 hours', 36000, $1) returning id", boxType).Scan(&ten)
	e.pool.QueryRow(ctx, "insert into milestones (name, approved_seconds, box_type_id, per_project) values ('10 hours on a project', 36000, $1, true) returning id", boxType).Scan(&perProject)

	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	racer := e.createProject(t, user, completeProject("racer"))
	second := completeProject("puzzler")
	second["repo_url"], second["demo_url"] = "https://github.com/example/puzzler", "https://example.github.io/puzzler"
	puzzler := e.createProject(t, user, second)

	// 12 hours across two projects is past the person's milestone, but
	// neither project's.
	id := e.submitHours(t, user, "U1", racer, "racer", 6*3600)
	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	id = e.submitHours(t, user, "U1", puzzler, "puzzler", 6*3600)
	_, result := e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	if len(result.BoxesGranted) != 1 || *result.BoxesGranted[0].MilestoneID != ten || result.BoxesGranted[0].ProjectID != nil {
		t.Errorf("at 6 hours on each project got %+v, want just the person's 10 hour box", result.BoxesGranted)
	}

	// Shipping the racer again takes it to 12 hours: its box.
	id = e.submitHours(t, user, "U1", racer, "racer", 12*3600)
	_, result = e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	if len(result.BoxesGranted) != 1 || *result.BoxesGranted[0].MilestoneID != perProject || *result.BoxesGranted[0].ProjectID != racer.ID {
		t.Errorf("at 12 hours on the racer got %+v, want the racer's box", result.BoxesGranted)
	}
	// A project gets one.
	id = e.submitHours(t, user, "U1", racer, "racer", 20*3600)
	if _, result = e.decide(t, reviewer, id, map[string]any{"action": "approve"}); len(result.BoxesGranted) != 0 {
		t.Errorf("at 20 hours on the racer got %+v, want no more boxes", result.BoxesGranted)
	}
	// Another project past it gets its own.
	id = e.submitHours(t, user, "U1", puzzler, "puzzler", 11*3600)
	_, result = e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	if len(result.BoxesGranted) != 1 || *result.BoxesGranted[0].ProjectID != puzzler.ID {
		t.Errorf("at 11 hours on the puzzler got %+v, want the puzzler's box", result.BoxesGranted)
	}

	var boxes []struct {
		ProjectID *int64 `json:"project_id"`
	}
	e.mustCall(t, user, http.StatusOK, "GET", "/api/boxes", nil, &boxes)
	if len(boxes) != 3 {
		t.Errorf("has %d boxes, want 3: their own and one with each project", len(boxes))
	}
}

// With ?evidence=0 the review page gets the ship without asking any outside
// service, so it can show it at once and reload it after a comment or a claim.
func TestReviewDetailWithoutEvidence(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	_, id := e.shipFor(t, "U1", 5)

	var detail struct {
		Submission struct {
			ID int64 `json:"id"`
		} `json:"submission"`
		Stage     string            `json:"stage"`
		CanDecide bool              `json:"can_decide"`
		Checks    []json.RawMessage `json:"checks"`
		Hackatime json.RawMessage   `json:"hackatime"`
	}
	var asked atomic.Int32
	e.hackatime.beforeStats = func(*http.Request) { asked.Add(1) }
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(id)+"?evidence=0", nil, &detail)
	if asked.Load() != 0 {
		t.Errorf("asked Hackatime %d times without evidence", asked.Load())
	}
	if detail.Submission.ID != id || detail.Stage != "review" || !detail.CanDecide {
		t.Errorf("got submission %d at stage %q, can decide %v", detail.Submission.ID, detail.Stage, detail.CanDecide)
	}
	if len(detail.Checks) != 0 || string(detail.Hackatime) != "null" {
		t.Errorf("got %d checks and Hackatime %s without evidence", len(detail.Checks), detail.Hackatime)
	}

	// Asked plainly, it's all there, as before.
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(id), nil, &detail)
	if asked.Load() == 0 || len(detail.Checks) == 0 || string(detail.Hackatime) == "null" {
		t.Errorf("with evidence: asked Hackatime %d times, %d checks, Hackatime %s", asked.Load(), len(detail.Checks), detail.Hackatime)
	}
}

func TestReviewDetail(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newReviewer(t)
	user := e.newUser(t, "U1")
	p := e.createProject(t, user, completeProject("racer"))
	first := e.submitHours(t, user, "U1", p, "racer", 3600)
	e.decide(t, reviewer, first, map[string]any{"action": "reject", "feedback": "broken", "internal_notes": "check the repo history"})
	second := e.submitHours(t, user, "U1", p, "racer", 2*3600)

	var detail struct {
		Submission struct {
			ID int64 `json:"id"`
		} `json:"submission"`
		Project struct {
			Submissions []struct {
				InternalNotes *string `json:"internal_notes"`
			} `json:"submissions"`
		} `json:"project"`
		User struct {
			SlackID string `json:"slack_id"`
		} `json:"user"`
		Hackatime *struct {
			Seconds  int `json:"seconds"`
			Projects []struct {
				Name string `json:"name"`
			} `json:"projects"`
		} `json:"hackatime"`
	}
	if status := e.call(t, reviewer, "GET", "/api/review/submissions/"+itoa(second), nil, &detail); status != http.StatusOK {
		t.Fatalf("got %d", status)
	}
	if detail.Submission.ID != second || detail.User.SlackID != "U1" {
		t.Errorf("got submission %d for %q", detail.Submission.ID, detail.User.SlackID)
	}
	if len(detail.Project.Submissions) != 2 || detail.Project.Submissions[1].InternalNotes == nil ||
		!strings.Contains(*detail.Project.Submissions[1].InternalNotes, "repo history") {
		t.Errorf("history doesn't have the earlier review's notes: %+v", detail.Project.Submissions)
	}
	if detail.Hackatime == nil || detail.Hackatime.Seconds != 2*3600 || len(detail.Hackatime.Projects) != 1 {
		t.Errorf("hackatime is %+v", detail.Hackatime)
	}
}

// withReviewText gives an approval the technical features and deflation
// reason it needs, unless the test sets them itself.
func withReviewText(body map[string]any) {
	if body["action"] != "approve" {
		return
	}
	if _, ok := body["technical_features"]; !ok {
		body["technical_features"] = "A test feature."
	}
	if _, ok := body["deflation_reason"]; !ok {
		body["deflation_reason"] = "A test deflation."
	}
}
