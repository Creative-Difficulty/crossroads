package api

// Profiles: everyone signed in can see anyone's projects as postcards, with
// the special stamps stuck on them, and find people by name.
//
// A profile shows only what's meant for other people: the name they go by
// (the one they chose, or else just their first name, as the top bar shows
// it), their Slack picture, and each project's card: name, description,
// links, screenshot and stamps. Not ships, feedback, reviewers' notes or
// Hackatime. A project that was hard-rejected isn't shown, and nor is
// whether a ship was rejected: a project is "approved" once any ship of it
// was, "in review" while one is, and otherwise "building".

import (
	"errors"
	"net/http"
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
	ID              int64   `json:"id"`
	Name            string  `json:"name"`
	SlackID         *string `json:"slack_id"` // for their Slack picture
	Projects        int64   `json:"projects"`
	ApprovedSeconds int64   `json:"approved_seconds"`
}

// listPeople is GET /people?q=: people with a project to show, the most
// approved hours first, or those whose name has q in it. Admins only, for
// now: everyone else gets to a profile by its link.
func (a *API) listPeople(w http.ResponseWriter, r *http.Request) {
	params := db.ListPeopleParams{Limit: peopleShown}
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
			Projects: row.Projects, ApprovedSeconds: row.ApprovedSeconds})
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
	CreatedAt       time.Time         `json:"created_at"`
}

type profileJSON struct {
	ID              int64               `json:"id"`
	Name            string              `json:"name"`
	SlackID         *string             `json:"slack_id"`
	JoinedAt        time.Time           `json:"joined_at"`
	ApprovedSeconds int64               `json:"approved_seconds"`
	Mine            bool                `json:"mine"`     // it's the viewer's own
	Projects        []publicProjectJSON `json:"projects"` // newest first
}

// getPerson is GET /people/{userID}: their profile.
func (a *API) getPerson(w http.ResponseWriter, r *http.Request) {
	viewer := auth.User(r.Context())
	id, ok := idParam(w, r, "userID")
	if !ok {
		return
	}
	person, err := a.Queries.GetUser(r.Context(), id)
	if errors.Is(err, pgx.ErrNoRows) {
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
		JoinedAt: person.CreatedAt, Mine: person.ID == viewer.ID, Projects: []publicProjectJSON{}}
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
			Stamps: stamps, CreatedAt: p.CreatedAt}
		for i, s := range submissions { // newest first
			switch {
			case s.Status == db.SubmissionStatusApproved:
				pp.Status = publicApproved
				if s.ApprovedSeconds != nil {
					pp.ApprovedSeconds += int64(*s.ApprovedSeconds)
				}
			case i == 0 && inReview(s.Status) && pp.Status == publicBuilding:
				pp.Status = publicInReview
			}
		}
		out.ApprovedSeconds += pp.ApprovedSeconds
		out.Projects = append(out.Projects, pp)
	}
	respond.JSON(w, http.StatusOK, out)
}
