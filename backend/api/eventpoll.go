package api

// The departure-date poll on Home: which date participants would rather the
// trip leave on. Everyone signed in gets one vote and can change or retract
// it, until the poll closes.

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

// EventDateOption is one date on the departure board.
type EventDateOption struct {
	ID    string `json:"id"`    // what a vote stores
	Label string `json:"label"` // as the board shows it
}

// EventDateOptions are the dates being voted on, in the order they're shown.
var EventDateOptions = []EventDateOption{
	{"feb-9", "Feb 9th"},
	{"feb-16", "Feb 16th"},
}

// EventPollCloses is when voting ends: midnight Eastern at the end of Dec 13,
// 2026. From then on votes can't be cast, changed or taken back.
var EventPollCloses = time.Date(2026, time.December, 14, 0, 0, 0, 0, reviewZone)

type eventPollJSON struct {
	Options  []eventDateOptionJSON `json:"options"`
	Mine     *string               `json:"mine"` // the viewer's vote, if they've voted
	ClosesAt time.Time             `json:"closes_at"`
	Closed   bool                  `json:"closed"`
}

// eventPollClosed answers 409 once voting has ended, for the handlers that
// change votes, and says whether it did.
func eventPollClosed(w http.ResponseWriter) bool {
	if time.Now().Before(EventPollCloses) {
		return false
	}
	respond.Error(w, http.StatusConflict, "The poll has closed.")
	return true
}

type eventDateOptionJSON struct {
	EventDateOption
	Votes int64 `json:"votes"`
}

// eventPoll is GET /event-poll: the dates, how many have voted for each, and
// the viewer's own vote.
func (a *API) eventPoll(w http.ResponseWriter, r *http.Request) {
	a.writeEventPoll(w, r, http.StatusOK)
}

// voteEventDate is PUT /event-poll/vote {"choice": "feb-9"}: sets or changes
// the viewer's vote, and answers with the poll as GET /event-poll does (409
// once the poll has closed).
func (a *API) voteEventDate(w http.ResponseWriter, r *http.Request) {
	if eventPollClosed(w) {
		return
	}
	var body struct {
		Choice string `json:"choice"`
	}
	if !decode(w, r, &body) {
		return
	}
	known := false
	for _, o := range EventDateOptions {
		known = known || o.ID == body.Choice
	}
	if !known {
		respond.Error(w, http.StatusUnprocessableEntity, "That isn't one of the dates.")
		return
	}
	if err := a.Queries.SetEventDateVote(r.Context(), db.SetEventDateVoteParams{UserID: auth.User(r.Context()).ID, Choice: body.Choice}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	a.writeEventPoll(w, r, http.StatusOK)
}

// retractEventDateVote is DELETE /event-poll/vote: takes back the viewer's
// vote, if they have one, so Home asks them again, and answers with the poll
// as GET /event-poll does (409 once the poll has closed).
func (a *API) retractEventDateVote(w http.ResponseWriter, r *http.Request) {
	if eventPollClosed(w) {
		return
	}
	if err := a.Queries.DeleteEventDateVote(r.Context(), auth.User(r.Context()).ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	a.writeEventPoll(w, r, http.StatusOK)
}

func (a *API) writeEventPoll(w http.ResponseWriter, r *http.Request, status int) {
	ctx := r.Context()
	tally, err := a.Queries.EventDateTally(ctx)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	votes := map[string]int64{}
	for _, t := range tally {
		votes[t.Choice] = t.Votes
	}
	out := eventPollJSON{
		Options:  make([]eventDateOptionJSON, 0, len(EventDateOptions)),
		ClosesAt: EventPollCloses,
		Closed:   !time.Now().Before(EventPollCloses),
	}
	for _, o := range EventDateOptions {
		out.Options = append(out.Options, eventDateOptionJSON{o, votes[o.ID]})
	}
	mine, err := a.Queries.EventDateVote(ctx, auth.User(ctx).ID)
	switch {
	case err == nil:
		out.Mine = &mine
	case !errors.Is(err, pgx.ErrNoRows):
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, status, out)
}

// adminEventPoll is GET /admin/event-poll[?format=csv]: every response, with
// each person's email, the hours they've logged, and the hours they've
// shipped that are approved or still in review, for the admin page's Event
// poll tab or as a CSV.
func (a *API) adminEventPoll(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Queries.EventPollResponses(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	label := map[string]string{}
	for _, o := range EventDateOptions {
		label[o.ID] = o.Label
	}
	labelOf := func(choice string) string {
		if l, ok := label[choice]; ok {
			return l
		}
		return choice
	}
	if r.URL.Query().Get("format") == "csv" {
		out := startCSV(w, "crossroads-event-poll-"+time.Now().In(reviewZone).Format(time.DateOnly)+".csv")
		out.Write([]string{"Name", "Email", "Slack ID", "Vote", "Voted at (Eastern)", "Hours logged", "Hours shipped"})
		for _, row := range rows {
			out.Write(cells(row.Name, row.Email, deref(row.SlackID), labelOf(row.Choice),
				row.VotedAt.In(reviewZone).Format("2006-01-02 15:04"),
				strconv.FormatFloat(float64(row.LoggedSeconds)/3600, 'f', 2, 64),
				strconv.FormatFloat(float64(row.ShippedSeconds)/3600, 'f', 2, 64)))
		}
		out.Flush()
		return
	}
	type responseJSON struct {
		UserID         int64     `json:"user_id"`
		Name           string    `json:"name"`
		Email          string    `json:"email"`
		SlackID        *string   `json:"slack_id"`
		Choice         string    `json:"choice"`
		Label          string    `json:"label"`
		VotedAt        time.Time `json:"voted_at"`
		LoggedSeconds  int64     `json:"logged_seconds"`
		ShippedSeconds int64     `json:"shipped_seconds"`
	}
	responses := make([]responseJSON, 0, len(rows))
	votes := map[string]int64{}
	for _, row := range rows {
		votes[row.Choice]++
		responses = append(responses, responseJSON{row.ID, row.Name, row.Email, row.SlackID, row.Choice, labelOf(row.Choice),
			row.VotedAt, row.LoggedSeconds, row.ShippedSeconds})
	}
	options := make([]eventDateOptionJSON, 0, len(EventDateOptions))
	for _, o := range EventDateOptions {
		options = append(options, eventDateOptionJSON{o, votes[o.ID]})
	}
	respond.JSON(w, http.StatusOK, struct {
		Options   []eventDateOptionJSON `json:"options"`
		Responses []responseJSON        `json:"responses"`
	}{options, responses})
}
