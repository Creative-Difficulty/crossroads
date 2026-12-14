package api

// Profiles: everyone signed in can see anyone's projects as postcards, with
// the special stamps stuck on them, and find people by name.
//
// A profile shows only what's meant for other people: the name they go by
// (the one they chose, or else just their first name, as the top bar shows
// it), their Slack picture, and each project's card: name, description,
// links, screenshot and stamps, and its ships as postcards: only those
// approved (with the hours approved and when) and one in review. Also the
// tickets their ships earned, the special stamps they've collected and the
// box they fill with their own HTML (profilebox.go). Not
// feedback, reviewers' notes, what they wrote for reviewers, Hackatime or
// their ticket balance. A project that was hard-rejected isn't shown, and nor
// is whether a ship was rejected: a project is "approved" once any ship of it
// was, "in review" while one is, and otherwise "building".

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/db"
	"github.com/scherepi/crossroads-backend/respond"
)

const (
	peopleShown      = 60 // GET /people, at most
	peopleQueryLimit = 60 // characters of a search
)

// Public project statuses.
const (
	publicApproved = "approved"
	publicInReview = "in_review"
	publicBuilding = "building"
)

// publicName is the name other people see: the one they chose, or else the
// first of their Hack Club name (without the "(dev)" test users carry).
func publicName(name string, customized bool) string {
	name = strings.TrimSpace(name)
	if customized && name != "" {
		return name
	}
	words := strings.Fields(strings.TrimSuffix(name, "(dev)"))
	if len(words) == 0 {
		return "Someone"
	}
	return words[0]
}

type personCardJSON struct {
	ID              int64     `json:"id"`
	Name            string    `json:"name"`
	SlackID         *string   `json:"slack_id"` // for their Slack picture
	Projects        int64     `json:"projects"`
	ApprovedSeconds int64     `json:"approved_seconds"`
	Stamps          int64     `json:"stamps"`  // special stamps they have
	Tickets         int64     `json:"tickets"` // earned by their ships
	Stars           int64     `json:"stars"`   // other people's, on their profile
	JoinedAt        time.Time `json:"joined_at"`
}

// The orders GET /people can list people in; the first is the one it's in
// without asking.
var peopleSorts = []string{"hours", "stamps", "tickets", "stars", "joined"}

// listPeople is GET /people?q=&sort=: people with a project to show, or
// those whose name has q in it, the most approved hours first, or sorted by
// one of peopleSorts. For anyone signed in.
func (a *API) listPeople(w http.ResponseWriter, r *http.Request) {
	params := db.ListPeopleParams{MaxPeople: peopleShown, SortBy: peopleSorts[0]}
	if sort := r.URL.Query().Get("sort"); sort != "" {
		if !slices.Contains(peopleSorts, sort) {
			respond.Error(w, http.StatusBadRequest, "sort must be one of "+strings.Join(peopleSorts, ", ")+".")
			return
		}
		params.SortBy = sort
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		if len([]rune(q)) > peopleQueryLimit {
			q = string([]rune(q)[:peopleQueryLimit])
		}
		params.Pattern = new("%" + likeEscaper.Replace(q) + "%")
	}
	rows, err := a.Queries.ListPeople(r.Context(), params)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := []personCardJSON{}
	for _, row := range rows {
		out = append(out, personCardJSON{ID: row.ID, Name: publicName(row.Name, row.NameCustomized), SlackID: row.SlackID,
			Projects: row.Projects, ApprovedSeconds: row.ApprovedSeconds, Stamps: row.Stamps, Tickets: row.Tickets, Stars: row.Stars, JoinedAt: row.CreatedAt})
	}
	respond.JSON(w, http.StatusOK, out)
}

// projectsShown is how many projects GET /people/projects lists, at most.
const projectsShown = 90

// projectTileJSON is a project in the grid of everyone's projects: its
// postcard (as a profile shows it, without its ships) and whose it is.
type projectTileJSON struct {
	ID              int64             `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	RepoURL         *string           `json:"repo_url"`
	DemoURL         *string           `json:"demo_url"`
	ScreenshotURL   *string           `json:"screenshot_url"`
	Category        *string           `json:"category"`
	Hardware        bool              `json:"hardware"`
	Status          string            `json:"status"` // approved, in_review or building
	ApprovedSeconds int64             `json:"approved_seconds"`
	Ships           int64             `json:"ships"` // as the profile shows them
	Stamps          []placedStampJSON `json:"stamps"`
	CreatedAt       time.Time         `json:"created_at"`
	Owner           projectOwnerJSON  `json:"owner"`
}

type projectOwnerJSON struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	SlackID *string `json:"slack_id"`
}

// The orders GET /people/projects can list projects in; the first is the
// one it's in without asking.
var projectSorts = []string{"hours", "stamps", "newest", "shipped"}

// listPublicProjects is GET /people/projects?q=&sort=: everyone's projects,
// as their profiles show them, or those with q in their name; the most
// approved hours first, or sorted by one of projectSorts. For anyone signed
// in.
func (a *API) listPublicProjects(w http.ResponseWriter, r *http.Request) {
	params := db.ListPublicProjectsParams{MaxProjects: projectsShown, SortBy: projectSorts[0]}
	if sort := r.URL.Query().Get("sort"); sort != "" {
		if !slices.Contains(projectSorts, sort) {
			respond.Error(w, http.StatusBadRequest, "sort must be one of "+strings.Join(projectSorts, ", ")+".")
			return
		}
		params.SortBy = sort
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		if len([]rune(q)) > peopleQueryLimit {
			q = string([]rune(q)[:peopleQueryLimit])
		}
		params.Pattern = new("%" + likeEscaper.Replace(q) + "%")
	}
	rows, err := a.Queries.ListPublicProjects(r.Context(), params)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	ids := make([]int64, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	stamps, err := a.Queries.ListStampsOnProjects(r.Context(), ids)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stuck := map[int64][]placedStampJSON{}
	for _, row := range stamps {
		id := *row.SpecialStamp.ProjectID
		stuck[id] = append(stuck[id], toPlacedStampJSON(row.SpecialStamp, row.SpecialStampType))
	}
	out := []projectTileJSON{}
	for _, row := range rows {
		tile := projectTileJSON{ID: row.ID, Name: row.Name, Description: row.Description, RepoURL: row.RepoUrl, DemoURL: row.DemoUrl,
			ScreenshotURL: row.ScreenshotUrl, Category: row.Category, Hardware: row.Hardware, Status: publicBuilding,
			ApprovedSeconds: row.ApprovedSeconds, Ships: row.Ships, Stamps: stuck[row.ID], CreatedAt: row.CreatedAt,
			Owner: projectOwnerJSON{ID: row.OwnerID, Name: publicName(row.OwnerName, row.OwnerNameCustomized), SlackID: row.OwnerSlackID}}
		if tile.Stamps == nil {
			tile.Stamps = []placedStampJSON{}
		}
		if row.InReview {
			tile.Ships++
			tile.Status = publicInReview
		}
		if row.Approved {
			tile.Status = publicApproved
		}
		out = append(out, tile)
	}
	respond.JSON(w, http.StatusOK, out)
}

// likeEscaper escapes what's special in an ILIKE pattern, so a search is for
// what was typed.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

type publicProjectJSON struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	Description   string  `json:"description"`
	RepoURL       *string `json:"repo_url"`
	DemoURL       *string `json:"demo_url"`
	ScreenshotURL *string `json:"screenshot_url"`
	Category      *string `json:"category"`
	Hardware      bool    `json:"hardware"`
	// approved, in_review or building (see the top of this file).
	Status          string            `json:"status"`
	ApprovedSeconds int64             `json:"approved_seconds"`
	Stamps          []placedStampJSON `json:"stamps"`
	Ships           []publicShipJSON  `json:"ships"` // newest first
	CreatedAt       time.Time         `json:"created_at"`
}

// publicShipJSON is a ship as other people see it: approved, or in review.
type publicShipJSON struct {
	ID              int64      `json:"id"`
	Number          int        `json:"number"` // 1 for the first one shown
	Status          string     `json:"status"` // approved or in_review
	ApprovedSeconds *int64     `json:"approved_seconds"`
	ShippedAt       time.Time  `json:"shipped_at"`
	ApprovedAt      *time.Time `json:"approved_at"`
}

// collectedStampJSON is one of someone's stamps as their profile shows it.
type collectedStampJSON struct {
	ID         int64                `json:"id"`
	Type       specialStampTypeJSON `json:"type"`
	Rotation   float32              `json:"rotation"` // its own tilt, degrees
	Seed       int32                `json:"seed"`
	AcquiredAt time.Time            `json:"acquired_at"`
}

type profileJSON struct {
	ID              int64               `json:"id"`
	Name            string              `json:"name"`
	SlackID         *string             `json:"slack_id"`
	JoinedAt        time.Time           `json:"joined_at"`
	ApprovedSeconds int64               `json:"approved_seconds"`
	TicketsEarned   int64               `json:"tickets_earned"`
	Mine            bool                `json:"mine"`     // it's the viewer's own
	Stars           int64               `json:"stars"`    // other people's (stars.go)
	Starred         bool                `json:"starred"`  // one of them is the viewer's
	Projects        []publicProjectJSON `json:"projects"` // newest first
	// The special stamps in their box: each one its own item (duplicates
	// too), newest first. Ones stuck on a project are on its postcard
	// instead, and coupons stuck on shop items or spent aren't here.
	Collection []collectedStampJSON `json:"collection"`
	// Their own HTML and CSS for the box on their profile (profilebox.go).
	ProfileHTML string `json:"profile_html"`
	// How they've arranged stamps from their collection on the corkboard.
	Corkboard []pinJSON `json:"corkboard"`
}

// randomPerson is GET /people/random?not={userID}: someone else to visit,
// for the boxcars either side of a profile. Never the viewer, nor the
// profile they're on.
func (a *API) randomPerson(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	not := []int64{viewer.ID}
	if raw := r.URL.Query().Get("not"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			respond.Error(w, http.StatusBadRequest, "not must be someone's id.")
			return
		}
		not = append(not, id)
	}
	id, err := a.Queries.RandomPerson(r.Context(), not)
	if errors.Is(err, pgx.ErrNoRows) {
		respond.Error(w, http.StatusNotFound, "There's nobody else to visit yet.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	respond.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

// getPerson is GET /people/{userID}: their profile.
func (a *API) getPerson(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	id, ok := idParam(w, r, "userID")
	if !ok {
		return
	}
	person, err := a.Queries.GetUser(r.Context(), id)
	// A profile that isn't public yet is the same as nobody, so it can't be
	// told apart from an id nobody has.
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !profileVisible(viewer, person) {
		respond.Error(w, http.StatusNotFound, "There's nobody here.")
		return
	}
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	projects, err := a.Queries.ListProjects(r.Context(), person.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out := profileJSON{ID: person.ID, Name: publicName(person.Name, person.NameCustomized), SlackID: person.SlackID,
		JoinedAt: person.CreatedAt, Mine: person.ID == viewer.ID, Projects: []publicProjectJSON{},
		Collection: []collectedStampJSON{}, ProfileHTML: person.ProfileHtml}
	if out.TicketsEarned, err = a.Queries.TicketsEarned(r.Context(), person.ID); err != nil {
		respond.ServerError(w, r, err)
		return
	}
	stars, err := a.Queries.ProfileStars(r.Context(), db.ProfileStarsParams{UserID: person.ID, ViewerID: viewer.ID})
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	out.Stars, out.Starred = stars.Stars, stars.Starred
	owned, err := a.Queries.ListSpecialStamps(r.Context(), person.ID)
	if err != nil {
		respond.ServerError(w, r, err)
		return
	}
	for _, row := range owned {
		s, t := row.SpecialStamp, row.SpecialStampType
		if s.ProjectID != nil || s.ShopItemID != nil || s.OrderID != nil || t.ImageUrl == nil {
			continue
		}
		out.Collection = append(out.Collection, collectedStampJSON{ID: s.ID, Type: toSpecialStampTypeJSON(t),
			Rotation: s.Rotation, Seed: s.Seed, AcquiredAt: s.AcquiredAt})
	}
	for _, p := range projects {
		if p.ResubmitBlockedAt != nil {
			continue // hard-rejected
		}
		submissions, err := a.Queries.ListSubmissions(r.Context(), p.ID)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		stamps, err := a.projectStamps(r, a.Queries, p.ID)
		if err != nil {
			respond.ServerError(w, r, err)
			return
		}
		pp := publicProjectJSON{ID: p.ID, Name: p.Name, Description: p.Description, RepoURL: p.RepoUrl, DemoURL: p.DemoUrl,
			ScreenshotURL: p.ScreenshotUrl, Category: p.Category, Hardware: p.Hardware, Status: publicBuilding,
			Stamps: stamps, Ships: []publicShipJSON{}, CreatedAt: p.CreatedAt}
		for i, s := range submissions { // newest first
			switch {
			case s.Status == db.SubmissionStatusApproved:
				pp.Status = publicApproved
				ship := publicShipJSON{ID: s.ID, Status: publicApproved, ShippedAt: s.SubmittedAt, ApprovedAt: s.ReviewedAt}
				if s.ApprovedSeconds != nil {
					pp.ApprovedSeconds += int64(*s.ApprovedSeconds)
					ship.ApprovedSeconds = new(int64(*s.ApprovedSeconds))
				}
				pp.Ships = append(pp.Ships, ship)
			case i == 0 && inReview(s.Status):
				if pp.Status == publicBuilding {
					pp.Status = publicInReview
				}
				pp.Ships = append(pp.Ships, publicShipJSON{ID: s.ID, Status: publicInReview, ShippedAt: s.SubmittedAt})
			}
		}
		for i := range pp.Ships {
			pp.Ships[i].Number = len(pp.Ships) - i
		}
		out.ApprovedSeconds += pp.ApprovedSeconds
		out.Projects = append(out.Projects, pp)
	}
	out.Corkboard = corkboard(person.Corkboard, out.Collection)
	respond.JSON(w, http.StatusOK, out)
}
