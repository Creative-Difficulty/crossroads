package api_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/scherepi/crossroads-backend/devlapse"
	"github.com/scherepi/crossroads-backend/lapse"
)

// withLapse gives the API dev mode's fake Lapse (see devlapse): two public
// timelapses on every Hackatime project, and unlisted ones owned by the
// Slack ID their ID starts with.
func (e *env) withLapse(t *testing.T) {
	t.Helper()
	server := httptest.NewServer(devlapse.New().Routes())
	t.Cleanup(server.Close)
	e.api.Lapse = lapse.New(lapse.Config{BaseURL: server.URL})
}

// hardwareNamed is a Lapse / Hackatime hardware project's body: no category.
func hardwareNamed(name, hackatimeProject string) map[string]any {
	body := projectNamed(name, hackatimeProject)
	body["hardware"], body["journal_mode"] = true, "hackatime"
	body["repo_url"] = "https://github.com/dev-example/" + name
	delete(body, "category")
	return body
}

type lapseReport struct {
	Timelapses []struct {
		ID               string `json:"id"`
		Linked           bool   `json:"linked"`
		HackatimeProject string `json:"hackatime_project"`
		OwnerMatches     bool   `json:"owner_matches"`
		Seconds          int    `json:"seconds"`
		PlaybackURL      string `json:"playback_url"`
		Blocker          string `json:"blocker"`
		Visibility       string `json:"visibility"`
	} `json:"timelapses"`
	Seconds       int      `json:"seconds"`
	Missing       []string `json:"missing"`
	Error         string   `json:"error"`
	ListsUnlisted bool     `json:"lists_unlisted"`
}

// With a Lapse program key, a Hackatime project's unlisted timelapses show
// without the maker linking them; without one, only its public ones.
func TestLapseProgramKeyFindsUnlisted(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	reviewer := e.newReviewer(t)
	server := httptest.NewServer(devlapse.New().Routes())
	t.Cleanup(server.Close)
	user := e.newUser(t, "UKEY")
	p := e.createProject(t, user, hardwareNamed("clock", "ht-clock"))
	ship := e.submitHours(t, user, "UKEY", p, "ht-clock", 3*3600)

	for _, key := range []string{"", "pk_lapse_test"} {
		e.api.Lapse = lapse.New(lapse.Config{BaseURL: server.URL, ProgramKey: key})
		var d struct {
			Lapse lapseReport `json:"lapse"`
		}
		e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(ship), nil, &d)
		unlisted := 0
		for _, tl := range d.Lapse.Timelapses {
			if tl.Visibility == "UNLISTED" {
				unlisted++
			}
		}
		want, wantUnlisted := 2, 0
		if key != "" {
			want, wantUnlisted = 3, 1
		}
		if len(d.Lapse.Timelapses) != want || unlisted != wantUnlisted || d.Lapse.ListsUnlisted != (key != "") {
			t.Errorf("key %q: %d timelapses, %d unlisted, lists_unlisted %v; want %d, %d, %v",
				key, len(d.Lapse.Timelapses), unlisted, d.Lapse.ListsUnlisted, want, wantUnlisted, key != "")
		}
	}
}

func TestLinkingTimelapses(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	e.withLapse(t)
	user := e.newUser(t, "ULAPSE")
	body := hardwareNamed("clock", "ht-clock")
	p := e.createProject(t, user, body)
	path := "/api/projects/" + itoa(p.ID) + "/timelapses"

	e.mustCall(t, user, http.StatusOK, "POST", path, map[string]any{"link": "https://lapse.hackclub.com/timelapse/ULAPSE_desk1"}, nil)
	// Linking it again is fine; it's already there.
	e.mustCall(t, user, http.StatusOK, "POST", path, map[string]any{"link": "ULAPSE_desk1"}, nil)
	e.mustCall(t, user, http.StatusForbidden, "POST", path, map[string]any{"link": "https://lapse.hackclub.com/timelapse/UOTHER_desk"}, nil)
	e.mustCall(t, user, http.StatusBadRequest, "POST", path, map[string]any{"link": "https://lapse.hackclub.com/timelapse/gone12345678"}, nil)
	e.mustCall(t, user, http.StatusBadRequest, "POST", path, map[string]any{"link": "https://example.com/video.mp4"}, nil)

	// One timelapse backs one project.
	other := e.createProject(t, user, projectNamed("radio", "ht-radio"))
	e.mustCall(t, user, http.StatusConflict, "POST", "/api/projects/"+itoa(other.ID)+"/timelapses", map[string]any{"link": "ULAPSE_desk1"}, nil)
	// And only its maker can see or change a project's.
	stranger := e.newUser(t, "USTRANGER")
	e.mustCall(t, stranger, http.StatusNotFound, "POST", path, map[string]any{"link": "USTRANGER_x1"}, nil)

	e.hackatime.set("ULAPSE", "ht-clock", 3600)
	var got lapseReport
	e.mustCall(t, user, http.StatusOK, "GET", path, nil, &got)
	linked, found := 0, 0
	for _, tl := range got.Timelapses {
		if !tl.OwnerMatches {
			t.Errorf("%s isn't theirs", tl.ID)
		}
		if tl.Linked {
			linked++
		}
		if tl.HackatimeProject == "ht-clock" {
			found++
		}
	}
	if linked != 1 || found != 2 || got.Error != "" {
		t.Fatalf("got %d linked and %d on ht-clock (error %q): %+v", linked, found, got.Error, got)
	}

	// Not while reviewers are looking at them.
	e.submitHours(t, user, "ULAPSE", p, "ht-clock", 3*3600)
	e.mustCall(t, user, http.StatusConflict, "DELETE", path+"/ULAPSE_desk1", nil, nil)
}

func TestLapseChecks(t *testing.T) {
	e := newEnv(t)
	e.withOutsideChecks(t)
	e.withLapse(t)
	reviewer := e.newReviewer(t)

	// Hardware with timelapses: found on its Hackatime project, and linked.
	user := e.newUser(t, "UHW")
	body := hardwareNamed("synth", "ht-synth")
	p := e.createProject(t, user, body)
	e.mustCall(t, user, http.StatusOK, "POST", "/api/projects/"+itoa(p.ID)+"/timelapses", map[string]any{"link": "UHW_solder"}, nil)
	ship := e.submitHours(t, user, "UHW", p, "ht-synth", 4*3600)
	var d struct {
		checksDetail
		Lapse lapseReport `json:"lapse"`
	}
	e.mustCall(t, reviewer, http.StatusOK, "GET", "/api/review/submissions/"+itoa(ship), nil, &d)
	status := map[string]string{}
	for _, c := range d.Checks {
		status[c.ID] = c.Status
	}
	if status["lapse_recorded"] != "pass" || status["lapse_owner"] != "pass" {
		t.Errorf("checks: %v", status)
	}
	if _, ok := status["lapse_withheld"]; ok {
		t.Error("nothing was withheld")
	}
	if len(d.Lapse.Timelapses) != 3 || d.Lapse.Seconds != 7200+2700+5400 || d.Lapse.Timelapses[0].PlaybackURL == "" {
		t.Errorf("lapse: %+v", d.Lapse)
	}

	// One withheld by Lapse's staff is a fraud check that fails.
	held := e.newUser(t, "UHELD")
	body = hardwareNamed("lamp", "ht-lamp")
	p = e.createProject(t, held, body)
	e.mustCall(t, held, http.StatusOK, "POST", "/api/projects/"+itoa(p.ID)+"/timelapses", map[string]any{"link": "UHELD_held1"}, nil)
	_, status = e.checks(t, reviewer, e.submitHours(t, held, "UHELD", p, "ht-lamp", 3*3600))
	if status["lapse_withheld"] != "fail" {
		t.Errorf("withheld: %v", status)
	}

	// Software ships don't need timelapses.
	_, sw := e.shipLinks(t, "USW", "https://github.com/example/sw", "https://example.com/sw")
	if _, status := e.checks(t, reviewer, sw); status["lapse_recorded"] != "" {
		t.Errorf("software ship got lapse_recorded %q", status["lapse_recorded"])
	}

	// Lapse being down only says so: it doesn't send ships to fraud.
	e.api.Lapse = lapse.New(lapse.Config{BaseURL: "http://127.0.0.1:1"})
	down := e.newUser(t, "UDOWN")
	body = hardwareNamed("drone", "ht-drone")
	p = e.createProject(t, down, body)
	d2, status := e.checks(t, reviewer, e.submitHours(t, down, "UDOWN", p, "ht-drone", 3*3600))
	if status["lapse_recorded"] != "inconclusive" {
		t.Errorf("lapse down: %v", status)
	}
	for _, c := range d2.Checks {
		if c.Fraud && c.ID[:5] == "lapse" {
			t.Errorf("%s is a fraud check", c.ID)
		}
	}
}
