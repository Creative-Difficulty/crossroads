package api

// Which of the API's routes are MCP tools, and how. mcp_routes_gen.go (go run
// ./api/mcpgen) lists every route with the body and query parameters its
// handler reads; each one is named here, as a tool or with why it isn't, and
// TestMCPCatalogCoversRoutes fails when a route is added without that.
//
// A tool's arguments are its route's path parameters ({projectID} is
// project_id), its query parameters, and its body's fields, so they always
// match what the handler decodes. The tool runs by making that request through
// the API's own router (mcpRequest), as the token's owner: the route's role
// check, the handler's own rules, and the audit log all apply exactly as when
// they click the button on the site.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/scherepi/crossroads-backend/auth"
)

// mcpRoute is a route Routes serves, as mcpgen found it.
type mcpRoute struct {
	Method, Pattern, Handler string
	Query                    []string // the query parameters its handler reads
	Body                     string   // a JSON Schema for its body, or "" for none
}

// mcpEntry says what a route is to the MCP server.
type mcpEntry struct {
	tool  string // the tool's name; "" if it isn't one
	scope string
	desc  string
	// confirm makes the tool need confirmed_by_user: true, for anything that
	// spends, can't be undone, or acts on other people. A staff tool that
	// does (approve, set by buildRouteTool) goes further: the person approves
	// it on the site, where the assistant can't do it for them.
	confirm bool
	approve bool
	// fields adds to (or, with nil, takes away) the schema of an argument:
	// descriptions, enums, query parameters mcpgen couldn't see.
	fields map[string]map[string]any
	// required arguments, past the path parameters, which always are.
	required []string
	// bodyKey is the argument a body that isn't a JSON object goes in.
	bodyKey string

	why string // when it isn't a tool, why not
}

// Reasons routes aren't tools.
const (
	notSignedIn   = "not a signed-in person's route: another service calls it with its own secret"
	handWritten   = "a hand-written tool in mcp.go covers it"
	browserOnly   = "browser only"
	tokenSafety   = "access tokens can't see or make access tokens"
	journalOnSite = "a journal is its maker's own account of their work, so it's written on the site"
	uiBookkeeping = "the site's own bookkeeping, not something a person does"
)

var (
	confirmProperty = map[string]any{"type": "boolean", "const": true,
		"description": "True only once the person has said yes to exactly this, in this conversation, after you showed them what it will do."}
	hideField = map[string]any(nil)
	dateRange = map[string]map[string]any{
		"from":   {"type": "string", "format": "date", "description": "First day, YYYY-MM-DD (US Eastern). Leave out both for this week."},
		"to":     {"type": "string", "format": "date", "description": "Last day, YYYY-MM-DD, included."},
		"format": hideField,
	}
)

func with(base map[string]map[string]any, more map[string]map[string]any) map[string]map[string]any {
	out := maps.Clone(base)
	maps.Copy(out, more)
	return out
}

var mcpCatalog = map[string]mcpEntry{
	// Not tools.
	"GET /api/riders":                                {why: "the landing page's, for people who aren't signed in"},
	"POST /api/sidekick":                             {why: notSignedIn},
	"POST /api/robert/webhook":                       {why: notSignedIn},
	"GET /api/prereviews":                            {why: notSignedIn},
	"POST /api/prereviews":                           {why: notSignedIn},
	"POST /api/mcp":                                  {why: "the MCP server itself"},
	"GET /api/assistant-actions/{actionID}":          {why: "approving what an assistant asked is for its owner, on the site; get_assistant_action is the assistant's view"},
	"POST /api/assistant-actions/{actionID}/approve": {why: "approving what an assistant asked is for its owner, on the site"},
	"POST /api/assistant-actions/{actionID}/decline": {why: "deciding what an assistant asked is for its owner, on the site"},
	"POST /api/review/feedback/seen":                 {why: "it means the reviewer has read it themselves, on the site"},
	"GET /api/me":                                    {why: handWritten + " (whoami)"},
	"GET /api/hackatime/projects":                    {why: handWritten},
	"GET /api/projects":                              {why: handWritten},
	"POST /api/projects":                             {why: handWritten},
	"GET /api/projects/{projectID}":                  {why: handWritten},
	"PATCH /api/projects/{projectID}":                {why: handWritten},
	"POST /api/projects/{projectID}/submissions":     {why: handWritten + " (ship_project)"},
	"GET /api/access-tokens":                         {why: tokenSafety},
	"POST /api/access-tokens":                        {why: tokenSafety},
	"DELETE /api/access-tokens/{tokenID}":            {why: tokenSafety},
	"GET /api/assistant-prompts/{name}":              {why: "the server's prompts (prompts/get) are the same text"},
	"POST /api/uploads":                              {why: "uploads are files, not JSON; link a public image instead"},
	"DELETE /api/uploads":                            {why: "the journal editor's: it deletes files uploaded there"},
	"GET /api/journal-md/{sha}":                      {why: "a file in a public GitHub repo, which the review page reads"},
	"GET /api/journal-md/{sha}/html":                 {why: "a file in a public GitHub repo, which the review page reads"},
	"GET /api/people/random":                         {why: uiBookkeeping},
	"GET /api/onboarding":                            {why: uiBookkeeping},
	"POST /api/onboarding":                           {why: "getting started is for the person themselves, on the site"},
	"POST /api/onboarding/finish":                    {why: uiBookkeeping},
	"POST /api/special-stamps/{stampID}/seen":        {why: uiBookkeeping},
	"GET /api/review/notify":                         {why: browserOnly + " (keeps the reviewer in the waiting list)"},
	"PUT /api/review/notify":                         {why: browserOnly + " (the reviewer chooses when to wait)"},
	"POST /api/review/offers/{offerID}/accept":       {why: browserOnly + " (the reviewer must accept in person)"},
	"POST /api/review/offers/{offerID}/pass":         {why: browserOnly + " (the reviewer answers offers in person)"},
	"POST /api/review/usage":                         {why: uiBookkeeping},
	"GET /api/review/prereviews/batch":               {why: "for scripts/prereview.mjs; review_get_prereview_prompt is the same for an assistant"},
	"GET /api/admin/hcb/connect":                     {why: browserOnly + ": connecting HCB is a sign-in on HCB's site"},
	"GET /api/admin/hcb/callback":                    {why: browserOnly + ": where HCB sends the browser back"},
	"DELETE /api/admin/hcb/connection":               {why: browserOnly + ": connecting and disconnecting HCB stays with a person on the site"},

	// Projects, past what mcp.go's tools do.
	"DELETE /api/projects/{projectID}":                   {why: "deleting a project stays on the site: a token made for editing projects shouldn't be able to"},
	"POST /api/projects/{projectID}/journal":             {why: journalOnSite},
	"PATCH /api/projects/{projectID}/journal/{entryID}":  {why: journalOnSite},
	"DELETE /api/projects/{projectID}/journal/{entryID}": {why: journalOnSite},
	"POST /api/projects/{projectID}/submissions/{submissionID}/recount": {tool: "recount_ship", scope: auth.ScopeShip,
		desc: "Adds the time tracked on Hackatime, or written up in its journal, since shipping to a ship that's still waiting for its first review. It keeps its place in the queue."},
	"GET /api/projects/{projectID}/timelapses": {tool: "list_project_timelapses", scope: auth.ScopeRead,
		desc: "The project's Lapse timelapses as reviewers will find them: public ones on its Hackatime projects, and the ones linked to it. Their time counts through Hackatime, not on top of it."},
	"POST /api/projects/{projectID}/timelapses": {tool: "link_project_timelapse", scope: auth.ScopeWrite,
		desc:   "Links one of the participant's own Lapse timelapses (a lapse.hackclub.com/timelapse/... link, public or unlisted) to the project, so reviewers can watch it. Each timelapse can back one project.",
		fields: map[string]map[string]any{"link": {"description": "The timelapse's Lapse link, or its ID."}}},
	"DELETE /api/projects/{projectID}/timelapses/{lapseID}": {tool: "unlink_project_timelapse", scope: auth.ScopeWrite,
		desc: "Unlinks a Lapse timelapse from the project. Not while a ship of it is being reviewed."},

	// The participant's account: reading.
	"GET /api/community":         {tool: "get_community_goal", scope: auth.ScopeAccountRead, desc: "The community goal: hours everyone has shipped so far, toward the target."},
	"GET /api/featured-projects": {tool: "list_featured_projects", scope: auth.ScopeAccountRead, desc: "The featured projects on the home page's train, in order."},
	"GET /api/people":            {tool: "list_people", scope: auth.ScopeAccountRead, desc: "People with a public profile, most approved hours first.", fields: map[string]map[string]any{"q": {"description": "Part of a name to search for."}, "sort": {"description": "How to sort; leave out for most approved hours first."}}},
	"GET /api/people/projects":   {tool: "list_public_projects", scope: auth.ScopeAccountRead, desc: "Everyone's public projects, most approved hours first.", fields: map[string]map[string]any{"q": {"description": "Part of a project name to search for."}, "sort": {"description": "How to sort; leave out for most approved hours first."}}},
	"GET /api/people/{userID}":   {tool: "get_person", scope: auth.ScopeAccountRead, desc: "Someone's public profile: their projects, stamps and stars."},
	"GET /api/boxes":             {tool: "list_my_boxes", scope: auth.ScopeAccountRead, desc: "The participant's boxes: unopened ones and what came out of opened ones."},
	"GET /api/box-types":         {tool: "list_box_types", scope: auth.ScopeAccountRead, desc: "Every kind of box and its current odds."},
	"GET /api/derby":             {tool: "get_derby", scope: auth.ScopeAccountRead, desc: "This week's reviewer derby, as the participant sees it, with their pick."},
	"GET /api/special-stamps":    {tool: "list_my_special_stamps", scope: auth.ScopeAccountRead, desc: "The participant's special stamps: in their box, stuck on projects, or on shop items as coupons."},
	"GET /api/shop/items":        {tool: "list_shop_items", scope: auth.ScopeAccountRead, desc: "What's in the shop, at the prices the participant would pay now, in tickets."},
	"GET /api/emporium/items":    {tool: "list_emporium_items", scope: auth.ScopeAccountRead, desc: "What's in the Smugglers' Emporium, for participants let in. Empty for everyone else."},
	"GET /api/orders":            {tool: "list_my_orders", scope: auth.ScopeAccountRead, desc: "The participant's shop orders and where each one is."},

	// The participant's account: changing it.
	"PATCH /api/me": {tool: "update_my_settings", scope: auth.ScopeAccountWrite,
		desc: "Changes the participant's display name (null goes back to their Hack Club name), whether the Slack bot DMs them about their projects (dms_enabled), about HQ's feedback on their reviews (feedback_dms_enabled) and about reviews sent back for them to change (sent_back_dms_enabled), and whether they ride the landing page's trains (on_landing_page). Fields left out don't change."},
	"PUT /api/me/profile-box": {tool: "set_profile_box", scope: auth.ScopeAccountWrite,
		desc: "Sets the box on the participant's public profile, as HTML (it's sanitized). \"\" clears it. Everyone signed in can see it."},
	"PUT /api/me/corkboard": {tool: "set_corkboard", scope: auth.ScopeAccountWrite,
		desc: "Replaces where the participant's special stamps are pinned on their profile's corkboard, drawn in order (last on top). Only their own stamps, each once."},
	"POST /api/me/profile-public": {tool: "make_profile_public", scope: auth.ScopeAccountWrite, confirm: true,
		desc: "Makes the participant's profile and projects public to everyone signed in. It can't be undone."},
	"POST /api/people/{userID}/report": {tool: "report_profile", scope: auth.ScopeAccountWrite, confirm: true, required: []string{"reason"},
		desc: "Reports someone's profile to the organizers, with the reason."},
	"PUT /api/people/{userID}/star": {tool: "star_profile", scope: auth.ScopeAccountWrite,
		desc: "Gives someone's profile the participant's star (starred: true), or takes it back."},
	"POST /api/derby/pick": {tool: "pick_derby_reviewer", scope: auth.ScopeAccountWrite, confirm: true,
		desc: "Picks the participant's reviewer for this week's derby. It can't be changed."},
	"PUT /api/derby/tagline": {tool: "set_derby_tagline", scope: auth.ScopeAccountWrite,
		desc: "For a reviewer in the derby: the line under their name where people pick. \"\" goes back to a stock one."},
	"POST /api/special-stamps/claims": {tool: "claim_special_stamp", scope: auth.ScopeAccountWrite, required: []string{"code"},
		desc: "Claims a special stamp with a claim code the participant was given."},
	"POST /api/special-stamps/{stampID}/placement": {tool: "place_stamp", scope: auth.ScopeAccountWrite,
		desc:   "Sticks a special stamp from the participant's box on one of their projects, or moves it there. x and y are from 0 to 1 across and down the project's card. It can't be taken off again (except a Stamp of Excellence).",
		fields: map[string]map[string]any{"x": {"minimum": 0, "maximum": 1}, "y": {"minimum": 0, "maximum": 1}}},
	"DELETE /api/special-stamps/{stampID}/placement": {tool: "unplace_stamp", scope: auth.ScopeAccountWrite,
		desc: "Takes a Stamp of Excellence off its project, back into the participant's box."},
	"POST /api/special-stamps/{stampID}/shop-item": {tool: "stick_coupon", scope: auth.ScopeAccountWrite,
		desc: "Sticks a coupon from the participant's box on a shop item (10% off it), or moves it there from another."},
	"DELETE /api/special-stamps/{stampID}/shop-item": {tool: "peel_coupon", scope: auth.ScopeAccountWrite,
		desc: "Takes a coupon off its shop item, back into the participant's box."},

	// Spending.
	"POST /api/boxes/{boxID}/open": {tool: "open_box", scope: auth.ScopeShop, confirm: true,
		desc: "Opens one of the participant's boxes and says what came out."},
	"POST /api/shop/items/{itemID}/orders": {tool: "buy_shop_item", scope: auth.ScopeShop, confirm: true,
		desc: "Buys a shop item with the participant's tickets, at the price list_shop_items shows. Physical items ship to the address on their Hack Club account unless shipping_address is given. Show them the item, quantity and price first."},

	// Reviewing: reading.
	"GET /api/review/queue": {tool: "review_list_queue", scope: auth.ScopeReviewRead, desc: "The ships waiting in one review queue, priority first then oldest, and how many are in each queue.",
		fields: map[string]map[string]any{"stage": {"enum": []string{"review", "hardware", "fraud", "hardware_fraud", "hq"}, "description": "Which queue; leave out for review."}}},
	"GET /api/review/stats":          {tool: "review_get_stats", scope: auth.ScopeReviewRead, desc: "This week's and the all-time reviewer leaderboards, and how the queue is doing."},
	"GET /api/review/bonuses":        {tool: "review_get_bonuses", scope: auth.ScopeReviewRead, desc: "The reviewer's own reviews today and this week toward bonuses, and who's in the lead."},
	"GET /api/review/reviewer-stats": {tool: "review_get_reviewer_stats", scope: auth.ScopeReviewRead, desc: "How many reviews each reviewer made in a period, by stage.", fields: dateRange},
	"GET /api/review/reviews": {tool: "review_list_reviews", scope: auth.ScopeReviewRead, desc: "Every review in a period, oldest first: the reviewer's own, or (admins) anyone's.",
		fields: with(dateRange, map[string]map[string]any{"reviewer": {"type": "integer", "minimum": 1, "description": "A reviewer's user id, for admins; leave out for your own."}})},
	"GET /api/review/insights": {tool: "review_get_insights", scope: auth.ScopeReviewRead, desc: "Review stats for a period: what's waiting, decisions and rejection rates, where ships got to, how long reviews take.", fields: dateRange},
	"GET /api/review/submissions/{submissionID}": {tool: "review_get_ship", scope: auth.ScopeReviewRead,
		desc:   "Everything about one ship for reviewing it: the project and its earlier ships, the timeline, who made it, Hackatime now, the automatic checks, and who holds the claim.",
		fields: map[string]map[string]any{"evidence": {"enum": []string{"0", "1"}, "description": "\"0\" skips the slow automatic checks."}}},
	"GET /api/review/hard-rejects":                      {tool: "review_list_hard_reject_checks", scope: auth.ScopeReviewRead, desc: "For HQ and admins: the hard rejects waiting for a check, oldest first."},
	"GET /api/review/feedback":                          {tool: "review_list_feedback", scope: auth.ScopeReviewRead, desc: "HQ's feedback on the reviewer's own reviews, latest first, with the review each is about. seen is false for what they haven't opened on the site yet."},
	"GET /api/review/compensation":                      {tool: "review_get_my_pay", scope: auth.ScopeReviewRead, desc: "The reviewer's own pay: trial progress, what they're owed, and their invoices."},
	"GET /api/review/compensation/invoices/{invoiceID}": {tool: "review_get_invoice", scope: auth.ScopeReviewRead, desc: "One of the reviewer's invoices and its lines."},
	"GET /api/review/past": {tool: "review_list_past", scope: auth.ScopeReviewRead, desc: "Decided ships, latest first (at most 200): the reviewer's own, or (HQ and admins) everyone's.",
		fields: map[string]map[string]any{"scope": {"enum": []string{"mine", "all"}}, "status": {"enum": []string{"approved", "rejected"}}}},
	"GET /api/review/prereviews/prompt": {tool: "review_get_prereview_prompt", scope: auth.ScopeReviewRead,
		desc:   "Instructions and ship details for writing pre-reviews (notes for the human reviewer, not decisions) of ships in the queue. Save them with review_save_prereviews.",
		fields: map[string]map[string]any{"limit": {"type": "integer", "minimum": 1, "maximum": 50, "description": "How many ships (10)."}, "all": {"enum": []string{"1"}, "description": "\"1\" includes ships that already have one."}}},
	"GET /api/review/projects/{projectID}": {tool: "review_get_latest_ship", scope: auth.ScopeReviewRead, desc: "A project's latest ship, at whatever stage: use its id with review_get_ship."},
	"GET /api/review/templates":            {tool: "review_list_templates", scope: auth.ScopeReviewRead, desc: "The shared feedback templates reviewers use."},

	// Reviewing: acting. A person decides; the assistant helps.
	"POST /api/review/next": {tool: "review_claim_next", scope: auth.ScopeReviewWrite,
		desc:   "Claims the next ship in a queue for the reviewer, for 30 minutes, and says which. Nothing left answers no content.",
		fields: map[string]map[string]any{"stage": {"enum": []string{"review", "hardware", "fraud", "hardware_fraud", "hq"}}}},
	"POST /api/review/submissions/{submissionID}": {tool: "review_decide", scope: auth.ScopeReviewWrite, confirm: true, required: []string{"action", "stage"},
		desc:   "Records the reviewer's decision on a ship they've claimed. The reviewer decides, having tried the project themselves: never decide for them, and never approve hours they haven't checked. stage is the ship's current status, from review_get_ship. A rejection needs feedback, written for the maker. reviewer_feedback is HQ's, for the reviewer who approved the ship, when signing off or rejecting at awaiting_hq. A JOURNAL.md ship claims no time: approving it needs approved_seconds, the hours the reviewer counted, and override_reason, how they counted them.",
		fields: map[string]map[string]any{"action": {"enum": []string{"approve", "reject", "send_back", "fraud_check"}}}},
	"POST /api/review/submissions/{submissionID}/claim":   {tool: "review_claim_ship", scope: auth.ScopeReviewWrite, desc: "Claims an unreserved ship for the reviewer for 30 minutes, or renews their claim. Only the reviewer can accept a held offer on the site."},
	"DELETE /api/review/submissions/{submissionID}/claim": {tool: "review_release_claim", scope: auth.ScopeReviewWrite, desc: "Lets go of a claimed ship."},
	"GET /api/review/hardware-bank": {tool: "review_get_hardware_bank", scope: auth.ScopeReviewRead,
		desc: "The hardware bank: tickets the reviewer has banked for hardware reviews this week, the line the hardware queue has to get under to unlock it, and whether it's unlocked or claimed."},
	"POST /api/review/hardware-bank/claim": {tool: "review_claim_hardware_bank", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "Claims the reviewer's unlocked hardware bank onto their tickets. Once per bank."},
	"POST /api/review/submissions/{submissionID}/skip": {tool: "review_skip_ship", scope: auth.ScopeReviewWrite, desc: "Lets go of a ship and keeps the next-ship button from handing it back for 3 hours."},
	"POST /api/review/submissions/{submissionID}/comments": {tool: "review_comment", scope: auth.ScopeReviewWrite, confirm: true, required: []string{"message"},
		desc: "Adds a comment to a ship's timeline. internal: true keeps it to reviewers; otherwise the maker sees it."},
	"POST /api/review/submissions/{submissionID}/reopen": {tool: "review_reopen_ship", scope: auth.ScopeReviewWrite, confirm: true, required: []string{"reason"},
		desc: "For HQ and admins: undoes a rejection, putting the ship back in the queue. restore_stamps gives back tickets a hard reject took."},
	"POST /api/review/submissions/{submissionID}/hard-reject-check": {tool: "review_check_hard_reject", scope: auth.ScopeReviewWrite, confirm: true, required: []string{"verdict"},
		desc:   "For HQ and admins: upholds, softens or requeues a hard reject. A requeue needs a note for the next reviewer.",
		fields: map[string]map[string]any{"verdict": {"enum": []string{"uphold", "soften", "requeue"}}}},
	"PATCH /api/review/users/{userID}/legal-name": {tool: "review_set_legal_name", scope: auth.ScopeReviewWrite, confirm: true, required: []string{"first_name", "last_name"},
		desc: "For HQ and admins: corrects a maker's legal first and last name used for the Unified YSWS DB and fulfilment. Hack Club Auth sign-ins keep the correction."},
	"DELETE /api/review/users/{userID}/legal-name": {tool: "review_reset_legal_name", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "For HQ and admins: undoes a legal-name correction and uses the names Hack Club Auth last sent again."},
	"PUT /api/review/compensation/method": {tool: "review_set_pay_method", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "How the reviewer is paid: tickets, or (for contractors an admin set up) usd.", fields: map[string]map[string]any{"method": {"enum": []string{"tickets", "usd"}}}},
	"POST /api/review/compensation/invoices": {tool: "review_create_invoice", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "For contractors: invoices for everything the reviewer is owed in dollars. Its reviews and amounts are fixed from then on."},
	"POST /api/review/compensation/invoices/{invoiceID}/cancel": {tool: "review_cancel_invoice", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "Cancels an open invoice, so its reviews can go on another."},
	"POST /api/review/prereviews": {tool: "review_save_prereviews", scope: auth.ScopeReviewWrite,
		desc:   "Saves pre-reviews written from review_get_prereview_prompt's instructions: text is the whole answer as written, or prereviews is the list. They're notes for the human reviewer.",
		fields: map[string]map[string]any{"source": hideField}},
	"PUT /api/review/projects/{projectID}/resubmit-block": {tool: "review_set_resubmit_block", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "For HQ and admins: stops a project being shipped again (blocked: true, with a reason, which takes its tickets), or lets it (blocked: false; restore_stamps gives them back)."},
	"PATCH /api/review/projects/{projectID}": {tool: "review_edit_project", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "Fixes a shipped project's demo link, screenshot or category, moves it between the software and hardware queues, or (for HQ, atomically with those) updates or resets the maker's legal name. Link/category changes show on the maker's timeline."},
	"POST /api/review/projects/{projectID}/excellence": {tool: "review_award_excellence", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "Gives a project the Stamp of Excellence."},
	"DELETE /api/review/projects/{projectID}/excellence": {tool: "review_revoke_excellence", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "Takes back a Stamp of Excellence given by mistake (admins, or the reviewer who gave it)."},
	"PUT /api/review/users/{userID}/note": {tool: "review_set_person_note", scope: auth.ScopeReviewWrite, confirm: true,
		desc: "Sets the note about a person that reviewers see on all their ships. \"\" clears it."},
	"POST /api/review/templates":                {tool: "review_create_template", scope: auth.ScopeReviewWrite, confirm: true, desc: "Adds a feedback template every reviewer shares.", required: []string{"title", "body"}},
	"PATCH /api/review/templates/{templateID}":  {tool: "review_update_template", scope: auth.ScopeReviewWrite, confirm: true, desc: "Changes a feedback template every reviewer shares."},
	"DELETE /api/review/templates/{templateID}": {tool: "review_delete_template", scope: auth.ScopeReviewWrite, confirm: true, desc: "Deletes a shared feedback template."},

	// Admin: reading.
	"GET /api/admin/activity": {tool: "admin_get_activity", scope: auth.ScopeAdminRead, desc: "How much participants work on their projects and use the platform, per day.",
		fields: map[string]map[string]any{"days": {"type": "integer", "minimum": 1, "description": "How many days back (30)."}, "min_minutes": {"type": "integer", "minimum": 0, "description": "Minutes in a day to count as active (0)."}}},
	"GET /api/admin/users": {tool: "admin_list_users", scope: auth.ScopeAdminRead, desc: "Finds people by part of their name, or their whole Slack ID. Without q, the newest 50. Emails aren't shown to assistants, nor searched.",
		fields: map[string]map[string]any{"q": {"description": "Part of a name, or a whole Slack ID."}}},
	"GET /api/admin/profile-reports": {tool: "admin_list_profile_reports", scope: auth.ScopeAdminRead, desc: "Open profile reports, oldest first."},
	"GET /api/admin/review-settings": {tool: "admin_get_review_settings", scope: auth.ScopeAdminRead, desc: "The fraud check, pre-review and hard reject check settings."},
	"GET /api/admin/reviewer-stats":  {tool: "admin_get_reviewer_stats", scope: auth.ScopeAdminRead, desc: "Reviews each person made in a period, by stage: what reviewers are paid by.", fields: dateRange},
	"GET /api/admin/reviews": {tool: "admin_list_reviews", scope: auth.ScopeAdminRead, desc: "Every review in a period, oldest first.",
		fields: with(dateRange, map[string]map[string]any{"reviewer": {"type": "integer", "minimum": 1, "description": "Only this reviewer's, by user id."}})},
	"GET /api/admin/usage": {tool: "admin_get_usage", scope: auth.ScopeAdminRead, desc: "How the review tools were used in a period, by person, and reviews by weekday and hour.",
		fields: with(dateRange, map[string]map[string]any{"reviewer": {"type": "integer", "minimum": 1, "description": "Only this reviewer, by user id."}})},
	"GET /api/admin/role-invites":        {tool: "admin_list_role_invites", scope: auth.ScopeAdminRead, desc: "Roles waiting for people who haven't signed in yet."},
	"GET /api/admin/special-stamp-types": {tool: "admin_list_special_stamp_types", scope: auth.ScopeAdminRead, desc: "Every special stamp type, with supply, how many were issued, and claim codes."},
	"GET /api/admin/box-types":           {tool: "admin_list_box_types", scope: auth.ScopeAdminRead, desc: "Every box type with its drop table."},
	"GET /api/admin/derby":               {tool: "admin_get_derby", scope: auth.ScopeAdminRead, desc: "The reviewer derby's settings and who's opted in."},
	"GET /api/admin/milestones":          {tool: "admin_list_milestones", scope: auth.ScopeAdminRead, desc: "The approved-hours milestones and the boxes they give."},
	"GET /api/admin/shop-items":          {tool: "admin_list_shop_items", scope: auth.ScopeAdminRead, desc: "Every shop item, in the shop or not, with stock and prices."},
	"GET /api/admin/orders": {tool: "admin_list_orders", scope: auth.ScopeAdminRead, desc: "Every order, oldest first. Shipping addresses aren't shown to assistants.",
		fields: map[string]map[string]any{"status": {"enum": []string{"pending", "fulfilled", "cancelled"}}}},
	"GET /api/admin/hcb":                                          {tool: "admin_get_hcb", scope: auth.ScopeAdminRead, desc: "The HCB connection, automatic grant sending, and the latest grants."},
	"GET /api/admin/hcb/grants/{grantID}/matches":                 {tool: "admin_find_hcb_grant_matches", scope: auth.ScopeAdminRead, desc: "The card grants on HCB that could be this one, to settle an unknown grant with."},
	"GET /api/admin/reviewer-pay":                                 {tool: "admin_get_reviewer_pay", scope: auth.ScopeAdminRead, desc: "Every reviewer and what they're owed, invoices, crunch periods, and the latest payments."},
	"GET /api/admin/reviewer-pay/reviewers/{userID}/compensation": {tool: "admin_get_reviewer_compensation", scope: auth.ScopeAdminRead, desc: "A reviewer's pay, as they see it."},

	// Admin: changing things.
	"POST /api/admin/profile-reports/resolve": {tool: "admin_resolve_profile_reports", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Resolves every open report of someone's profile; clear: true also empties their profile box."},
	"PATCH /api/admin/users/{userID}": {tool: "admin_update_user", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Changes someone's role, which review stages they can decide (can_review is software's first reviews, can_hardware_review hardware's), or their Emporium access. Fields left out don't change. Superadmins can't be made or changed here."},
	"PATCH /api/admin/review-settings": {tool: "admin_update_review_settings", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Changes the fraud check, pre-review and hard reject check settings. Fields left out don't change. auto_uphold_hard_rejects: hard rejects nobody checks within two days are upheld by themselves."},
	"POST /api/admin/users/{userID}/boxes": {tool: "admin_grant_box", scope: auth.ScopeAdminWrite, confirm: true, desc: "Gives someone a box."},
	"POST /api/admin/users/{userID}/special-stamps": {tool: "admin_grant_special_stamp", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Gives someone a special stamp. It comes out of the stamp type's supply."},
	"POST /api/admin/users/{userID}/stamp-adjustments": {tool: "admin_adjust_tickets", scope: auth.ScopeAdminWrite, confirm: true, required: []string{"amount", "note"},
		desc: "Adds tickets to someone (amount > 0) or takes them away (amount < 0), with a note saying why. It can take them below zero."},
	"PUT /api/admin/roles-by-email": {tool: "admin_set_role_by_email", scope: auth.ScopeAdminWrite, confirm: true, required: []string{"email", "role"},
		desc: "Gives whoever has that Hack Club email a role: now if they've signed in, or the first time they do. Not superadmin. can_review (software) and can_hardware_review say which first reviews a reviewer gets; without either, a new one gets software's."},
	"DELETE /api/admin/role-invites/{inviteID}": {tool: "admin_delete_role_invite", scope: auth.ScopeAdminWrite, confirm: true, desc: "Drops a role waiting for someone who hasn't signed in."},
	"POST /api/admin/special-stamp-types":       {tool: "admin_create_special_stamp_type", scope: auth.ScopeAdminWrite, confirm: true, desc: "Adds a special stamp type."},
	"PATCH /api/admin/special-stamp-types/{typeID}": {tool: "admin_update_special_stamp_type", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Changes a special stamp type. Fields left out don't change. Lowering supply_cap below what's issued only stops more drops."},
	"POST /api/admin/box-types":              {tool: "admin_create_box_type", scope: auth.ScopeAdminWrite, confirm: true, desc: "Adds a box type with no drops; set them with admin_set_box_drops before giving any out."},
	"PATCH /api/admin/box-types/{boxTypeID}": {tool: "admin_update_box_type", scope: auth.ScopeAdminWrite, confirm: true, desc: "Changes a box type. Fields left out don't change."},
	"PUT /api/admin/box-types/{boxTypeID}/drops": {tool: "admin_set_box_drops", scope: auth.ScopeAdminWrite, confirm: true, bodyKey: "drops", required: []string{"drops"},
		desc: "Replaces a box type's whole drop table. At least one stamp type in it has to be unlimited."},
	"PUT /api/admin/derby": {tool: "admin_set_derby", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Sets all of the reviewer derby's settings and who's in it. Read admin_get_derby first and send every field."},
	"POST /api/admin/milestones": {tool: "admin_create_milestone", scope: auth.ScopeAdminWrite, confirm: true, fields: map[string]map[string]any{"id": hideField},
		desc: "Adds a milestone. Its box goes straight away to everyone (or every project) already past it."},
	"POST /api/admin/shop-items": {tool: "admin_create_shop_item", scope: auth.ScopeAdminWrite, confirm: true, desc: "Adds a shop item."},
	"PATCH /api/admin/shop-items/{itemID}": {tool: "admin_update_shop_item", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Changes a shop item. Existing orders keep what was paid. Fields left out don't change."},
	"PATCH /api/admin/orders/{orderID}": {tool: "admin_update_order", scope: auth.ScopeAdminWrite, confirm: true,
		desc: "Marks an order fulfilled or cancelled. Cancelling refunds its tickets, restocks the item, and gives back a coupon it used."},

	// Admin: money.
	"PATCH /api/admin/hcb/settings": {tool: "superadmin_update_hcb_settings", scope: auth.ScopeSuperadmin, confirm: true,
		desc: "For superadmins: turns automatic HCB grant sending on or off, and its caps in cents."},
	"POST /api/admin/hcb/grants": {tool: "admin_send_hcb_grant", scope: auth.ScopePayouts, confirm: true, required: []string{"order_ids"},
		desc: "Sends real money: one person's pending orders of one grant item, as one HCB card grant, now."},
	"POST /api/admin/hcb/grants/{grantID}/resolve": {tool: "admin_resolve_hcb_grant", scope: auth.ScopePayouts, confirm: true, required: []string{"status"},
		desc:   "Settles a grant that's unknown or stuck: status sent (with the HCB card grant's hcb_id from admin_find_hcb_grant_matches) fulfils its orders; failed puts them back to send.",
		fields: map[string]map[string]any{"status": {"enum": []string{"sent", "failed"}}}},
	"POST /api/admin/reviewer-pay/tickets": {tool: "admin_pay_reviewer_tickets", scope: auth.ScopePayouts, confirm: true, required: []string{"payments"},
		desc: "Pays reviewers what they're owed in tickets. Each payment's tickets must be what admin_get_reviewer_pay shows as owed, or nothing is paid."},
	"PATCH /api/admin/reviewer-pay/settings": {tool: "admin_update_reviewer_pay_settings", scope: auth.ScopePayouts, confirm: true,
		desc: "Turns paying reviewers' tickets automatically on or off."},
	"PATCH /api/admin/reviewer-pay/reviewers/{userID}": {tool: "admin_update_reviewer_pay", scope: auth.ScopePayouts, confirm: true,
		desc: "Sets a reviewer up as a contractor paid in dollars (usd_enabled: true), or back to tickets."},
	"POST /api/admin/reviewer-pay/reviewers/{userID}/trial": {tool: "admin_pass_reviewer_trial", scope: auth.ScopePayouts, confirm: true,
		desc: "Passes a reviewer's trial once an admin has checked their first 10 reviews: pays the trial's tickets and starts paying their reviews."},
	"POST /api/admin/review-invoices/{invoiceID}/paid": {tool: "admin_mark_invoice_paid", scope: auth.ScopePayouts, confirm: true,
		desc: "Marks a reviewer's invoice paid, once the money has been sent."},
	"POST /api/admin/crunch-periods": {tool: "admin_create_crunch_period", scope: auth.ScopePayouts, confirm: true,
		desc: "Adds a crunch period: reviews between starts_at and ends_at pay its rate."},
	"PATCH /api/admin/crunch-periods/{periodID}": {tool: "admin_update_crunch_period", scope: auth.ScopePayouts, confirm: true,
		desc: "Changes a crunch period; send every field. Reviews already paid or invoiced keep their pay."},
	"DELETE /api/admin/crunch-periods/{periodID}": {tool: "admin_delete_crunch_period", scope: auth.ScopePayouts, confirm: true, desc: "Deletes a crunch period."},

	// Superadmin.
	"GET /api/superadmin/audit-log": {tool: "superadmin_get_audit_log", scope: auth.ScopeSuperadmin,
		desc: "Everything that's happened on the platform, newest first, a page at a time. IPs, user agents and emails aren't shown to assistants.",
		fields: map[string]map[string]any{
			"kind":   {"description": "Only these kinds or groups, comma separated (like stamps or stamps.payout)."},
			"user":   {"type": "integer", "minimum": 1, "description": "Only what this user id did or had happen to them."},
			"before": {"type": "integer", "minimum": 1, "description": "The next page: the last id of this one."},
			"limit":  {"type": "integer", "minimum": 1, "maximum": 500, "description": "How many (100)."},
		}},
	"GET /api/superadmin/announcements":                  {tool: "superadmin_list_announcements", scope: auth.ScopeSuperadmin, desc: "Every Slack announcement, drafts first, with clicks."},
	"POST /api/superadmin/announcements":                 {tool: "superadmin_create_announcement", scope: auth.ScopeSuperadmin, confirm: true, desc: "Writes a new announcement draft. It isn't posted until superadmin_post_announcement."},
	"POST /api/superadmin/announcements/test":            {tool: "superadmin_test_announcement", scope: auth.ScopeSuperadmin, desc: "Sends an announcement's text and blocks to the superadmin's own Slack DMs, exactly as it would post."},
	"GET /api/superadmin/announcements/{announcementID}": {tool: "superadmin_get_announcement", scope: auth.ScopeSuperadmin, desc: "One announcement, and how it's doing once posted."},
	"PATCH /api/superadmin/announcements/{announcementID}": {tool: "superadmin_update_announcement", scope: auth.ScopeSuperadmin, confirm: true,
		desc: "Changes an announcement. If it's posted, the Slack message is edited too."},
	"DELETE /api/superadmin/announcements/{announcementID}": {tool: "superadmin_delete_announcement", scope: auth.ScopeSuperadmin, confirm: true,
		desc: "Deletes a draft for good, or deletes a posted announcement from Slack."},
	"POST /api/superadmin/announcements/{announcementID}/post": {tool: "superadmin_post_announcement", scope: auth.ScopeSuperadmin, confirm: true,
		desc: "Posts a draft to the Crossroads channel on Slack, as the superadmin. Show them the text first."},
}

// routeTool is a tool made from a route.
type routeTool struct {
	mcpEntry
	route      mcpRoute
	pathParams []routeParam
	query      []string // query parameters it takes
	bodyFields []string // body fields it takes, when the body is an object
	schema     map[string]any
}

type routeParam struct {
	name, arg string // projectID, project_id
	integer   bool
}

// routeTools builds a tool for each route the catalog makes one. A route it
// doesn't name, or names wrongly, is an error and gets no tool:
// TestMCPCatalogCoversRoutes fails on any.
func routeTools() ([]routeTool, []error) {
	var tools []routeTool
	var errs []error
	names := map[string]bool{}
	for _, t := range mcpTools {
		names[t.name] = true
	}
	for _, r := range mcpRoutes {
		key := r.Method + " " + r.Pattern
		e, ok := mcpCatalog[key]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("mcp_catalog.go doesn't say what %s is", key))
			continue
		case e.tool == "" && e.why == "":
			errs = append(errs, fmt.Errorf("%s: say why it isn't a tool", key))
			continue
		case e.tool == "":
			continue
		case names[e.tool]:
			errs = append(errs, fmt.Errorf("%s: there's already a tool called %s", key, e.tool))
			continue
		}
		names[e.tool] = true
		t, err := buildRouteTool(r, e)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
			continue
		}
		tools = append(tools, t)
	}
	for key := range mcpCatalog {
		if !slices.ContainsFunc(mcpRoutes, func(r mcpRoute) bool { return r.Method+" "+r.Pattern == key }) {
			errs = append(errs, fmt.Errorf("mcp_catalog.go names %s, which isn't a route", key))
		}
	}
	return tools, errs
}

func buildRouteTool(r mcpRoute, e mcpEntry) (routeTool, error) {
	if !slices.Contains(auth.Scopes, e.scope) {
		return routeTool{}, fmt.Errorf("no scope %q", e.scope)
	}
	if e.desc == "" {
		return routeTool{}, fmt.Errorf("no description")
	}
	t := routeTool{mcpEntry: e, route: r}
	t.approve = e.confirm && auth.StaffScope(e.scope)
	if t.approve {
		t.desc += approvalNote
	}
	props := map[string]any{}
	required := []string{}
	for _, seg := range strings.Split(r.Pattern, "/") {
		if !strings.HasPrefix(seg, "{") {
			continue
		}
		name := strings.Trim(seg, "{}")
		p := routeParam{name: name, arg: snake(name), integer: strings.HasSuffix(name, "ID")}
		t.pathParams = append(t.pathParams, p)
		if p.integer {
			props[p.arg] = map[string]any{"type": "integer", "minimum": 1}
		} else {
			props[p.arg] = map[string]any{"type": "string", "minLength": 1}
		}
		required = append(required, p.arg)
	}
	add := func(name string, schema map[string]any) error {
		if _, taken := props[name]; taken {
			return fmt.Errorf("two arguments called %s", name)
		}
		props[name] = schema
		return nil
	}
	for _, q := range r.Query {
		if f, ok := e.fields[q]; ok && f == nil {
			continue
		}
		t.query = append(t.query, q)
		if err := add(q, map[string]any{"type": "string"}); err != nil {
			return t, err
		}
	}
	// Query parameters mcpgen couldn't see are only named in fields: any
	// field that isn't a path parameter or in the body is one.
	if r.Body != "" {
		var body map[string]any
		if err := json.Unmarshal([]byte(r.Body), &body); err != nil {
			return t, err
		}
		if body["type"] == "object" {
			bodyProps, _ := body["properties"].(map[string]any)
			for _, name := range slices.Sorted(maps.Keys(bodyProps)) {
				if f, ok := e.fields[name]; ok && f == nil {
					continue
				}
				t.bodyFields = append(t.bodyFields, name)
				if err := add(name, bodyProps[name].(map[string]any)); err != nil {
					return t, err
				}
			}
		} else {
			key := cmp.Or(e.bodyKey, "body")
			t.bodyKey = key
			if err := add(key, body); err != nil {
				return t, err
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(e.fields)) {
		f := e.fields[name]
		if f == nil {
			continue
		}
		p, ok := props[name].(map[string]any)
		if !ok {
			if r.Method != http.MethodGet {
				return t, fmt.Errorf("fields names %s, which it doesn't take", name)
			}
			p = map[string]any{"type": "string"}
			t.query = append(t.query, name)
		}
		p = maps.Clone(p)
		maps.Copy(p, f)
		props[name] = p
	}
	for _, name := range e.required {
		if _, ok := props[name]; !ok {
			return t, fmt.Errorf("requires %s, which it doesn't take", name)
		}
		required = append(required, name)
	}
	if e.confirm && !t.approve {
		if err := add("confirmed_by_user", confirmProperty); err != nil {
			return t, err
		}
		required = append(required, "confirmed_by_user")
	}
	t.schema = objectSchema(props, required...)
	return t, nil
}

// snake turns a route parameter's name into an argument's: projectID is
// project_id.
func snake(name string) string {
	name = strings.Replace(name, "ID", "Id", 1)
	var b strings.Builder
	for i, r := range name {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// approvalNote ends the description of a tool whose owner approves it on the
// site. The approval page leaves it off: it's for the assistant.
const approvalNote = " It doesn't happen until the person approves it on the Crossroads site: this gives you the link to send them."

// allMCPTools is every tool: mcp.go's, then one for each route the catalog
// makes one. It's filled in by init, since the tools reach the router, which
// reaches the MCP server, which lists them.
var allMCPTools []mcpTool

func init() {
	allMCPTools = append(slices.Clone(mcpTools), getAssistantActionTool)
	tools, errs := routeTools()
	for _, err := range errs {
		log.Printf("mcp: %v", err)
	}
	for _, t := range tools {
		allMCPTools = append(allMCPTools, t.mcpTool())
	}
}

func (t routeTool) mcpTool() mcpTool {
	return mcpTool{
		name:        t.tool,
		title:       toolTitle(t.tool),
		description: t.desc,
		scope:       t.scope,
		readOnly:    t.route.Method == http.MethodGet,
		destructive: t.confirm || t.route.Method == http.MethodDelete,
		schema:      t.schema,
		run: func(ctx context.Context, a *API, args json.RawMessage) map[string]any {
			return t.run(ctx, a, args)
		},
	}
}

// toolTitle is admin_list_users as "Admin: list users".
func toolTitle(name string) string {
	for _, prefix := range []string{"review", "admin", "superadmin"} {
		if rest, ok := strings.CutPrefix(name, prefix+"_"); ok {
			return strings.ToUpper(prefix[:1]) + prefix[1:] + ": " + strings.ReplaceAll(rest, "_", " ")
		}
	}
	s := strings.ReplaceAll(name, "_", " ")
	return strings.ToUpper(s[:1]) + s[1:]
}

// mcpCall is the API request a tool makes.
type mcpCall struct {
	method, path string
	query        url.Values
	body         any // json.RawMessage, a map of fields, or nil
}

// prepare checks the arguments against the tool's schema as far as the
// handler won't (which ones there are, which are needed, the confirmation),
// and turns them into the route's request. It also returns the arguments,
// without confirmed_by_user, or a problem to show.
func (t routeTool) prepare(raw json.RawMessage) (mcpCall, map[string]json.RawMessage, string) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var args map[string]json.RawMessage
	if err := decoder.Decode(&args); err != nil || args == nil {
		return mcpCall{}, nil, "Send this tool's arguments as a JSON object."
	}
	props := t.schema["properties"].(map[string]any)
	for name := range args {
		if _, ok := props[name]; !ok {
			return mcpCall{}, nil, fmt.Sprintf("%s doesn't take %s. It takes: %s.", t.tool, strconv.Quote(name), strings.Join(slices.Sorted(maps.Keys(props)), ", "))
		}
	}
	required, _ := t.schema["required"].([]string)
	for _, name := range required {
		if v, ok := args[name]; !ok || string(v) == "null" {
			return mcpCall{}, nil, fmt.Sprintf("%s needs %s.", t.tool, name)
		}
	}
	if t.confirm && !t.approve && string(args["confirmed_by_user"]) != "true" {
		return mcpCall{}, nil, "Nothing was done. Show the person exactly what this will do and ask them first; call it again with confirmed_by_user set to true only once they've said yes."
	}

	call := mcpCall{method: t.route.Method, path: t.route.Pattern, query: url.Values{}}
	for _, p := range t.pathParams {
		var value string
		if p.integer {
			var n int64
			if err := json.Unmarshal(args[p.arg], &n); err != nil || n < 1 {
				return mcpCall{}, nil, p.arg + " has to be a positive whole number: an id from another tool."
			}
			value = strconv.FormatInt(n, 10)
		} else if err := json.Unmarshal(args[p.arg], &value); err != nil || value == "" {
			return mcpCall{}, nil, p.arg + " has to be text."
		}
		call.path = strings.Replace(call.path, "{"+p.name+"}", url.PathEscape(value), 1)
	}
	for _, name := range t.query {
		v, ok := args[name]
		if !ok || string(v) == "null" {
			continue
		}
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			// A number or true/false is fine as it's written.
			if v[0] == '{' || v[0] == '[' || v[0] == '"' {
				return mcpCall{}, nil, name + " has to be text, a number, or true or false."
			}
			s = string(v)
		}
		call.query.Set(name, s)
	}
	switch {
	case t.bodyKey != "":
		if v, ok := args[t.bodyKey]; ok {
			call.body = v
		}
	case t.route.Body != "":
		fields := map[string]json.RawMessage{}
		for _, name := range t.bodyFields {
			if v, ok := args[name]; ok {
				fields[name] = v
			}
		}
		call.body = fields
	}
	delete(args, "confirmed_by_user")
	return call, args, ""
}

// run makes the tool's request, or, for one that needs approving, asks the
// person to approve it on the site (assistant_actions.go).
func (t routeTool) run(ctx context.Context, a *API, raw json.RawMessage) map[string]any {
	call, args, problem := t.prepare(raw)
	if problem != "" {
		return toolError(problem)
	}
	if t.approve {
		return a.requestApproval(ctx, t, call, args)
	}
	status, out, contentType := a.mcpRequest(ctx, call.method, call.path, call.query, call.body)
	return toolOutput(status, out, contentType)
}
