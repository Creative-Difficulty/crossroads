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

type derbyReviewer struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	SlackID    *string `json:"slack_id"`
	Tagline    string  `json:"tagline"`
	TaglineSet bool    `json:"tagline_set"`
	Underdog   *bool   `json:"underdog"`
}

type derby struct {
	Running   bool            `json:"running"`
	CanPick   bool            `json:"can_pick"`
	Reviewers []derbyReviewer `json:"reviewers"`
	Pick      *struct {
		Reviewer derbyReviewer `json:"reviewer"`
		Reviews  int64         `json:"reviews"`
		Points   float64       `json:"points"`
		Rank     int           `json:"rank"`
		Of       int           `json:"of"`
		Next     *float64      `json:"next_points"`
	} `json:"pick"`
	Last *struct {
		Winners []struct {
			ID       int64 `json:"id"`
			Underdog bool  `json:"underdog"`
		} `json:"winners"`
		Pick  *derbyReviewer `json:"pick"`
		Won   bool           `json:"won"`
		BoxID *int64         `json:"box_id"`
	} `json:"last"`
	MyTagline *string `json:"my_tagline"`
}

// thisWeek is the Monday 12:00 AM Eastern this week started at.
func thisWeek() time.Time {
	l := time.Now().In(eastern)
	return time.Date(l.Year(), l.Month(), l.Day()-(int(l.Weekday())+6)%7, 0, 0, 0, 0, eastern)
}

// derbyBoxes makes the derby's two box types.
func (e *env) derbyBoxes(t *testing.T, admin *db.User) (box, underdog int64) {
	t.Helper()
	var made struct {
		ID int64 `json:"id"`
	}
	e.mustCall(t, admin, http.StatusCreated, "POST", "/api/admin/box-types", map[string]any{"name": "Champion"}, &made)
	box = made.ID
	e.mustCall(t, admin, http.StatusCreated, "POST", "/api/admin/box-types", map[string]any{"name": "Underdog"}, &made)
	return box, made.ID
}

func (e *env) derbyAs(t *testing.T, user *db.User) derby {
	t.Helper()
	var c derby
	e.mustCall(t, user, http.StatusOK, "GET", "/api/derby", nil, &c)
	return c
}

// boxesWon is the box types of the derby boxes user has, by the week
// they were won in.
func (e *env) boxesWon(t *testing.T, user *db.User) map[string]int64 {
	t.Helper()
	var boxes []struct {
		BoxTypeID int64   `json:"box_type_id"`
		DerbyWeek *string `json:"derby_week"`
	}
	e.mustCall(t, user, http.StatusOK, "GET", "/api/boxes", nil, &boxes)
	won := map[string]int64{}
	for _, b := range boxes {
		if b.DerbyWeek != nil {
			won[*b.DerbyWeek] = b.BoxTypeID
		}
	}
	return won
}

func TestDerby(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	admin := e.newAdmin(t)
	box, underdogBox := e.derbyBoxes(t, admin)
	week := thisWeek()
	monday := week.Format(time.DateOnly)

	ann := e.newStageReviewer(t, "UANN", true, false, false)
	bea := e.newStageReviewer(t, "UBEA", true, false, false)
	cy := e.newStageReviewer(t, "UCY", true, false, false)
	dee := e.newStageReviewer(t, "UDEE", true, false, false)
	hq := e.newStageReviewer(t, "UHQ", false, true, true)

	// Off until it has a first week.
	picker, _ := e.shipFor(t, "UPICK1", 1)
	if c := e.derbyAs(t, picker); c.Running || c.CanPick {
		t.Fatalf("before it's set up: %+v", c)
	}
	if status := e.call(t, picker, "POST", "/api/derby/pick", map[string]any{"reviewer_id": ann.ID}, nil); status != http.StatusConflict {
		t.Errorf("picking before it's set up: got %d, want 409", status)
	}

	// Reviewers write their own taglines; until they do, people see a stock
	// one, and a picture from their Slack.
	stock := []string{"in it to win it", "big fan of bugs and mice", "reviewer extraordinaire", "born to review"}
	e.mustCall(t, picker, http.StatusForbidden, "PUT", "/api/derby/tagline", map[string]any{"tagline": "let me in"}, nil)
	e.mustCall(t, ann, http.StatusForbidden, "PUT", "/api/derby/tagline", map[string]any{"tagline": "too early"}, nil) // not opted in yet
	defer func() {
		if t.Failed() {
			return
		}
		e.mustCall(t, ann, http.StatusUnprocessableEntity, "PUT", "/api/derby/tagline", map[string]any{"tagline": strings.Repeat("a", 61)}, nil)
		var mine derby
		e.mustCall(t, ann, http.StatusOK, "PUT", "/api/derby/tagline", map[string]any{"tagline": "  i like bugs\n and mice "}, &mine)
		if mine.MyTagline == nil || *mine.MyTagline != "i like bugs and mice" {
			t.Errorf("Ann's own tagline: %v", mine.MyTagline)
		}
		if c := e.derbyAs(t, picker); c.MyTagline != nil {
			t.Errorf("a participant has a tagline: %q", *c.MyTagline)
		}
		for _, r := range e.derbyAs(t, picker).Reviewers {
			switch {
			case r.SlackID == nil:
				t.Errorf("reviewer %d has no Slack ID for their picture", r.ID)
			case r.ID == ann.ID && (r.Tagline != "i like bugs and mice" || !r.TaglineSet):
				t.Errorf("Ann's tagline as people see it: %q (set %v)", r.Tagline, r.TaglineSet)
			case r.ID != ann.ID && (r.TaglineSet || !slices.Contains(stock, r.Tagline)):
				t.Errorf("reviewer %d's stock tagline: %q (set %v)", r.ID, r.Tagline, r.TaglineSet)
			}
		}
	}()

	// The week before: Ann 3, Bea 2, Cy 1 and Dee none, so Dee starts as
	// the underdog.
	before := week.AddDate(0, 0, -3)
	n := 0
	for reviewer, reviews := range map[*db.User]int{ann: 3, bea: 2, cy: 1} {
		for range reviews {
			n++
			e.reviewAt(t, reviewer, "USEED"+itoa(int64(n)), approve, before)
		}
	}

	settings := map[string]any{"first_week": monday, "box_type_id": box, "underdog_box_type_id": underdogBox,
		"reviewer_ids": []int64{ann.ID, bea.ID, cy.ID, dee.ID}}
	super := e.newSuperadmin(t)
	withSuper := map[string]any{"first_week": monday, "box_type_id": box, "underdog_box_type_id": underdogBox, "reviewer_ids": []int64{ann.ID, super.ID}}
	e.mustCall(t, admin, http.StatusUnprocessableEntity, "PUT", "/api/admin/derby", withSuper, nil)
	e.mustCall(t, admin, http.StatusUnprocessableEntity, "PUT", "/api/admin/derby",
		map[string]any{"first_week": week.AddDate(0, 0, 1).Format(time.DateOnly), "box_type_id": box, "underdog_box_type_id": underdogBox}, nil)
	e.mustCall(t, admin, http.StatusUnprocessableEntity, "PUT", "/api/admin/derby", map[string]any{"first_week": monday}, nil)
	e.mustCall(t, admin, http.StatusOK, "PUT", "/api/admin/derby", settings, nil)

	// Nobody's an underdog, or not, until the week before is settled.
	c := e.derbyAs(t, picker)
	if !c.Running || !c.CanPick || len(c.Reviewers) != 4 || c.Reviewers[0].Underdog != nil || c.Pick != nil || c.Last != nil {
		t.Fatalf("before the seed week is settled: %+v", c)
	}
	if err := e.api.SettleDerby(ctx, week.Add(8*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if c := e.derbyAs(t, picker); c.Reviewers[0].Underdog != nil {
		t.Fatal("the seed week was settled before 9 AM")
	}
	if err := e.api.SettleDerby(ctx, week.Add(10*time.Hour)); err != nil {
		t.Fatal(err)
	}
	c = e.derbyAs(t, picker)
	for _, r := range c.Reviewers {
		if r.Underdog == nil || *r.Underdog != (r.ID == dee.ID) {
			t.Errorf("after the seed week, reviewer %d: underdog %v", r.ID, r.Underdog)
		}
	}
	if c.Last != nil {
		t.Errorf("the seed week isn't a derby, but it's shown as the last: %+v", c.Last)
	}

	// This week: Ann and Dee 2 each, Bea 1, and Cy 3 of which 2 get sent back.
	n = 0
	review := func(reviewer *db.User) int64 {
		t.Helper()
		n++
		_, id := e.shipFor(t, "USHIP"+itoa(int64(n)), 1)
		if status, result := e.decide(t, reviewer, id, map[string]any{"action": "approve"}); status != http.StatusOK {
			t.Fatalf("reviewing: %d %q", status, result.Error)
		}
		return id
	}
	for _, reviewer := range []*db.User{ann, ann, dee, dee, bea, cy} {
		review(reviewer)
	}
	for range 2 {
		id := review(cy)
		if status, result := e.decide(t, hq, id, map[string]any{"action": "send_back", "internal_notes": "hours look high"}); status != http.StatusOK {
			t.Fatalf("sending back: %d %q", status, result.Error)
		}
	}

	// Who can pick, and whom.
	unshipped := e.newUser(t, "UNOSHIP")
	if c := e.derbyAs(t, unshipped); c.CanPick {
		t.Error("someone who hasn't shipped can pick")
	}
	pick := func(user *db.User, reviewer *db.User, want int) derby {
		t.Helper()
		var c derby
		e.mustCall(t, user, want, "POST", "/api/derby/pick", map[string]any{"reviewer_id": reviewer.ID}, &c)
		return c
	}
	pick(unshipped, ann, http.StatusForbidden)
	// Reviewers see the leaderboard, so they don't pick.
	if c := e.derbyAs(t, bea); c.CanPick {
		t.Error("a reviewer can pick")
	}
	pick(bea, ann, http.StatusForbidden)
	pick(picker, hq, http.StatusUnprocessableEntity) // hasn't opted in
	c = pick(picker, dee, http.StatusOK)
	if c.CanPick || c.Pick == nil || c.Pick.Reviewer.ID != dee.ID || c.Pick.Points != 2 || c.Pick.Rank != 1 || c.Pick.Of != 4 || c.Pick.Next != nil {
		t.Fatalf("after picking Dee: %+v", c.Pick)
	}
	pick(picker, ann, http.StatusConflict) // picks can't be changed
	annFan, _ := e.shipFor(t, "UPICK2", 1)
	beaFan, _ := e.shipFor(t, "UPICK3", 1)
	cyFan, _ := e.shipFor(t, "UPICK4", 1)
	pick(annFan, ann, http.StatusOK)
	pick(beaFan, bea, http.StatusOK)
	// Cy's sent-back reviews don't count: 1 point, tied with Bea for third.
	if c := pick(cyFan, cy, http.StatusOK); c.Pick.Points != 1 || c.Pick.Rank != 3 || c.Pick.Next == nil || *c.Pick.Next != 2 {
		t.Errorf("Cy, with two reviews sent back: %+v", c.Pick)
	}

	// Results come out at 9 AM the Monday after, with the boxes.
	next := week.AddDate(0, 0, 7)
	if err := e.api.SettleDerby(ctx, next.Add(8*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if won := e.boxesWon(t, picker); len(won) != 0 {
		t.Fatalf("boxes before the results are out: %v", won)
	}
	for range 2 { // settling again changes nothing
		if err := e.api.SettleDerby(ctx, next.Add(10*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []struct {
		who  string
		user *db.User
		box  int64 // 0 for none
	}{{"Dee's", picker, underdogBox}, {"Ann's", annFan, box}, {"Bea's", beaFan, 0}, {"Cy's", cyFan, 0}} {
		won := e.boxesWon(t, want.user)
		if len(won) > 1 || won[monday] != want.box {
			t.Errorf("%s picker's boxes: got %v, want box type %d", want.who, won, want.box)
		}
	}
	// Ann and Dee tied, so both won.
	c = e.derbyAs(t, picker)
	if c.Last == nil || len(c.Last.Winners) != 2 || !c.Last.Won || c.Last.BoxID == nil || c.Last.Pick == nil || c.Last.Pick.ID != dee.ID {
		t.Fatalf("the picker's results: %+v", c.Last)
	}
	for _, w := range c.Last.Winners {
		if w.Underdog != (w.ID == dee.ID) {
			t.Errorf("winner %d: underdog %v", w.ID, w.Underdog)
		}
	}
	if c := e.derbyAs(t, beaFan); c.Last == nil || c.Last.Won || c.Last.BoxID != nil {
		t.Errorf("Bea's picker's results: %+v", c.Last)
	}

	// Once it's started, the first week stays where it is.
	settings["first_week"] = next.Format(time.DateOnly)
	e.mustCall(t, admin, http.StatusConflict, "PUT", "/api/admin/derby", settings, nil)
}
