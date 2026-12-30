package api

// HQ's feedback for reviewers. HQ writes it with its decision on a ship
// (reviewer_feedback, stages.go), for the reviewer who approved it. It goes
// on the ship's timeline for every reviewer to see, in that reviewer's list
// on /review, and to them in a DM from Tickets, Please unless they've turned
// those off (feedback_dms_enabled).

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

type reviewFeedbackJSON struct {
	ID           int64  `json:"id"`
	SubmissionID int64  `json:"submission_id"`
	ProjectName  string `json:"project_name"`
	By           string `json:"by"`       // who at HQ wrote it
	Decision     string `json:"decision"` // what HQ decided: final_approval or rejection
	Feedback     string `json:"feedback"`
	// The review it's about, as the reviewer wrote it.
	TechnicalFeatures *string   `json:"technical_features"`
	Justification     *string   `json:"justification"`
	MakerFeedback     *string   `json:"maker_feedback"`
	CreatedAt         time.Time `json:"created_at"`
	Seen              bool      `json:"seen"`
}

// reviewFeedback is GET /review/feedback: the viewer's own, latest first.
// Looking doesn't mark it seen; markReviewFeedbackSeen does.
func (a *API) reviewFeedback(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Queries.ListReviewFeedback(r.Context(), auth.User(r.Context()).ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := []reviewFeedbackJSON{}
	for _, row := range rows {
		f := row.ReviewFeedback
		out = append(out, reviewFeedbackJSON{ID: f.ID, SubmissionID: f.SubmissionID, ProjectName: row.ProjectName,
			By: row.ByName, Decision: string(row.Decision), Feedback: f.Feedback, TechnicalFeatures: f.TechnicalFeatures,
			Justification: f.Justification, MakerFeedback: f.MakerFeedback, CreatedAt: f.CreatedAt, Seen: f.SeenAt != nil})
	}
	respond.JSON(w, http.StatusOK, out)
}

// markReviewFeedbackSeen is POST /review/feedback/seen {"up_to": 12}: the
// viewer has seen their feedback up to that one.
func (a *API) markReviewFeedbackSeen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UpTo int64 `json:"up_to"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.UpTo <= 0 {
		respond.Error(w, http.StatusUnprocessableEntity, "up_to has to be the id of the latest feedback you've seen.")
		return
	}
	if err := a.Queries.MarkReviewFeedbackSeen(r.Context(), db.MarkReviewFeedbackSeenParams{
		ReviewerID: auth.User(r.Context()).ID, UpTo: body.UpTo}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addReviewFeedback records feedback on reviewed, the ship as its reviewer
// left it, given with HQ's decision event, and DMs them.
func (a *API) addReviewFeedback(ctx context.Context, q *db.Queries, project db.Project, reviewed db.Submission, event db.ShipEvent, by, feedback string) error {
	if err := q.AddReviewFeedback(ctx, db.AddReviewFeedbackParams{
		ShipEventID: event.ID, SubmissionID: reviewed.ID, ReviewerID: *reviewed.ReviewerID, Feedback: feedback,
		TechnicalFeatures: reviewed.TechnicalFeatures, Justification: reviewed.InternalNotes, MakerFeedback: reviewed.Feedback,
	}); err != nil {
		return err
	}
	return addReviewerDM(ctx, q, project, reviewed, db.ProjectDmKindReviewFeedback,
		fmt.Sprintf(":memo: %s left you feedback on your review of %s:\n%s\n\n%s",
			slackEscape(by), a.reviewLink(project, reviewed.ID), quoted(feedback), a.reviewText(reviewed)))
}

// addSentBackDM tells the reviewer of reviewed that by sent it back for them
// to change, and why.
func (a *API) addSentBackDM(ctx context.Context, q *db.Queries, project db.Project, reviewed db.Submission, by, why string) error {
	return addReviewerDM(ctx, q, project, reviewed, db.ProjectDmKindReviewSentBack,
		fmt.Sprintf(":leftwards_arrow_with_hook: %s sent your review of %s back for you to change:\n%s\n\n%s",
			slackEscape(by), a.reviewLink(project, reviewed.ID), quoted(why), a.reviewText(reviewed)))
}

// addReviewerDM writes a DM to the reviewer who approved the ship, rather
// than to its owner as addProjectDM does.
func addReviewerDM(ctx context.Context, q *db.Queries, project db.Project, s db.Submission, kind db.ProjectDmKind, text string) error {
	_, err := q.AddProjectDM(ctx, db.AddProjectDMParams{
		UserID: *s.ReviewerID, ProjectID: &project.ID, SubmissionID: &s.ID, Kind: kind, Text: text,
	})
	return err
}

// reviewText is what a reviewer wrote about a ship, then a link to it.
func (a *API) reviewText(s db.Submission) string {
	var b strings.Builder
	for _, part := range []struct {
		label string
		text  *string
	}{
		{"Technical features", s.TechnicalFeatures},
		{"Justification", s.InternalNotes},
		{"Feedback for the maker", s.Feedback},
	} {
		if text := deref(part.text); text != "" {
			fmt.Fprintf(&b, "*%s*\n%s\n\n", part.label, quoted(text))
		}
	}
	review := ""
	if b.Len() > 0 {
		review = "Your review:\n" + b.String()
	}
	return review + fmt.Sprintf("<%s|Open the review>", a.reviewURL(s.ID))
}

func (a *API) reviewURL(submissionID int64) string {
	return fmt.Sprintf("%s/review/%d", strings.TrimSuffix(a.PublicURL, "/"), submissionID)
}

// reviewLink is the project's name in bold, linking to its review page.
func (a *API) reviewLink(p db.Project, submissionID int64) string {
	return fmt.Sprintf("*<%s|%s>*", a.reviewURL(submissionID), slackEscape(p.Name))
}
