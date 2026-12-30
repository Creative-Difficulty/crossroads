package api_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/scherepi/crossroads-backend/db"
)

type feedbackItem struct {
	ID                int64   `json:"id"`
	SubmissionID      int64   `json:"submission_id"`
	ProjectName       string  `json:"project_name"`
	Decision          string  `json:"decision"`
	Feedback          string  `json:"feedback"`
	TechnicalFeatures *string `json:"technical_features"`
	Justification     *string `json:"justification"`
	MakerFeedback     *string `json:"maker_feedback"`
	Seen              bool    `json:"seen"`
}

func (e *env) feedbackFor(t *testing.T, reviewer *db.User) []feedbackItem {
	t.Helper()
	var out []feedbackItem
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/feedback", nil, &out)
	return out
}

func (e *env) unseenFeedback(t *testing.T, reviewer *db.User) int {
	t.Helper()
	var me struct {
		Unseen int `json:"unseen_feedback"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/me", nil, &me)
	return me.Unseen
}

func TestHQFeedbackReachesTheReviewer(t *testing.T) {
	e := newEnv(t)
	slack := e.withSlack(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	other := e.newStageReviewer(t, "UOTHER", true, false, false)
	hq := e.newStageReviewer(t, "UHQ", false, false, true)
	_, id := e.shipFor(t, "U1", 3)
	e.decide(t, reviewer, id, map[string]any{"action": "approve", "feedback": "Nice!", "technical_features": "a level editor", "internal_notes": "commits match"})

	// HQ edits the review as it signs off: the feedback keeps what the
	// reviewer wrote.
	status, _ := e.decide(t, hq, id, map[string]any{"action": "approve", "stage": "awaiting_hq", "feedback": "Great!",
		"technical_features": "a level editor and a physics engine", "reviewer_feedback": "Name every <feature>."})
	if status != http.StatusOK {
		t.Fatalf("sign-off with feedback: got %d", status)
	}
	items := e.feedbackFor(t, reviewer)
	if len(items) != 1 {
		t.Fatalf("the reviewer has %d pieces of feedback, want 1", len(items))
	}
	got := items[0]
	if got.SubmissionID != id || got.Decision != "final_approval" || got.Feedback != "Name every <feature>." || got.Seen ||
		got.TechnicalFeatures == nil || *got.TechnicalFeatures != "a level editor" ||
		got.Justification == nil || *got.Justification != "commits match" || got.MakerFeedback == nil || *got.MakerFeedback != "Nice!" {
		t.Errorf("feedback: %+v", got)
	}
	// Every reviewer sees it on the timeline, but it's only in one's list.
	events := e.detail(t, other, id).Events
	if last := events[len(events)-1]; last.Internal == nil || !strings.Contains(*last.Internal, "Name every <feature>.") {
		t.Errorf("the sign-off on the timeline: %+v", last)
	}
	if n := len(e.feedbackFor(t, other)); n != 0 || e.unseenFeedback(t, other) != 0 {
		t.Errorf("someone else has %d pieces of it", n)
	}

	// Asking for the list doesn't check it off; saying it's been seen does,
	// and only for the one who says so.
	seen := map[string]any{"up_to": got.ID}
	e.mustCall(t, other, http.StatusNoContent, "POST", "/api/review/feedback/seen", seen, nil)
	if n := e.unseenFeedback(t, reviewer); n != 1 {
		t.Errorf("unseen before looking: %d, want 1", n)
	}
	e.mustCall(t, reviewer, http.StatusUnprocessableEntity, "POST", "/api/review/feedback/seen", map[string]any{}, nil)
	e.mustCall(t, reviewer, http.StatusNoContent, "POST", "/api/review/feedback/seen", seen, nil)
	if n := e.unseenFeedback(t, reviewer); n != 0 || !e.feedbackFor(t, reviewer)[0].Seen {
		t.Errorf("unseen after looking: %d, want 0", n)
	}

	// The DM has the feedback, the review and a link, and the owner's own DM
	// has none of it.
	if err := e.sendDMs(t); err != nil {
		t.Fatal(err)
	}
	var toReviewer, toOwner string
	for _, p := range slack.called("chat.postMessage") {
		switch p.Body["channel"] {
		case "UREV":
			toReviewer += p.Body["text"].(string)
		case "U1":
			toOwner += p.Body["text"].(string)
		}
	}
	for _, want := range []string{"Name every &lt;feature&gt;.", "a level editor", "commits match", "Nice!", "<https://crossroads.test/review/" + itoa(id) + "|Open the review>"} {
		if !strings.Contains(toReviewer, want) {
			t.Errorf("the reviewer's DM has no %q: %s", want, toReviewer)
		}
	}
	if toOwner == "" || strings.Contains(toOwner, "feature") {
		t.Errorf("the owner's DM: %q", toOwner)
	}
}

func TestReviewerFeedbackIsOnlyFromHQ(t *testing.T) {
	e := newEnv(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	both := e.newStageReviewer(t, "UBOTH", true, true, true)
	hq := e.newStageReviewer(t, "UHQ", false, false, true)
	_, id := e.shipFor(t, "U1", 3)
	refused := func(who *db.User, id int64, body map[string]any) {
		t.Helper()
		body["reviewer_feedback"] = "Hm."
		if status, _ := e.decide(t, who, id, body); status != http.StatusUnprocessableEntity {
			t.Errorf("%v: got %d, want 422", body, status)
		}
	}
	refused(reviewer, id, map[string]any{"action": "approve"})
	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	refused(hq, id, map[string]any{"action": "send_back", "internal_notes": "x"})

	// A rejection can carry it.
	if status, _ := e.decide(t, hq, id, map[string]any{"action": "reject", "feedback": "no demo", "reviewer_feedback": "Try the demo."}); status != http.StatusOK {
		t.Fatalf("rejecting with feedback: got %d", status)
	}
	if items := e.feedbackFor(t, reviewer); len(items) != 1 || items[0].Decision != "rejection" {
		t.Errorf("after the rejection: %+v", items)
	}

	// Nobody gives themselves feedback.
	_, own := e.shipFor(t, "U2", 3)
	e.decide(t, both, own, map[string]any{"action": "approve", "send_to_fraud": true})
	e.decide(t, both, own, map[string]any{"action": "approve", "stage": "fraud_check"})
	refused(both, own, map[string]any{"action": "approve", "stage": "awaiting_hq"})
}

func TestReviewerDMSettings(t *testing.T) {
	e := newEnv(t)
	slack := e.withSlack(t)
	reviewer := e.newStageReviewer(t, "UREV", true, false, false)
	hq := e.newStageReviewer(t, "UHQ", false, false, true)
	dms := func() int {
		t.Helper()
		_ = e.sendDMs(t) // giving up on an unwanted DM is an error too, for the log
		n := 0
		for _, p := range slack.called("chat.postMessage") {
			if p.Body["channel"] == "UREV" {
				n++
			}
		}
		return n
	}
	set := func(body map[string]any) {
		t.Helper()
		e.mustCall(t, e.reload(t, reviewer), http.StatusOK, "PATCH", "/api/me", body, nil)
	}

	// Feedback off, and DMs about their own projects off: send-backs still go.
	set(map[string]any{"feedback_dms_enabled": false, "dms_enabled": false})
	_, id := e.shipFor(t, "U1", 3)
	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	e.decide(t, hq, id, map[string]any{"action": "send_back", "internal_notes": "hours look high"})
	if n := dms(); n != 1 {
		t.Fatalf("after a send-back: %d DMs, want 1", n)
	}
	posts := slack.called("chat.postMessage")
	if text := posts[len(posts)-1].Body["text"].(string); !strings.Contains(text, "hours look high") || !strings.Contains(text, "/review/"+itoa(id)) {
		t.Errorf("the send-back DM: %s", text)
	}
	e.decide(t, reviewer, id, map[string]any{"action": "approve"})
	e.decide(t, hq, id, map[string]any{"action": "approve", "stage": "awaiting_hq", "reviewer_feedback": "Better."})
	if n := dms(); n != 1 {
		t.Errorf("feedback DMed with it off: %d DMs, want 1", n)
	}
	if n := e.unseenFeedback(t, reviewer); n != 1 {
		t.Errorf("it's still in their list: %d unseen, want 1", n)
	}

	// The other way round. Back to the queue is nobody's to change, so it
	// isn't DMed either way.
	set(map[string]any{"feedback_dms_enabled": true, "sent_back_dms_enabled": false})
	_, second := e.shipFor(t, "U2", 3)
	e.decide(t, reviewer, second, map[string]any{"action": "approve"})
	e.decide(t, hq, second, map[string]any{"action": "send_back", "internal_notes": "again"})
	if n := dms(); n != 1 {
		t.Errorf("send-back DMed with it off: %d DMs, want 1", n)
	}
	set(map[string]any{"sent_back_dms_enabled": true})
	e.decide(t, reviewer, second, map[string]any{"action": "approve"})
	e.decide(t, hq, second, map[string]any{"action": "send_back", "internal_notes": "anyone", "to_queue": true})
	if n := dms(); n != 1 {
		t.Errorf("a send-back to the queue was DMed: %d DMs, want 1", n)
	}
	e.decide(t, reviewer, second, map[string]any{"action": "approve"})
	e.decide(t, hq, second, map[string]any{"action": "approve", "stage": "awaiting_hq", "reviewer_feedback": "Good."})
	if n := dms(); n != 2 {
		t.Errorf("feedback with it on: %d DMs, want 2", n)
	}
}
