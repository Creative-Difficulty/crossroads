package api

// The review pages' routes: the three queues, claiming, the review page, and
// decisions, comments, notes and feedback templates. The rules for each stage
// are in stages.go.

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/github"
	"github.com/scherepi/crossroads-backend/respond"
	"github.com/scherepi/crossroads-backend/unified"
)

// respondProblem answers with err's message if it's a reviewError, and as a
// server error otherwise.
func respondProblem(w http.ResponseWriter, r *http.Request, err error) {
	var p *reviewError
	if errors.As(err, &p) {
		respond.Error(w, p.Status, p.Message)
		return
	}
	respond.ServerError(w, r, err)
}

func toReviewerSubmissionJSON(s db.Submission) submissionJSON {
	out := toSubmissionJSON(s)
	out.Status = string(s.Status) // the real stage, not the participant's view of it
	out.InternalNotes = s.InternalNotes
	out.ReviewerID = s.ReviewerID
	out.Checks = nullableRaw(s.Checks)
	out.FraudReasons = s.FraudReasons
	out.FraudReviewerID = s.FraudReviewerID
	out.FraudReviewedAt = s.FraudReviewedAt
	out.HQReviewerID = s.HqReviewerID
	out.HQReviewedAt = s.HqReviewedAt
	out.OverrideReason = s.OverrideReason
	out.TechnicalFeatures = s.TechnicalFeatures
	out.ReturnedTo = s.ReturnedTo
	return out
}

func nullableRaw(b []byte) json.RawMessage {
	if len(b) == 0 {
		return nil
	}
	return b
}

type personJSON struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type claimJSON struct {
	UserID    int64     `json:"user_id"`
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expires_at"`
	// The ship is being held for them to accept (offers.go); it isn't theirs
	// until they do.
	Offered bool `json:"offered,omitempty"`
}

// activeClaim is the claim on a ship, or nil if there's none or it ran out.
func activeClaim(claimedBy *int64, expires *time.Time, name string) *claimJSON {
	if claimedBy == nil || expires == nil || !expires.After(time.Now()) {
		return nil
	}
	return &claimJSON{UserID: *claimedBy, Name: name, ExpiresAt: *expires}
}

type queueItemJSON struct {
	ID                int64      `json:"id"` // submission ID
	ProjectID         int64      `json:"project_id"`
	ProjectName       string     `json:"project_name"`
	Category          *string    `json:"category"`      // null if its maker hasn't picked one; 'cad' or null for hardware
	RepoLanguage      *string    `json:"repo_language"` // null if GitHub hasn't said
	Hardware          bool       `json:"hardware"`
	UserID            int64      `json:"user_id"`
	UserName          string     `json:"user_name"`  // can be one they chose
	FirstName         string     `json:"first_name"` // legal, from Hack Club Auth: what the Unified YSWS DB gets
	LastName          string     `json:"last_name"`
	SlackID           *string    `json:"slack_id"`
	Status            string     `json:"status"`
	HackatimeProjects []string   `json:"hackatime_projects"`
	NewSeconds        int32      `json:"new_seconds"`
	ApprovedSeconds   *int32     `json:"approved_seconds"`
	SubmittedAt       time.Time  `json:"submitted_at"`
	ReviewedAt        *time.Time `json:"reviewed_at"`
	ReviewerName      *string    `json:"reviewer_name"`
	FraudReasons      []string   `json:"fraud_reasons"`
	OverrideReason    *string    `json:"override_reason"` // set when it's approved for more than Hackatime tracked
	Priority          bool       `json:"priority"`
	// Where its time came from, which can differ from its project's kind
	// after a reviewer moved it: a journal ship, and in JOURNAL.md mode.
	Journal   bool `json:"journal"`
	JournalMd bool `json:"journal_md"`
	// A re-ship of a project approved before, and what its maker says changed.
	Reship      bool       `json:"reship"`
	Changes     *string    `json:"changes"`
	Claim       *claimJSON `json:"claim"`
	Assigning   bool       `json:"assigning,omitempty"`
	SkippedByMe bool       `json:"skipped_by_me"`
	Mine        bool       `json:"mine"` // their own project: they can't review it
	// Sent back by the fraud check or HQ to the reviewer who approved it, to
	// change their review: who to, who by, from which stage, and why.
	Returned *returnedJSON `json:"returned,omitempty"`
}

type returnedJSON struct {
	To   personJSON `json:"to"`
	By   string     `json:"by"`
	From string     `json:"from"` // fraud or hq
	Note string     `json:"note"`
	ToMe bool       `json:"to_me"`
}

type queueCountsJSON struct {
	Review        int64 `json:"review"` // software ships waiting for a reviewer
	Hardware      int64 `json:"hardware"`
	Fraud         int64 `json:"fraud"` // software ships at the fraud check
	HardwareFraud int64 `json:"hardware_fraud"`
	HQ            int64 `json:"hq"`
}

func (a *API) queueCounts(r *http.Request) (queueCountsJSON, error) {
	var counts queueCountsJSON
	rows, err := a.Queries.CountOpenSubmissions(r.Context())
	for _, row := range rows {
		switch {
		case row.Status == db.SubmissionStatusPending && row.Hardware:
			counts.Hardware += row.Count
		case row.Status == db.SubmissionStatusPending:
			counts.Review += row.Count
		case row.Status == db.SubmissionStatusFraudCheck && row.Hardware:
			counts.HardwareFraud += row.Count
		case row.Status == db.SubmissionStatusFraudCheck:
			counts.Fraud += row.Count
		case row.Status == db.SubmissionStatusAwaitingHq:
			counts.HQ += row.Count
		}
	}
	return counts, err
}

// stageParam reads a queue name: "review" (software ships waiting for a
// reviewer), "hardware" (hardware ones), "fraud" (software ships at the fraud
// check), "hardware_fraud" (hardware ones) or "hq". hardware says which kind
// of ship the queue holds, and is nil for HQ's, which holds both. If ok is
// false, it has already responded.
func stageParam(w http.ResponseWriter, name string) (status db.SubmissionStatus, hardware *bool, ok bool) {
	switch name {
	case "", "review":
		return db.SubmissionStatusPending, new(false), true
	case "hardware":
		return db.SubmissionStatusPending, new(true), true
	case "fraud":
		return db.SubmissionStatusFraudCheck, new(false), true
	case "hardware_fraud":
		return db.SubmissionStatusFraudCheck, new(true), true
	case "hq":
		return db.SubmissionStatusAwaitingHq, nil, true
	}
	respond.Error(w, http.StatusUnprocessableEntity, `stage has to be "review", "hardware", "fraud", "hardware_fraud" or "hq".`)
	return "", nil, false
}

// reviewQueue is GET /review/queue?stage=review|hardware|fraud|hq: the ships
// in one queue, priority review first, then oldest first, and how many are in
// each.
func (a *API) reviewQueue(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	status, hardware, ok := stageParam(w, r.URL.Query().Get("stage"))
	if !ok {
		return
	}
	rows, err := a.Queries.ListReviewQueue(r.Context(), db.ListReviewQueueParams{ViewerID: viewer.ID, Status: status, Hardware: hardware})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	counts, err := a.queueCounts(r)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	items := []queueItemJSON{}
	for _, row := range rows {
		claim := activeClaim(row.ClaimedBy, row.ClaimExpiresAt, row.ClaimedByName)
		if claim != nil {
			claim.Offered = row.OnOffer
		}
		items = append(items, queueItemJSON{
			ID:                row.ID,
			ProjectID:         row.ProjectID,
			ProjectName:       row.ProjectName,
			Category:          row.Category,
			RepoLanguage:      nonEmpty(deref(row.RepoLanguage)),
			Hardware:          row.Hardware,
			Journal:           row.Journal,
			JournalMd:         row.JournalCommit != nil,
			UserID:            row.UserID,
			UserName:          row.UserName,
			FirstName:         row.FirstName,
			LastName:          row.LastName,
			SlackID:           row.SlackID,
			Status:            string(row.Status),
			HackatimeProjects: row.HackatimeProjects,
			NewSeconds:        row.NewSeconds,
			ApprovedSeconds:   row.ApprovedSeconds,
			SubmittedAt:       row.SubmittedAt,
			ReviewedAt:        row.ReviewedAt,
			ReviewerName:      nonEmpty(row.ReviewerName),
			FraudReasons:      row.FraudReasons,
			OverrideReason:    row.OverrideReason,
			Priority:          row.Priority,
			Reship:            row.Reship,
			Changes:           row.Changes,
			Claim:             claim,
			Assigning:         row.OnOffer && claim == nil,
			SkippedByMe:       row.Skipped,
			Mine:              row.UserID == viewer.ID,
			Returned:          returned(row, viewer.ID),
		})
	}
	respond.JSON(w, http.StatusOK, struct {
		Counts queueCountsJSON `json:"counts"`
		Items  []queueItemJSON `json:"items"`
	}{counts, items})
}

func returned(row db.ListReviewQueueRow, viewerID int64) *returnedJSON {
	if row.ReturnedTo == nil {
		return nil
	}
	out := &returnedJSON{To: personJSON{ID: *row.ReturnedTo, Name: row.ReturnedToName}, By: row.ReturnedByName,
		Note: deref(row.ReturnedNote), ToMe: *row.ReturnedTo == viewerID}
	if row.ReturnedFrom != "" {
		out.From = stageName(db.SubmissionStatus(row.ReturnedFrom))
	}
	return out
}

// claimNext is POST /review/next {"stage": "review", "categories": ["game"],
// "languages": ["Rust"]}: claims the next ship in a queue (see stageParam)
// and says which, or 204 if there's nothing left. With categories or
// languages, only a ship in one of them ("" for none), unless it's already
// theirs (see ClaimNextSubmission).
func (a *API) claimNext(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	var body struct {
		Stage      string   `json:"stage"`
		Categories []string `json:"categories"`
		Languages  []string `json:"languages"`
	}
	if !decode(w, r, &body) {
		return
	}
	status, hardware, ok := stageParam(w, body.Stage)
	if !ok {
		return
	}
	for _, c := range body.Categories {
		if c != "" && c != cadCategory && !slices.Contains(projectCategories, c) {
			respond.Error(w, http.StatusUnprocessableEntity, "Pick categories from: "+strings.Join(append(projectCategories, cadCategory), ", ")+".")
			return
		}
	}
	perms := permissionsOf(reviewer)
	if !perms.canDecide(status, hardware != nil && *hardware) {
		respond.Error(w, http.StatusForbidden, "You can't decide ships at "+stageLabel(status, hardware != nil && *hardware)+".")
		return
	}
	s, err := a.Queries.ClaimNextSubmission(r.Context(), db.ClaimNextSubmissionParams{
		UserID: &reviewer.ID, Status: status, Hardware: hardware, Categories: body.Categories, Languages: body.Languages,
		CanSoftware: perms.canDecide(status, false), CanHardware: perms.canDecide(status, true),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, struct {
		SubmissionID int64      `json:"submission_id"`
		Claim        *claimJSON `json:"claim"`
	}{s.ID, activeClaim(s.ClaimedBy, s.ClaimExpiresAt, reviewer.Name)})
}

// claimSubmission is POST /review/submissions/{id}/claim: claims a ship, or
// renews the claim, for 30 minutes.
func (a *API) claimSubmission(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	id, ok := idParam(w, r, "submissionID")
	if !ok {
		return
	}
	row, err := a.Queries.GetSubmissionForReview(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That submission doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	switch {
	case row.User.ID == reviewer.ID:
		respond.Error(w, http.StatusForbidden, "You can't review your own project.")
		return
	case !inReview(row.Submission.Status):
		respond.Error(w, http.StatusConflict, "This submission has already been "+string(row.Submission.Status)+".")
		return
	case !permissionsOf(reviewer).canDecide(row.Submission.Status, row.Project.Hardware):
		respond.Error(w, http.StatusForbidden, "You can't decide ships at "+stageLabel(row.Submission.Status, row.Project.Hardware)+".")
		return
	}
	if row.Submission.Offering && row.Submission.Status == db.SubmissionStatusPending {
		// A live hold can only be converted by accepting that exact offer.
		offer, err := a.Queries.GetOpenOfferForUser(r.Context(), reviewer.ID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && offer.SubmissionID != id) {
			respond.Error(w, http.StatusConflict, "This ship is reserved for the reviewers waiting for an offer.")
			return
		}
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		s, err := a.respondToOffer(r.Context(), reviewer, offer.ID, true)
		if err != nil {
			respondProblem(w, r, err)
			return
		}
		respond.JSON(w, http.StatusOK, activeClaim(s.ClaimedBy, s.ClaimExpiresAt, reviewer.Name))
		return
	}
	s, err := a.Queries.ClaimSubmission(r.Context(), db.ClaimSubmissionParams{UserID: &reviewer.ID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		// Someone else holds it, or it was decided a moment ago.
		latest, err := a.Queries.GetSubmissionForReview(r.Context(), id)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if err := checkClaim(r.Context(), a.Queries, latest.Submission, reviewer); err != nil {
			respondProblem(w, r, err)
			return
		}
		respond.Error(w, http.StatusConflict, "That ship just moved on. Reload to see what changed.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, activeClaim(s.ClaimedBy, s.ClaimExpiresAt, reviewer.Name))
}

// A hold uses the claim columns too. An assistant must not be able to
// end it early with release or skip and then claim the ship from the queue.
func (a *API) canReleaseClaim(w http.ResponseWriter, r *http.Request, id int64) bool {
	if auth.Token(r.Context()) == nil {
		return true
	}
	row, err := a.Queries.GetSubmissionForReview(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		return true // preserve the normal release and skip responses
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return false
	}
	if row.Submission.Offering && row.Submission.Status == db.SubmissionStatusPending {
		respond.Error(w, http.StatusForbidden, offerSessionMessage)
		return false
	}
	return true
}

// releaseClaim is DELETE /review/submissions/{id}/claim: lets go of a ship.
// Admins can let go of anyone's claim.
func (a *API) releaseClaim(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	id, ok := idParam(w, r, "submissionID")
	if !ok || !a.canReleaseClaim(w, r, id) {
		return
	}
	if _, err := a.Queries.ReleaseClaim(r.Context(), db.ReleaseClaimParams{
		ID: id, UserID: &reviewer.ID, Anyone: reviewer.Role.IsAdmin(),
	}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// skipSubmission is POST /review/submissions/{id}/skip: lets go of a ship and
// keeps "Next" from handing it to them again for 3 hours.
func (a *API) skipSubmission(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	id, ok := idParam(w, r, "submissionID")
	if !ok || !a.canReleaseClaim(w, r, id) {
		return
	}
	if _, err := a.Queries.ReleaseClaim(r.Context(), db.ReleaseClaimParams{ID: id, UserID: &reviewer.ID}); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	err := a.Queries.SkipSubmission(r.Context(), db.SkipSubmissionParams{UserID: reviewer.ID, SubmissionID: id})
	if db.IsViolation(err, "review_skips_submission_id_fkey") {
		respond.Error(w, http.StatusNotFound, "That submission doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type reviewUserJSON struct {
	ID                  int64   `json:"id"`
	Name                string  `json:"name"`       // can be one they chose
	FirstName           string  `json:"first_name"` // legal, from Hack Club Auth: what the Unified YSWS DB gets
	LastName            string  `json:"last_name"`
	LegalNameCustomized bool    `json:"legal_name_customized"`
	Email               string  `json:"email"`
	SlackID             *string `json:"slack_id"`
	VerificationStatus  string  `json:"verification_status"`
	YSWSEligible        bool    `json:"ysws_eligible"`
	ReviewerNote        *string `json:"reviewer_note"`
	// Whether they're in the Smugglers' Emporium, and why, so an admin can
	// let them in for a project worth it.
	InEmporium   bool    `json:"in_emporium"`
	EmporiumNote *string `json:"emporium_note"`
}

type sharedLinkProjectJSON struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	RepoURL   *string `json:"repo_url"`
	DemoURL   *string `json:"demo_url"`
	UserID    int64   `json:"user_id"`
	UserName  string  `json:"user_name"`
	FirstName string  `json:"first_name"` // legal, from Hack Club Auth (see reviewUserJSON)
	LastName  string  `json:"last_name"`
}

type reviewHackatimeJSON struct {
	// Time since the event started on the submission's Hackatime projects,
	// as of now rather than when it was submitted.
	Seconds   int                    `json:"seconds"`
	Projects  []hackatimeProjectJSON `json:"projects"`
	Convicted bool                   `json:"convicted"`
	// The part of Seconds Hackatime logged as AI coding. Nil when Hackatime
	// couldn't say.
	AISeconds *int `json:"ai_seconds"`
}

// shipEventJSON is one thing on a project's timeline, as reviewers see it.
type shipEventJSON struct {
	ID           int64       `json:"id"`
	SubmissionID int64       `json:"submission_id"`
	Kind         string      `json:"kind"`
	Stage        string      `json:"stage"` // the ship's status when it happened
	Actor        *personJSON `json:"actor"` // null for automatic events
	Seconds      *int32      `json:"seconds"`
	Message      *string     `json:"message"`  // what the participant sees
	Internal     *string     `json:"internal"` // reviewers only
	// Why this approval was lower than what came in, if it was.
	DeflationReason *string `json:"deflation_reason"`
	// A hard reject: the project can't be shipped again.
	BlocksResubmit bool `json:"blocks_resubmit"`
	// Whoever did it is an admin or superadmin, so the review page makes
	// their notes stand out.
	ByAdmin bool `json:"by_admin"`
	// Robert, Hack Club's Fraud Squad, did it (robert.go). Its actor is
	// named, with no ID.
	Robert    bool       `json:"robert"`
	CreatedAt time.Time  `json:"created_at"`
	EditedAt  *time.Time `json:"edited_at"`
}

func toShipEventJSON(row db.ListProjectShipEventsRow) shipEventJSON {
	e := row.ShipEvent
	out := shipEventJSON{
		ID: e.ID, SubmissionID: e.SubmissionID, Kind: string(e.Kind), Stage: string(e.Stage),
		Seconds: e.Seconds, Message: e.Message, Internal: e.Internal, DeflationReason: e.DeflationReason,
		BlocksResubmit: e.BlocksResubmit, ByAdmin: row.ByAdmin, CreatedAt: e.CreatedAt, EditedAt: e.EditedAt,
	}
	switch {
	case e.ActorID != nil:
		out.Actor = &personJSON{ID: *e.ActorID, Name: *row.ActorName}
	case e.Robert:
		out.Actor, out.Robert = &personJSON{Name: robertName}, true
	}
	return out
}

// latestShip is GET /review/projects/{id}: the project's latest ship, at
// whatever stage it's at. A project's own page (/projects/{id}) is only its
// owner's, so that's where the links people send point; this is how a
// reviewer who opens one gets taken to its review page instead.
func (a *API) latestShip(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "projectID")
	if !ok {
		return
	}
	_, err := a.Queries.GetAnyProject(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That project doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	submissions, err := a.Queries.ListSubmissions(r.Context(), id)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	if len(submissions) == 0 {
		respond.Error(w, http.StatusNotFound, "That project hasn't been shipped yet, so there's nothing to review.")
		return
	}
	respond.JSON(w, http.StatusOK, struct {
		SubmissionID int64 `json:"submission_id"`
	}{submissions[0].ID})
}

// getSubmissionForReview shows a reviewer everything about a ship: the
// project and its earlier ships, its whole timeline, who made it, what
// Hackatime says now, the automatic checks, and who's holding it.
func (a *API) getSubmissionForReview(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	id, ok := idParam(w, r, "submissionID")
	if !ok {
		return
	}
	row, err := a.Queries.GetSubmissionForReview(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That submission doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	links, err := a.Queries.ListProjectHackatimeLinks(r.Context(), row.Project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	submissions, err := a.Queries.ListSubmissions(r.Context(), row.Project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	project := toProjectJSON(row.Project, links, submissions)
	for i, s := range submissions {
		project.Submissions[i] = toReviewerSubmissionJSON(s)
	}
	settings, err := a.Queries.GetReviewSettings(r.Context())
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	// The evidence is everything that asks an outside service: Hackatime,
	// GitHub, the two links and the Unified YSWS DB. They're asked together,
	// but the answer still waits for the slowest. ?evidence=0 leaves it all
	// out, for the review page to show the ship at once and fill the evidence
	// in when it comes, and to reload after a comment or a claim, which
	// change none of it.
	var (
		report    checkReport
		person    *unified.Person
		personErr string
	)
	if r.URL.Query().Get("evidence") != "0" {
		// Their history in the Unified YSWS DB, while the checks run.
		var personTook time.Duration
		personed := make(chan struct{})
		go func() {
			defer close(personed)
			if a.Unified == nil {
				return
			}
			start := time.Now()
			p, err := a.Unified.FindByPerson(r.Context(), row.User.Email, deref(row.User.SlackID))
			personTook = time.Since(start)
			if err != nil {
				personErr = "Couldn't search the Unified YSWS DB: " + err.Error()
				return
			}
			person = &p
		}()
		report, err = a.runChecks(r.Context(), row, settings)
		<-personed
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		if a.Unified != nil {
			report.Timings["unified-person"] = personTook
		}
		w.Header().Set("Server-Timing", serverTiming(report.Timings))
	}
	// A ship of journal time's entries: the database's, so they come without
	// the evidence too.
	var journal []journalEntryJSON
	if row.Submission.Journal {
		if journal, err = a.submissionJournal(r.Context(), row.Submission.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	// A JOURNAL.md mode ship's pinned commit, and the last ship's before it,
	// which the review page reads with GET /api/journal-md/{sha}.
	var journalMd *reviewJournalMdJSON
	if s := row.Submission; s.JournalCommit != nil {
		journalMd = &reviewJournalMdJSON{Repo: deref(s.JournalRepo), Commit: *s.JournalCommit, FraudCheckOver: settings.LargeShipSeconds}
		// submissions are newest first.
		if i := slices.IndexFunc(submissions, func(e db.Submission) bool {
			return e.ID < s.ID && e.Status == db.SubmissionStatusApproved && e.JournalCommit != nil
		}); i >= 0 {
			journalMd.Last = &reviewJournalMdShipJSON{Commit: *submissions[i].JournalCommit, SubmittedAt: submissions[i].SubmittedAt}
		}
	}
	// The pre-review, for those who can see them (prereview.go).
	var pre *prereviewJSON
	seePrereviews := canSeePrereviews(viewer, settings)
	if seePrereviews {
		if pre, err = a.shipPrereview(r.Context(), row.Submission.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	eventRows, err := a.Queries.ListProjectShipEvents(r.Context(), row.Project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	events := []shipEventJSON{}
	for _, e := range eventRows {
		events = append(events, toShipEventJSON(e))
	}
	preview, err := a.unifiedPreview(r.Context(), row, eventRows, submissions)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	s := row.Submission
	var claim *claimJSON
	if s.ClaimedBy != nil {
		holder, err := a.Queries.GetUser(r.Context(), *s.ClaimedBy)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		claim = activeClaim(s.ClaimedBy, s.ClaimExpiresAt, holder.Name)
		if claim != nil {
			claim.Offered = s.Offering && s.Status == db.SubmissionStatusPending
		}
	}

	block, err := a.resubmitBlock(r, row.Project)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	excellence, err := a.projectExcellence(r, a.Queries, row.Project.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	robertState, err := a.shipRobert(r.Context(), s.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	// Whether the viewer can decide it right now, and if not, why.
	var cantDecide string
	switch {
	case !inReview(s.Status):
		cantDecide = "It's been " + string(s.Status) + "."
	case row.User.ID == viewer.ID:
		cantDecide = "It's your own project."
	case !permissionsOf(viewer).canDecide(s.Status, row.Project.Hardware):
		cantDecide = "You can't decide ships at " + stageLabel(s.Status, row.Project.Hardware) + "."
	case s.Offering && s.Status == db.SubmissionStatusPending && claim == nil:
		cantDecide = assigningMessage
	case claim != nil && claim.UserID != viewer.ID:
		cantDecide = claim.Name + " is reviewing this right now."
	}

	respond.JSON(w, http.StatusOK, struct {
		Submission submissionJSON `json:"submission"`
		Stage      string         `json:"stage"` // review, fraud or hq; empty once it's decided
		Project    projectJSON    `json:"project"`
		// Who stopped the project being shipped again (a hard reject), and
		// why; null when it can be.
		ResubmitBlock *resubmitBlockJSON `json:"resubmit_block"`
		User          reviewUserJSON     `json:"user"`
		Events        []shipEventJSON    `json:"events"` // the project's timeline, oldest first
		Checks        []check            `json:"checks"` // run just now
		// Other projects, anyone's, with the same repo or demo link: a sign
		// of a copied project, or one project split up to be paid twice.
		ProjectsSharingLinks []sharedLinkProjectJSON `json:"projects_sharing_links"`
		Hackatime            *reviewHackatimeJSON    `json:"hackatime"`
		HackatimeError       string                  `json:"hackatime_error,omitempty"`
		// The project's Lapse timelapses (lapse.go).
		Lapse *lapseReportJSON `json:"lapse"`
		// A hardware project's design files and bill of materials
		// (hardwarechecks.go); null for software, and when GitHub couldn't say.
		Hardware *hardwareReportJSON `json:"hardware"`
		// The repo on GitHub, and its commits during this ship; null when the
		// repo isn't on GitHub, or GitHub couldn't be asked (GitHubError).
		GitHub      *github.Report `json:"github"`
		GitHubError string         `json:"github_error,omitempty"`
		// This project in the Unified YSWS DB under other programs; null when
		// the Unified YSWS DB isn't being searched.
		UnifiedRecords []unified.Record `json:"unified_records"`
		// The person's own history in the Unified YSWS DB: their YSWS
		// Authors row and every project a program approved for them. Null
		// when the Unified YSWS DB isn't being searched.
		UnifiedPerson      *unified.Person `json:"unified_person"`
		UnifiedPersonError string          `json:"unified_person_error,omitempty"`
		// Hackatime time and commits per day since WindowStart: the last
		// approved ship, or the event's start. Daily totals, never heartbeats.
		Days []dayJSON `json:"days"`
		// Hackatime's time between commits, by SHA, and after the last one
		// (checkReport.CommitSeconds); null when unknown.
		CommitSeconds   map[string]int `json:"commit_seconds"`
		AfterLastCommit *int           `json:"after_last_commit_seconds"`
		CommitTimeError string         `json:"commit_time_error,omitempty"`
		WindowStart     time.Time      `json:"window_start"`
		// Telescreen (telescreen.hackclub.com, HQ's fraud tool): the person,
		// and their time on this ship's Hackatime projects.
		TelescreenURL          string         `json:"telescreen_url,omitempty"`
		Prereview              *prereviewJSON `json:"prereview"` // the pre-review (prereview.go), or null
		PrereviewsVisible      bool           `json:"prereviews_visible"`
		TelescreenHackatimeURL string         `json:"telescreen_hackatime_url,omitempty"`
		// What the Airtable sync will send to the Unified YSWS DB; null until
		// a reviewer approves it.
		UnifiedPreview *unifiedPreviewJSON `json:"unified_preview"`
		// Where it stands with Robert, Hack Club's Fraud Squad (robert.go);
		// null if it's never been sent.
		Robert *robertJSON `json:"robert"`
		Claim  *claimJSON  `json:"claim"`
		// The project's Stamp of Excellence (featured.go); null if it has none.
		Excellence       *excellenceJSON `json:"excellence"`
		CanDecide        bool            `json:"can_decide"`
		CantDecideReason string          `json:"cant_decide_reason,omitempty"`
		// A ship of journal time's entries, oldest first; omitted for a
		// ship of Hackatime time.
		Journal []journalEntryJSON `json:"journal,omitempty"`
		// A JOURNAL.md mode ship's JOURNAL.md; omitted for any other.
		JournalMd *reviewJournalMdJSON `json:"journal_md,omitempty"`
	}{
		Submission:    toReviewerSubmissionJSON(s),
		Stage:         stageName(s.Status),
		Project:       project,
		ResubmitBlock: block,
		User: reviewUserJSON{
			ID: row.User.ID, Name: row.User.Name, FirstName: row.User.FirstName, LastName: row.User.LastName,
			LegalNameCustomized: row.User.LegalNameCustomized,
			Email:               row.User.Email, SlackID: row.User.SlackID,
			VerificationStatus: row.User.VerificationStatus, YSWSEligible: row.User.YswsEligible, ReviewerNote: row.User.ReviewerNote,
			InEmporium: row.User.InEmporium(), EmporiumNote: row.User.EmporiumNote,
		},
		Events:                 events,
		Checks:                 report.Checks,
		ProjectsSharingLinks:   report.SharedLinks,
		Hackatime:              report.Hackatime,
		HackatimeError:         report.HackatimeError,
		Lapse:                  report.Lapse,
		Hardware:               report.Hardware,
		GitHub:                 report.GitHub,
		GitHubError:            report.GitHubError,
		UnifiedRecords:         report.Unified,
		UnifiedPerson:          person,
		UnifiedPersonError:     personErr,
		Days:                   report.Days,
		CommitSeconds:          report.CommitSeconds,
		AfterLastCommit:        report.AfterLastCommit,
		CommitTimeError:        report.CommitTimeError,
		WindowStart:            report.WindowStart,
		TelescreenURL:          telescreenSubjectURL(row.User.SlackID),
		Prereview:              pre,
		PrereviewsVisible:      seePrereviews,
		TelescreenHackatimeURL: telescreenHackatimeURL(report.HackatimeUserID, s.HackatimeProjects),
		UnifiedPreview:         preview,
		Robert:                 robertState,
		Journal:                journal,
		JournalMd:              journalMd,
		Claim:                  claim,
		Excellence:             excellence,
		CanDecide:              cantDecide == "",
		CantDecideReason:       cantDecide,
	})
}

// reviewJournalMdJSON is where a JOURNAL.md mode ship's JOURNAL.md is: its
// repo and the commit it pinned, and the last ship of the project before it
// that pinned one, to compare with (null if there's none, so all of it is
// new). Read each with GET /api/journal-md/{commit}.
type reviewJournalMdJSON struct {
	Repo   string                   `json:"repo"`
	Commit string                   `json:"commit"`
	Last   *reviewJournalMdShipJSON `json:"last"`
	// Approved for more seconds than this, it goes to the fraud check.
	FraudCheckOver int32 `json:"fraud_check_over"`
}

type reviewJournalMdShipJSON struct {
	Commit      string    `json:"commit"`
	SubmittedAt time.Time `json:"submitted_at"`
}

// serverTiming writes how long each outside service took as a Server-Timing
// header, slowest first, which browsers show in the network panel: the way to
// see what a slow review page was waiting for.
func serverTiming(timings map[string]time.Duration) string {
	names := slices.SortedFunc(maps.Keys(timings), func(x, y string) int {
		return cmp.Or(cmp.Compare(timings[y], timings[x]), strings.Compare(x, y))
	})
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = fmt.Sprintf("%s;dur=%.0f", name, float64(timings[name].Microseconds())/1000)
	}
	return strings.Join(parts, ", ")
}

// reviewSubmission is POST /review/submissions/{id}: a decision at whatever
// stage the ship is at (see decision in stages.go).
func (a *API) reviewSubmission(w http.ResponseWriter, r *http.Request) {
	reviewer := auth.User(r.Context())
	id, ok := idParam(w, r, "submissionID")
	if !ok {
		return
	}
	var d decision
	if !decode(w, r, &d) {
		return
	}
	out, err := a.decide(r.Context(), reviewer, id, d, permissionsOf(reviewer))
	if err != nil {
		respondProblem(w, r, err)
		return
	}
	// The ship that takes the hardware queue under the bank's line unlocks it.
	a.UnlockHardwareBanks(r.Context())
	boxes := []boxJSON{}
	for _, b := range out.Boxes {
		boxes = append(boxes, toBoxJSON(b, nil))
	}
	respond.JSON(w, http.StatusOK, struct {
		Submission   submissionJSON `json:"submission"`
		StampsPaid   int64          `json:"stamps_paid"`
		Forfeited    int64          `json:"stamps_forfeited"`
		BoxesGranted []boxJSON      `json:"boxes_granted"`
	}{toReviewerSubmissionJSON(out.Submission), out.StampsPaid, out.StampsForfeited, boxes})
}

// commentOnSubmission is POST /review/submissions/{id}/comments
// {"message": "...", "internal": true}.
func (a *API) commentOnSubmission(w http.ResponseWriter, r *http.Request) {
	author := auth.User(r.Context())
	id, ok := idParam(w, r, "submissionID")
	if !ok {
		return
	}
	var body struct {
		Message  string `json:"message"`
		Internal bool   `json:"internal"`
	}
	if !decode(w, r, &body) {
		return
	}
	e, err := a.addComment(r.Context(), author, id, body.Message, body.Internal)
	if err != nil {
		respondProblem(w, r, err)
		return
	}
	respond.JSON(w, http.StatusCreated, toShipEventJSON(db.ListProjectShipEventsRow{ShipEvent: e, ActorName: &author.Name}))
}

// setReviewerNote is PUT /review/users/{id}/note {"note": "..."}: the note
// about a person that reviewers see on all their ships. "" clears it.
func (a *API) setReviewerNote(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r, "userID")
	if !ok {
		return
	}
	var body struct {
		Note string `json:"note"`
	}
	if !decode(w, r, &body) {
		return
	}
	body.Note = strings.TrimSpace(body.Note)
	if len(body.Note) > 5000 {
		respond.Error(w, http.StatusUnprocessableEntity, "Keep the note under 5,000 characters.")
		return
	}
	user, err := a.Queries.SetReviewerNote(r.Context(), db.SetReviewerNoteParams{ID: id, ReviewerNote: nonEmpty(body.Note)})
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "That user doesn't exist.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, struct {
		Note *string `json:"note"`
	}{user.ReviewerNote})
}

// stampsFor is how many stamps a running total of approved time is worth.
func (a *API) stampsFor(approvedSeconds int64) int64 {
	return approvedSeconds * int64(a.StampsPerHour) / 3600
}

func nonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

const telescreen = "https://telescreen.hackclub.com"

// telescreenSubjectURL is the person's page on Telescreen, by Slack ID.
func telescreenSubjectURL(slackID *string) string {
	if slackID == nil || *slackID == "" {
		return ""
	}
	return telescreen + "/subjects/" + url.PathEscape(*slackID)
}

// telescreenHackatimeURL opens Telescreen's Hackatime overview on the
// given projects, by Hackatime account number, like Ari's "Audit in
// Telescreen". Project names can't contain commas (hackatime.Stats).
func telescreenHackatimeURL(userID string, projects []string) string {
	if userID == "" || len(projects) == 0 {
		return ""
	}
	escaped := make([]string, len(projects))
	for i, p := range projects {
		escaped[i] = strings.ReplaceAll(url.QueryEscape(p), "+", "%20")
	}
	return telescreen + "/workbench/hackatime/overview?u=" + url.QueryEscape(userID) + "&p=" + strings.Join(escaped, ",")
}
