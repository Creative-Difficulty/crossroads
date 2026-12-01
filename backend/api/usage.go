package api

// How reviewers and admins use the platform, so the people running it can
// see what helps: which resources on a ship reviewers open, which panels they
// expand and look at, which fields they edit, which pages and tabs they use,
// and how they review (time per review, decision mix, hours kept…).
//
// Staff pages send small batches of events (POST /review/usage); the admin
// page's Usage tab reads them back (GET /admin/usage). Events are slugs set by
// the frontend, never text anyone typed. Participants are never tracked: the
// route is for reviewers and admins only.

import (
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

var (
	usageKinds  = map[string]bool{"page": true, "link": true, "panel": true, "view": true, "edit": true, "action": true}
	usageTarget = regexp.MustCompile(`^[a-z0-9_.:-]{1,80}$`)
	usagePage   = regexp.MustCompile(`^[a-z0-9_.:/-]{0,100}$`)
)

const maxUsageBatch = 100

type usageEventJSON struct {
	Kind         string `json:"kind"`
	Target       string `json:"target"`
	Page         string `json:"page"`
	SubmissionID *int64 `json:"submission_id"`
	Ms           *int32 `json:"ms"`
}

// recordUsage is POST /review/usage {"events": [{kind, target, page,
// submission_id, ms}]}: up to 100 at once. Anything malformed is dropped, not
// refused, so one bad event doesn't lose the rest. 204.
func (a *API) recordUsage(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	var body struct {
		Events []usageEventJSON `json:"events"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Events) > maxUsageBatch {
		respond.Error(w, http.StatusUnprocessableEntity, "That's too many events at once.")
		return
	}
	rows := make([]db.AddUsageEventsParams, 0, len(body.Events))
	for _, e := range body.Events {
		if !usageKinds[e.Kind] || !usageTarget.MatchString(e.Target) || !usagePage.MatchString(e.Page) ||
			(e.Ms != nil && (*e.Ms < 0 || *e.Ms > 86_400_000)) || (e.SubmissionID != nil && *e.SubmissionID < 1) {
			continue
		}
		rows = append(rows, db.AddUsageEventsParams{UserID: viewer.ID, Kind: e.Kind, Target: e.Target, Page: e.Page,
			SubmissionID: e.SubmissionID, Ms: e.Ms})
	}
	if len(rows) > 0 {
		if _, err := a.Queries.AddUsageEvents(r.Context(), rows); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

type usageTargetJSON struct {
	Kind     string  `json:"kind"`
	Target   string  `json:"target"`
	Uses     int64   `json:"uses"`
	People   int64   `json:"people"`
	Ships    int64   `json:"ships"`
	MedianMs float64 `json:"median_ms"` // views: median time on screen
	TotalMs  int64   `json:"total_ms"`
}

type usagePersonJSON struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	ShipsOpened int64  `json:"ships_opened"`
	Links       int64  `json:"links"`
	Panels      int64  `json:"panels"`
	Edits       int64  `json:"edits"`
	Pages       int64  `json:"pages"`
	ViewMs      int64  `json:"view_ms"`

	// How they reviewed (their decisions in the period, redos left out).
	Reviews             int64   `json:"reviews"`
	Approvals           int64   `json:"approvals"`
	SoftRejects         int64   `json:"soft_rejects"`
	HardRejects         int64   `json:"hard_rejects"`
	SentBack            int64   `json:"sent_back"`
	HardRejectsSoftened int64   `json:"hard_rejects_softened"` // by HQ or an admin's check
	ApprovalsSentBack   int64   `json:"approvals_sent_back"`   // first-review approvals a later stage sent back
	SecondsApproved     int64   `json:"seconds_approved"`      // first-review approvals: hours kept…
	SecondsClaimed      int64   `json:"seconds_claimed"`       // …of hours claimed
	Deflated            int64   `json:"deflated"`
	OverHackatime       int64   `json:"over_hackatime"`
	MedianFeedbackChars float64 `json:"median_feedback_chars"`
	Timed               int64   `json:"timed"`          // reviews with an opening to time from
	MedianSeconds       float64 `json:"median_seconds"` // first opening the ship to deciding
}

// adminUsage is GET /admin/usage?from=&to=[&reviewer=ID]: how the platform
// was used in those days (Eastern, both included; this week without them).
// targets is everything used, by kind (reviewer narrows it to one person);
// people is each person's use and how they reviewed; heatmap is reviews by
// weekday and hour.
func (a *API) adminUsage(w http.ResponseWriter, r *http.Request) {
	from, to, ok := reviewPeriod(w, r)
	if !ok {
		return
	}
	var reviewer *int64
	if v := r.URL.Query().Get("reviewer"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			respond.Error(w, http.StatusUnprocessableEntity, "reviewer has to be a person's ID.")
			return
		}
		reviewer = &id
	}
	ctx := r.Context()
	targetRows, err := a.Queries.UsageByTarget(ctx, db.UsageByTargetParams{Starts: from, Ends: to, UserID: reviewer})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	targets := []usageTargetJSON{}
	for _, t := range targetRows {
		targets = append(targets, usageTargetJSON{t.Kind, t.Target, t.Uses, t.People, t.Ships, t.MedianMs, t.TotalMs})
	}

	people := map[int64]*usagePersonJSON{}
	var order []int64
	person := func(id int64, name string) *usagePersonJSON {
		if p := people[id]; p != nil {
			return p
		}
		people[id] = &usagePersonJSON{ID: id, Name: name}
		order = append(order, id)
		return people[id]
	}
	habits, err := a.Queries.ReviewerHabits(ctx, db.ReviewerHabitsParams{Starts: from, Ends: to})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	for _, h := range habits {
		p := person(h.ID, h.Name)
		p.Reviews, p.Approvals, p.SoftRejects, p.HardRejects, p.SentBack = h.Reviews, h.Approvals, h.SoftRejects, h.HardRejects, h.SentBack
		p.HardRejectsSoftened, p.ApprovalsSentBack = h.HardRejectsSoftened, h.ApprovalsSentBack
		p.SecondsApproved, p.SecondsClaimed, p.Deflated, p.OverHackatime = h.SecondsApproved, h.SecondsClaimed, h.Deflated, h.OverHackatime
		p.MedianFeedbackChars, p.Timed, p.MedianSeconds = h.MedianFeedbackChars, h.Timed, h.MedianSeconds
	}
	uses, err := a.Queries.UsageByPerson(ctx, db.UsageByPersonParams{Starts: from, Ends: to})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	for _, u := range uses {
		p := person(u.ID, u.Name)
		p.ShipsOpened, p.Links, p.Panels, p.Edits, p.Pages, p.ViewMs = u.ShipsOpened, u.Links, u.Panels, u.Edits, u.Pages, u.ViewMs
	}
	out := []usagePersonJSON{}
	for _, id := range order {
		if reviewer == nil || id == *reviewer {
			out = append(out, *people[id])
		}
	}

	heat, err := a.Queries.ReviewHeatmap(ctx, db.ReviewHeatmapParams{Starts: from, Ends: to})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	type cellJSON struct {
		Weekday int32 `json:"weekday"` // 1 Monday … 7 Sunday
		Hour    int32 `json:"hour"`    // 0–23, Eastern
		Reviews int64 `json:"reviews"`
	}
	heatmap := []cellJSON{}
	for _, c := range heat {
		heatmap = append(heatmap, cellJSON{c.Weekday, c.Hour, c.Reviews})
	}

	respond.JSON(w, http.StatusOK, struct {
		From    string            `json:"from"`
		To      string            `json:"to"`
		Targets []usageTargetJSON `json:"targets"`
		People  []usagePersonJSON `json:"people"`
		Heatmap []cellJSON        `json:"heatmap"`
	}{from.Format(time.DateOnly), to.AddDate(0, 0, -1).Format(time.DateOnly), targets, out, heatmap})
}
