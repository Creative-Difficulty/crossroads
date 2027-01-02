// Package api is the JSON API the frontend uses, mounted at /api. Everything
// in it needs someone signed in, except the few routes Routes adds first.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/cachet"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/github"
	"github.com/scherepi/crossroads-backend/hackatime"
	"github.com/scherepi/crossroads-backend/hca"
	"github.com/scherepi/crossroads-backend/lapse"
	"github.com/scherepi/crossroads-backend/linkcheck"
	"github.com/scherepi/crossroads-backend/respond"
	"github.com/scherepi/crossroads-backend/robert"
	"github.com/scherepi/crossroads-backend/slack"
	"github.com/scherepi/crossroads-backend/unified"
	"github.com/scherepi/crossroads-backend/uploads"
)

type API struct {
	Pool          *pgxpool.Pool
	Queries       *db.Queries
	Hackatime     *hackatime.Client
	Lapse         *lapse.Client  // timelapses (lapse.go); nil says Lapse isn't set up
	HCA           *hca.Client    // for checking verification before purchases
	StampsPerHour int            // paid for each approved hour
	Uploads       *uploads.Store // screenshots and journal pictures; nil turns uploading off
	HoursStart    time.Time      // when Hackatime time starts counting; activity before it isn't shown
	// What onboarding last heard from Hackatime, per Slack ID (onboarding.go).
	hackatimeChecks hackatimeCheckCache
	CommunityGoal   CommunityGoal // the home page's "Repair Bridge" goal
	SaleEnd         time.Time     // until then the shop is on sale (sale.go); zero for no sale
	// The secret Sidekick sends to POST /api/sidekick (sidekick.go). Empty
	// turns the endpoint off.
	SidekickSecret string
	PublicURL      string // the site, for links Sidekick shows reviewers
	// The token scripts/prereview.mjs sends to /api/prereviews (prereview.go).
	// Empty turns those off; reviewers can still use the script signed in.
	PrereviewToken string
	// For the review checks (checks.go). Any of them can be nil, and the
	// checks that need it say they couldn't run.
	GitHub  *github.Client
	Links   linkcheck.Checker
	Unified unified.Lookup // reads the Unified YSWS DB; nil when no token is set
	// Announcements (announcements.go) post to AnnounceChannel with the Slack
	// app's bot. A nil Slack still lets superadmins write drafts.
	Slack           *slack.Client
	AnnounceChannel string
	// The same bot DMs people about their projects as Tickets, Please
	// (dms.go). A channel here gets every DM instead, so a dev build never
	// DMs anyone; empty sends them to the people they're for.
	DMRedirect string
	// Where Tickets, Please posts the top reviewers on Sundays and Wednesdays
	// (reviewleaders.go). Empty turns the post off.
	ReviewChannel string
	// Where Tickets, Please says a profile was reported (profilebox.go).
	// Empty, or no Slack, and reports only show in the admin page.
	ReportsChannel string
	// Tickets, Please adds people new to Crossroads to JoinChannel
	// (#crossroads), and everyone in JoinChannel to each of MemberChannels
	// (#crossroads-station and #crossroads-help) (welcome.go). Empty
	// JoinChannel adds nobody to anything, as on every build but the real
	// site: dev-db has everyone's real Slack IDs.
	JoinChannel    string
	MemberChannels []string
	// Robert, Hack Club's Fraud Squad (robert.go). Nil keeps the fraud check
	// to Crossroads' own fraud reviewers. RobertWebhookSecret checks Robert's
	// webhooks; empty turns the endpoint off.
	Robert              *robert.Client
	RobertWebhookSecret string
	// The landing page's riders (riders.go). Nil Cachet leaves the trains to
	// the team.
	Cachet *cachet.Client
	riders riders
	// HCB, for sending grants as card grants from HCBOrg (hcbgrants.go).
	// Nil on every build but the real site: HCB has no sandbox. HCBTokenKey
	// encrypts its tokens in the database.
	HCB         HCBClient
	HCBOrg      string
	HCBTokenKey []byte
	// Audit records the requests the MCP server's tools make (mcp.go), as
	// main.go records every other request to /api. Nil records nothing.
	Audit func(http.Handler) http.Handler
	// Calls to the MCP server, per access token (mcp.go).
	mcpLimiter mcpLimiter
	// The API's routes, for the MCP server's tools to make requests through
	// (mcpRouter).
	mcpRouterOnce sync.Once
	mcpRouterH    http.Handler
}

func (a *API) Routes() chi.Router {
	r := chi.NewRouter()
	// The landing page asks who's riding its trains before anyone signs in.
	r.Get("/riders", a.listRiders)
	// A JOURNAL.md at a commit a ship pinned (journalmd.go). For reviewers, so
	// nobody else can use up our GitHub rate limit by asking over and over.
	reviewers := auth.RequireRole(db.UserRoleReviewer, db.UserRoleAdmin)
	r.With(reviewers).Get("/journal-md/{sha}", a.getJournalMd)
	r.With(reviewers).Get("/journal-md/{sha}/html", a.getJournalMd)
	// Sidekick signs its requests with a shared secret instead of a session.
	if a.SidekickSecret != "" {
		r.Post("/sidekick", a.sidekick)
	}
	// Robert signs its webhooks with the event's secret (robert.go).
	if a.RobertWebhookSecret != "" {
		r.Post("/robert/webhook", a.robertWebhook)
	}
	if a.PrereviewToken != "" {
		r.With(a.prereviewToken).Get("/prereviews", a.prereviewBatch)
		r.With(a.prereviewToken).Post("/prereviews", a.savePrereviews)
	}
	// Assistants sign in with an access token instead of a session: main.go
	// puts auth.LoadAccessToken in front of everything, and it only lets
	// tokens in here (mcp.go).
	r.Post("/mcp", a.mcp)
	r.Get("/mcp", mcpNotAllowed)
	r.Delete("/mcp", mcpNotAllowed)
	r.Group(func(r chi.Router) { a.signedInRoutes(r) })
	return r
}

func (a *API) signedInRoutes(r chi.Router) {
	r.Use(auth.RequireUser)
	r.Get("/me", a.me)
	r.Patch("/me", a.updateMe)
	r.Put("/me/profile-box", a.setProfileBox) // profilebox.go
	r.Put("/me/corkboard", a.setCorkboard)
	r.Post("/me/profile-public", a.goPublic) // me.go
	r.Get("/onboarding", a.getOnboarding)    // onboarding.go
	r.Post("/onboarding", a.startOnboarding)
	r.Post("/onboarding/finish", a.finishOnboarding)
	r.Get("/hackatime/projects", a.listHackatimeProjects)
	// AI assistants: their access tokens and prompts (assistant.go).
	r.Get("/access-tokens", a.listAccessTokens)
	r.Post("/access-tokens", a.createAccessToken)
	r.Delete("/access-tokens/{tokenID}", a.revokeAccessToken)
	r.Get("/assistant-prompts/{name}", a.assistantPromptRoute)
	// What an assistant asked to do that its owner approves first (assistant_actions.go).
	r.Get("/assistant-actions/{actionID}", a.getAssistantAction)
	r.Post("/assistant-actions/{actionID}/approve", a.approveAssistantAction)
	r.Post("/assistant-actions/{actionID}/decline", a.declineAssistantAction)
	r.Get("/community", a.community)
	if a.Uploads != nil {
		r.Post("/uploads", a.upload)
		r.Delete("/uploads", a.deleteUpload)
	}
	r.Route("/projects", func(r chi.Router) {
		r.Get("/", a.listProjects)
		r.Post("/", a.createProject)
		r.Route("/{projectID}", func(r chi.Router) {
			r.Get("/", a.getProject)
			r.Patch("/", a.updateProject)
			r.Delete("/", a.deleteProject)
			r.Post("/submissions", a.submit)
			r.Post("/submissions/{submissionID}/recount", a.recount)
			r.Get("/timelapses", a.listProjectTimelapses)
			r.Post("/timelapses", a.linkTimelapse)
			r.Delete("/timelapses/{lapseID}", a.unlinkTimelapse)
			r.Post("/journal", a.saveJournalEntry)
			r.Patch("/journal/{entryID}", a.saveJournalEntry)
			r.Delete("/journal/{entryID}", a.deleteJournalEntry)
		})
	})
	// Profiles: anyone's projects, as other people see them (people.go),
	// and the list of everyone, for anyone signed in.
	r.Get("/people", a.listPeople)
	r.Get("/people/random", a.randomPerson)
	r.Get("/people/projects", a.listPublicProjects)
	r.Get("/people/{userID}", a.getPerson)
	r.Post("/people/{userID}/report", a.reportProfile)
	r.Put("/people/{userID}/star", a.starProfile)
	r.Get("/boxes", a.listBoxes)
	r.Post("/boxes/{boxID}/open", a.openBox)
	r.Get("/box-types", a.listBoxTypes)
	r.Get("/derby", a.derby)
	r.Post("/derby/pick", a.pickDerbyReviewer)
	r.Put("/derby/tagline", a.setDerbyTagline)
	r.Get("/special-stamps", a.listSpecialStamps)
	r.Post("/special-stamps/claims", a.claimSpecialStamp)
	r.Post("/special-stamps/{stampID}/placement", a.placeStamp)
	r.Delete("/special-stamps/{stampID}/placement", a.unplaceStamp)
	r.Get("/featured-projects", a.featuredProjects)
	r.Post("/special-stamps/{stampID}/shop-item", a.stickCoupon)
	r.Delete("/special-stamps/{stampID}/shop-item", a.peelCoupon)
	r.Post("/special-stamps/{stampID}/seen", a.seeSpecialStamp)
	r.Get("/shop/items", a.listShopItems)
	r.Get("/emporium/items", a.listEmporiumItems)
	r.Post("/shop/items/{itemID}/orders", a.buy)
	r.Get("/orders", a.listOrders)
	r.Route("/review", func(r chi.Router) {
		r.Use(auth.RequireRole(db.UserRoleReviewer, db.UserRoleAdmin))
		r.Get("/queue", a.reviewQueue)
		r.Get("/stats", a.reviewStats)
		r.Get("/bonuses", a.reviewBonuses)
		r.Get("/hardware-bank", a.hardwareBank)
		r.Post("/hardware-bank/claim", a.claimHardwareBank)
		r.Post("/usage", a.recordUsage)
		r.Get("/reviewer-stats", a.reviewReviewerStats)
		r.Get("/reviews", a.reviewReviewLog)
		r.Get("/insights", a.reviewInsights)
		r.Post("/next", a.claimNext)
		// Being told about new ships, and the ones held for you (offers.go).
		r.Get("/notify", a.reviewNotify)
		r.Put("/notify", a.setReviewNotify)
		r.Post("/offers/{offerID}/accept", a.acceptOffer)
		r.Post("/offers/{offerID}/pass", a.passOffer)
		r.Route("/submissions/{submissionID}", func(r chi.Router) {
			r.Get("/", a.getSubmissionForReview)
			r.Post("/", a.reviewSubmission)
			r.Post("/claim", a.claimSubmission)
			r.Delete("/claim", a.releaseClaim)
			r.Post("/skip", a.skipSubmission)
			r.Post("/comments", a.commentOnSubmission)
			r.Post("/reopen", a.reopenSubmission)
			r.Post("/hard-reject-check", a.checkHardReject)
		})
		r.Get("/hard-rejects", a.hardRejectChecks)
		r.Get("/feedback", a.reviewFeedback) // reviewfeedback.go
		r.Post("/feedback/seen", a.markReviewFeedbackSeen)
		r.Get("/compensation", a.compensation)
		r.Put("/compensation/method", a.setPayMethod)
		r.Post("/compensation/invoices", a.createInvoice)
		r.Get("/compensation/invoices/{invoiceID}", a.getInvoice)
		r.Post("/compensation/invoices/{invoiceID}/cancel", a.cancelInvoice)
		r.Get("/past", a.pastReviews)
		r.Get("/prereviews/prompt", a.prereviewPrompt)
		r.Get("/prereviews/batch", a.prereviewBatch)
		r.Post("/prereviews", a.savePrereviews)
		r.Get("/projects/{projectID}", a.latestShip)
		r.Put("/projects/{projectID}/resubmit-block", a.setResubmitBlock)
		r.Patch("/projects/{projectID}", a.reviewerEditProject)
		r.Post("/projects/{projectID}/excellence", a.awardExcellence)
		r.Delete("/projects/{projectID}/excellence", a.revokeExcellence)
		r.Put("/users/{userID}/note", a.setReviewerNote)
		r.Patch("/users/{userID}/legal-name", a.reviewerSetLegalName)
		r.Delete("/users/{userID}/legal-name", a.reviewerResetLegalName)
		r.Get("/templates", a.listFeedbackTemplates)
		r.Post("/templates", a.createFeedbackTemplate)
		r.Patch("/templates/{templateID}", a.updateFeedbackTemplate)
		r.Delete("/templates/{templateID}", a.deleteFeedbackTemplate)
	})
	r.Route("/admin", func(r chi.Router) {
		r.Use(auth.RequireRole(db.UserRoleAdmin))
		r.Get("/activity", a.adminActivity)
		r.Get("/users", a.adminListUsers)
		r.Get("/profile-reports", a.adminProfileReports)
		r.Post("/profile-reports/resolve", a.adminResolveProfileReports)
		r.Patch("/users/{userID}", a.adminUpdateUser)
		r.Get("/review-settings", a.adminGetReviewSettings)
		r.Get("/reviewer-stats", a.adminReviewerStats)
		r.Get("/reviews", a.adminReviewLog)
		r.Get("/usage", a.adminUsage)
		r.Patch("/review-settings", a.adminUpdateReviewSettings)
		r.Post("/users/{userID}/boxes", a.adminGrantBox)
		r.Post("/users/{userID}/special-stamps", a.adminGrantSpecialStamp)
		r.Post("/users/{userID}/stamp-adjustments", a.adminAdjustStamps)
		r.Get("/role-invites", a.adminListRoleInvites)
		r.Put("/roles-by-email", a.adminSetRoleByEmail)
		r.Delete("/role-invites/{inviteID}", a.adminDeleteRoleInvite)
		r.Get("/special-stamp-types", a.adminListSpecialStampTypes)
		r.Post("/special-stamp-types", a.adminCreateSpecialStampType)
		r.Patch("/special-stamp-types/{typeID}", a.adminUpdateSpecialStampType)
		r.Get("/box-types", a.adminListBoxTypes)
		r.Post("/box-types", a.adminCreateBoxType)
		r.Patch("/box-types/{boxTypeID}", a.adminUpdateBoxType)
		r.Put("/box-types/{boxTypeID}/drops", a.adminSetBoxDrops)
		r.Get("/derby", a.adminDerby)
		r.Put("/derby", a.adminSetDerby)
		r.Get("/milestones", a.adminListMilestones)
		r.Post("/milestones", a.adminCreateMilestone)
		r.Get("/shop-items", a.adminListShopItems)
		r.Post("/shop-items", a.adminCreateShopItem)
		r.Patch("/shop-items/{itemID}", a.adminUpdateShopItem)
		r.Get("/orders", a.adminListOrders)
		r.Patch("/orders/{orderID}", a.adminUpdateOrder)
		// HCB card grants (hcbgrants.go). Connecting HCB and automatic
		// sending are for superadmins; any admin can send a grant by hand.
		r.Get("/hcb", a.adminHCB)
		r.Patch("/hcb/settings", a.adminHCBSettings)
		r.Get("/hcb/connect", a.adminHCBConnect)
		r.Get("/hcb/callback", a.adminHCBCallback)
		r.Delete("/hcb/connection", a.adminHCBDisconnect)
		r.Post("/hcb/grants", a.adminSendHCBGrant)
		r.Post("/hcb/grants/{grantID}/resolve", a.adminResolveHCBGrant)
		r.Get("/hcb/grants/{grantID}/matches", a.adminHCBGrantMatches)
		// Reviewer pay (compensation.go). Nobody can pay themselves.
		r.Get("/reviewer-pay", a.adminReviewerPay)
		r.Get("/reviewer-pay/reviewers/{userID}/compensation", a.adminReviewerCompensation)
		r.Post("/reviewer-pay/tickets", a.adminPayTickets)
		r.Patch("/reviewer-pay/settings", a.adminReviewPaySettings)
		r.Patch("/reviewer-pay/reviewers/{userID}", a.adminUpdateReviewerPay)
		r.Post("/reviewer-pay/reviewers/{userID}/trial", a.adminPassTrial)
		r.Post("/review-invoices/{invoiceID}/paid", a.adminPayInvoice)
		r.Post("/crunch-periods", a.adminCreateCrunch)
		r.Patch("/crunch-periods/{periodID}", a.adminUpdateCrunch)
		r.Delete("/crunch-periods/{periodID}", a.adminDeleteCrunch)
	})
	r.Route("/superadmin", func(r chi.Router) {
		r.Use(auth.RequireRole(db.UserRoleSuperadmin))
		r.Get("/audit-log", a.superadminAuditLog)
		r.Get("/announcements", a.listAnnouncements)
		r.Post("/announcements", a.createAnnouncement)
		r.Post("/announcements/test", a.testAnnouncement)
		r.Route("/announcements/{announcementID}", func(r chi.Router) {
			r.Get("/", a.getAnnouncement)
			r.Patch("/", a.updateAnnouncement)
			r.Delete("/", a.deleteAnnouncement)
			r.Post("/post", a.postAnnouncement)
		})
	})
}

// me is auth.Me plus the stamps paid per approved hour, so prices can be
// shown in hours.
func (a *API) me(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	// Whether the review pages show pre-reviews (prereview.go).
	canPrereview := false
	var unseenFeedback int64 // HQ's, on their reviews (reviewfeedback.go)
	if p := permissionsOf(user); p.any() {
		settings, err := a.Queries.GetReviewSettings(r.Context())
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		canPrereview = canSeePrereviews(user, settings)
		if unseenFeedback, err = a.Queries.CountUnseenReviewFeedback(r.Context(), user.ID); err != nil {
			respond.ServerError(w, r, err)
			return
		}
	}
	// Where uploads are served, so profile boxes can let their pictures in.
	uploadsURL := ""
	if a.Uploads != nil {
		uploadsURL = a.Uploads.URL()
	}
	respond.JSON(w, http.StatusOK, struct {
		auth.MeJSON
		StampsPerHour  int   `json:"stamps_per_hour"`
		CanPrereview   bool  `json:"can_prereview"`
		UnseenFeedback int64 `json:"unseen_feedback"`

		UploadsURL string `json:"uploads_url"`
	}{auth.ToMeJSON(user), a.StampsPerHour, canPrereview, unseenFeedback, uploadsURL})
}

// decode reads a JSON request body into v and rejects fields v doesn't have.
// An empty body is the same as {}. A body that says it's anything but JSON is
// refused: an HTML form on another site can post text/plain that reads as
// JSON, but it can't set the type. If it returns false, it has already
// responded.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct := r.Header.Get("Content-Type"); ct != "" {
		if media, _, err := mime.ParseMediaType(ct); err != nil || media != "application/json" {
			respond.Error(w, http.StatusUnsupportedMediaType, "Send the body as application/json.")
			return false
		}
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		respond.Error(w, http.StatusBadRequest, "Couldn't read that request: "+err.Error())
		return false
	}
	return true
}

// idParam reads an ID from the URL. If it returns false, it has already
// responded.
func idParam(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil {
		respond.Error(w, http.StatusNotFound, "That doesn't exist.")
		return 0, false
	}
	return id, true
}
