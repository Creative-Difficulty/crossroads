// Package devhackatime is a stand-in for Hackatime for local development, so
// the whole submit → review → stamps flow can be tried without real tracked
// time. It's only mounted when DEV_MODE=1 (see main.go).
//
// Time added from the dev panel is saved to a file (see New), so it survives
// restarts. When it didn't, a restart dropped everyone back to the starter
// time while their ships stayed in the database, and since the backend never
// pays out more than Hackatime reports, nothing could be shipped until the
// lost time was added again.
package devhackatime

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/scherepi/crossroads-backend/auth"
	"github.com/scherepi/crossroads-backend/respond"
)

// Everyone starts with these, so there's something to link right away.
var starter = map[string]int{
	"crossroads-game": 14 * 3600,
	"personal-site":   6 * 3600,
	"discord-bot":     2*3600 + 30*60,
}

type Fake struct {
	mu   sync.Mutex
	time map[string]map[string]int // slack ID → project → seconds
	ai   map[string]map[string]int // the part of time that was AI coding
	file string
}

// saved is what the file holds. Files from before AI time hold only time.
type saved struct {
	Time map[string]map[string]int `json:"time"`
	AI   map[string]map[string]int `json:"ai"`
}

// New loads the time saved in file, if there is any, and saves to it
// whenever time is added. An empty file name keeps time in memory only.
func New(file string) *Fake {
	f := &Fake{time: map[string]map[string]int{}, ai: map[string]map[string]int{}, file: file}
	if file == "" {
		return f
	}
	data, err := os.ReadFile(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		log.Printf("dev hackatime: reading %s: %v", file, err)
	default:
		var s saved
		err := json.Unmarshal(data, &s)
		switch {
		case err == nil && s.Time != nil:
			f.time = s.Time
			if s.AI != nil {
				f.ai = s.AI
			}
		case err == nil:
			err = json.Unmarshal(data, &f.time)
		}
		if err != nil {
			log.Printf("dev hackatime: reading %s: %v", file, err)
		}
	}
	return f
}

// save writes everyone's time to the file. Call it with mu held.
func (f *Fake) save() {
	if f.file == "" {
		return
	}
	data, err := json.Marshal(saved{Time: f.time, AI: f.ai})
	if err == nil {
		err = os.MkdirAll(filepath.Dir(f.file), 0o755)
	}
	if err == nil {
		tmp := f.file + ".tmp"
		if err = os.WriteFile(tmp, data, 0o644); err == nil {
			err = os.Rename(tmp, f.file)
		}
	}
	if err != nil {
		log.Printf("dev hackatime: saving %s: %v", f.file, err)
	}
}

func (f *Fake) projects(slackID string) map[string]int {
	p, ok := f.time[slackID]
	if !ok {
		p = map[string]int{}
		for name, s := range starter {
			p[name] = s
		}
		f.time[slackID] = p
	}
	return p
}

// Routes are mounted at /dev/hackatime.
func (f *Fake) Routes() chi.Router {
	r := chi.NewRouter()
	// What the real hackatime client calls (BaseURL is pointed here).
	r.Get("/api/v1/users/{slackID}/stats", f.stats)
	r.Get("/api/v1/users/{slackID}/heartbeats/spans", f.spans)
	// For the frontend's dev panel. Acts on the signed-in person.
	r.Get("/mine", f.mine)
	r.Post("/mine", f.add)
	return r
}

func (f *Fake) stats(w http.ResponseWriter, r *http.Request) {
	slackID := chi.URLParam(r, "slackID")
	var filter []string
	if v := r.URL.Query().Get("filter_by_project"); v != "" {
		filter = strings.Split(v, ",")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	// Only the AI coding: just its total, like the real thing.
	if r.URL.Query().Get("filter_by_category") == "ai coding" && r.URL.Query().Get("total_seconds") == "true" {
		ai := 0
		for name, s := range f.ai[slackID] {
			if filter == nil || slices.Contains(filter, name) {
				ai += s
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]float64{"total_seconds": float64(ai)})
		return
	}
	type project struct {
		Name         string  `json:"name"`
		TotalSeconds float64 `json:"total_seconds"`
	}
	list := []project{}
	total := 0
	for name, s := range f.projects(slackID) {
		if filter != nil && !slices.Contains(filter, name) {
			continue
		}
		list = append(list, project{name, float64(s)})
		total += s
	}
	slices.SortFunc(list, func(a, b project) int { return strings.Compare(a.Name, b.Name) })
	var body struct {
		Data struct {
			TotalSeconds float64   `json:"total_seconds"`
			UserID       string    `json:"user_id"`
			Projects     []project `json:"projects"`
		} `json:"data"`
		TrustFactor struct {
			TrustLevel string `json:"trust_level"`
		} `json:"trust_factor"`
	}
	body.Data.TotalSeconds = float64(total)
	body.Data.Projects = list
	body.Data.UserID = fakeUserID(slackID)
	body.TrustFactor.TrustLevel = "green"
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

// spans has no record of when the time happened, so each project's time is
// spread over start_date to end_date: one session in the middle of each of up
// to 30 equal stretches, so commits in between get some of it (the review
// page's time per commit). Without a window, it's one span that ends now.
func (f *Fake) spans(w http.ResponseWriter, r *http.Request) {
	slackID := chi.URLParam(r, "slackID")
	filter := strings.Split(r.URL.Query().Get("filter_by_project"), ",")
	start, startErr := time.Parse(time.RFC3339, r.URL.Query().Get("start_date"))
	end, endErr := time.Parse(time.RFC3339, r.URL.Query().Get("end_date"))
	f.mu.Lock()
	defer f.mu.Unlock()
	type span struct {
		StartTime float64 `json:"start_time"`
		EndTime   float64 `json:"end_time"`
		Duration  float64 `json:"duration"`
	}
	out := []span{}
	for name, s := range f.projects(slackID) {
		if !slices.Contains(filter, name) || s <= 0 {
			continue
		}
		if startErr != nil || endErr != nil || !end.After(start) {
			now := float64(time.Now().Unix())
			out = append(out, span{now - float64(s), now, float64(s)})
			continue
		}
		n := min(30, max(1, int(end.Sub(start).Hours()/24)))
		stretch := end.Sub(start) / time.Duration(n)
		each := min(time.Duration(s)*time.Second/time.Duration(n), stretch)
		for i := range n {
			from := start.Add(stretch*time.Duration(i) + (stretch-each)/2)
			out = append(out, span{float64(from.Unix()), float64(from.Add(each).Unix()), each.Seconds()})
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string][]span{"spans": out})
}

type mineProject struct {
	Name      string `json:"name"`
	Seconds   int    `json:"seconds"`
	AISeconds int    `json:"ai_seconds"` // the part of Seconds that was AI coding
}

func (f *Fake) mine(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	if user == nil || user.SlackID == nil {
		respond.Error(w, http.StatusUnauthorized, "Sign in first.")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []mineProject{}
	for name, s := range f.projects(*user.SlackID) {
		out = append(out, mineProject{name, s, f.ai[*user.SlackID][name]})
	}
	slices.SortFunc(out, func(a, b mineProject) int { return strings.Compare(a.Name, b.Name) })
	respond.JSON(w, http.StatusOK, out)
}

// add takes {"name": "my-project", "seconds": 3600} and adds that much time to
// the signed-in person's Hackatime project, creating it if it's new. With
// "ai": true, it's AI coding.
func (f *Fake) add(w http.ResponseWriter, r *http.Request) {
	user := auth.User(r.Context())
	if user == nil || user.SlackID == nil {
		respond.Error(w, http.StatusUnauthorized, "Sign in first.")
		return
	}
	var body struct {
		Name    string `json:"name"`
		Seconds int    `json:"seconds"`
		AI      bool   `json:"ai"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		respond.Error(w, http.StatusBadRequest, "Send {\"name\", \"seconds\", \"ai\"}.")
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || strings.Contains(body.Name, ",") || body.Seconds <= 0 || body.Seconds > 200*3600 {
		respond.Error(w, http.StatusUnprocessableEntity, "Give a project name without commas and between 1 second and 200 hours.")
		return
	}
	f.mu.Lock()
	f.projects(*user.SlackID)[body.Name] += body.Seconds
	if body.AI {
		if f.ai[*user.SlackID] == nil {
			f.ai[*user.SlackID] = map[string]int{}
		}
		f.ai[*user.SlackID][body.Name] += body.Seconds
	}
	f.save()
	f.mu.Unlock()
	f.mine(w, r)
}

// fakeUserID makes up a Hackatime account number for a Slack ID, the same
// one every time, so dev Telescreen links have something in them.
func fakeUserID(slackID string) string {
	n := 0
	for _, c := range slackID {
		n = (n*31 + int(c)) % 90000
	}
	return strconv.Itoa(10000 + n)
}
