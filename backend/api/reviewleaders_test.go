package api_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/scherepi/crossroads-backend/db"
)

// afterNextReviewLeaders is an hour after the next top reviewers post is
// due: a Sunday or Wednesday at noon Eastern.
func afterNextReviewLeaders(now time.Time) time.Time {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		panic(err)
	}
	l := now.In(ny)
	for i := 0; ; i++ {
		due := time.Date(l.Year(), l.Month(), l.Day()+i, 12, 0, 0, 0, ny)
		if due.After(now) && (due.Weekday() == time.Sunday || due.Weekday() == time.Wednesday) {
			return due.Add(time.Hour)
		}
	}
}

// fourReviewers has four reviewers make reviews now: Ann 3, Bea 2
// (and no Slack ID), Cy 1¼ (a soft reject is a quarter) and Dee 1.
func (e *env) fourReviewers(t *testing.T) {
	t.Helper()
	ship := 0
	review := func(reviewer *db.User, body map[string]any) {
		t.Helper()
		ship++
		_, id := e.shipFor(t, "USHIP"+itoa(int64(ship)), 2)
		if status, result := e.decide(t, reviewer, id, body); status != http.StatusOK {
			t.Fatalf("reviewing: %d %q", status, result.Error)
		}
	}
	approve := map[string]any{"action": "approve"}
	for _, r := range []struct {
		slackID, name string
		approvals     int
		softRejects   int
	}{{"UANN", "Ann", 3, 0}, {"UBEA", "Bea", 2, 0}, {"UCY", "Cy", 1, 1}, {"UDEE", "Dee", 1, 0}} {
		reviewer := e.newStageReviewer(t, r.slackID, true, false, false)
		if _, err := e.pool.Exec(context.Background(), "update users set name = $2 where id = $1", reviewer.ID, r.name); err != nil {
			t.Fatal(err)
		}
		for range r.approvals {
			review(reviewer, approve)
		}
		for range r.softRejects {
			review(reviewer, map[string]any{"action": "reject", "feedback": "The demo link is broken."})
		}
	}
	if _, err := e.pool.Exec(context.Background(), "update users set slack_id = null where slack_id = 'UBEA'"); err != nil {
		t.Fatal(err)
	}
}

func TestReviewLeadersPost(t *testing.T) {
	e := newEnv(t)
	slack := e.withSlack(t)
	e.api.ReviewChannel = "CREVIEW"
	e.fourReviewers(t)
	ctx := context.Background()
	after := afterNextReviewLeaders(time.Now())

	// Nothing for the post that was last due: these reviews came after it.
	if err := e.api.PostReviewLeaders(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := len(slack.called("chat.postMessage")); n != 0 {
		t.Fatalf("posted %d messages before the next one was due", n)
	}

	// Slack turning it down leaves it to try again later.
	slack.fail["chat.postMessage"] = "not_in_channel"
	if err := e.api.PostReviewLeaders(ctx, after); err == nil {
		t.Fatal("no error when Slack turned the post down")
	}
	delete(slack.fail, "chat.postMessage")
	// Not straight away, in case another backend is posting it...
	if err := e.api.PostReviewLeaders(ctx, after); err != nil {
		t.Fatal(err)
	}
	if n := len(slack.called("chat.postMessage")); n != 1 {
		t.Fatalf("tried %d posts in all, want 1 so far", n)
	}
	// ...but once the claim's a few minutes old.
	if _, err := e.pool.Exec(ctx, "update review_leader_posts set claimed_at = now() - interval '10 minutes'"); err != nil {
		t.Fatal(err)
	}
	if err := e.api.PostReviewLeaders(ctx, after); err != nil {
		t.Fatal(err)
	}
	posts := slack.called("chat.postMessage")
	if len(posts) != 2 {
		t.Fatalf("tried %d posts in all, want 2", len(posts))
	}
	body := posts[1].Body
	text, _ := body["text"].(string)
	if body["channel"] != "CREVIEW" || body["username"] != "Tickets, Please" {
		t.Errorf("posted to %v as %v, want CREVIEW as Tickets, Please", body["channel"], body["username"])
	}
	for _, want := range []string{
		":trophy: *Top reviewers of the last 7 days*\n",
		"\n:first_place_medal: <@UANN> with 3 reviews\n",
		"\n:second_place_medal: *Bea* with 2 reviews\n",
		"\n:third_place_medal: <@UCY> with 1¼ reviews\n",
		"Thanks to all 4 reviewers for 7¼ reviews!",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("post is missing %q:\n%s", want, text)
		}
	}
	if !strings.HasSuffix(text, "\n\nThanks to all 4 reviewers for 7¼ reviews!") {
		t.Errorf("post doesn't end with the thanks:\n%s", text)
	}
	if strings.Contains(text, "UDEE") || strings.Contains(text, "Dee") {
		t.Errorf("fourth place is in the post:\n%s", text)
	}

	// Each goes once.
	if err := e.api.PostReviewLeaders(ctx, after.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := len(slack.called("chat.postMessage")); n != 2 {
		t.Errorf("posting again made %d tries in all, want 2", n)
	}
	var ts *string
	if err := e.pool.QueryRow(ctx, "select message_ts from review_leader_posts").Scan(&ts); err != nil || ts == nil {
		t.Errorf("the post wasn't recorded: %v %v", ts, err)
	}
}

func TestReviewLeadersPostOffTheRealSite(t *testing.T) {
	e := newEnv(t)
	slack := e.withSlack(t)
	e.api.ReviewChannel, e.api.DMRedirect = "CTEST", "CTEST"
	e.fourReviewers(t)
	if err := e.api.PostReviewLeaders(context.Background(), afterNextReviewLeaders(time.Now())); err != nil {
		t.Fatal(err)
	}
	posts := slack.called("chat.postMessage")
	if len(posts) != 1 || posts[0].Body["channel"] != "CTEST" {
		t.Fatalf("posted %+v, want one post to CTEST", posts)
	}
	// It @s people there too.
	if text := posts[0].Body["text"].(string); !strings.Contains(text, ":first_place_medal: <@UANN> with 3 reviews") {
		t.Errorf("a test build's post should @ people too:\n%s", text)
	}
}

func TestReviewLeadersPostSkips(t *testing.T) {
	e := newEnv(t)
	slack := e.withSlack(t)
	e.api.ReviewChannel = "CREVIEW"
	ctx := context.Background()
	after := afterNextReviewLeaders(time.Now())

	// Nothing when nobody reviewed.
	if err := e.api.PostReviewLeaders(ctx, after); err != nil {
		t.Fatal(err)
	}
	// Nor is one more than a day late.
	e.fourReviewers(t)
	if err := e.api.PostReviewLeaders(ctx, after.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	// Nor without a channel.
	e.api.ReviewChannel = ""
	if err := e.api.PostReviewLeaders(ctx, after); err != nil {
		t.Fatal(err)
	}
	if n := len(slack.called("chat.postMessage")); n != 0 {
		t.Errorf("posted %d messages, want none", n)
	}
}
