// Package devlapse fakes the two Lapse procedures Crossroads reads
// (lapse/), for dev mode, so nothing asks the real Lapse about made-up
// people.
//
//   - Every Hackatime project has two public timelapses, owned by the
//     Hackatime account asked about, and with a program key (as Lapse does
//     with admin:read) an unlisted one as well.
//   - A timelapse ID made of a Slack ID, an underscore and anything else
//     (U0123ABC_desk1) is an unlisted timelapse owned by that Slack ID, for
//     linking: link one with your own Slack ID, or someone else's to see it
//     refused. One with "_held" in it was withheld by Lapse's staff
//     (U0123ABC_held). An ID starting with "gone" is one Lapse doesn't have.
//
// The videos are a CC0 sample from MDN.
package devlapse

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

const sampleVideo = "https://interactive-examples.mdn.mozilla.net/media/cc0-videos/flower.mp4"

type Fake struct {
	mu     sync.Mutex
	owners map[string]owner // timelapses handed out by project, by ID
}

type owner struct{ hackatimeID, slackID string }

func New() *Fake { return &Fake{owners: map[string]owner{}} }

func (f *Fake) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/api/hackatime/timelapsesForProject", f.forProject)
	r.Get("/api/timelapse/query", f.query)
	return r
}

func (f *Fake) forProject(w http.ResponseWriter, r *http.Request) {
	hkt, project := r.URL.Query().Get("hackatimeUserId"), r.URL.Query().Get("projectKey")
	keyed := strings.HasPrefix(r.Header.Get("Authorization"), "Bearer pk_lapse_")
	var out []map[string]any
	for i := range 3 {
		if i == 2 && !keyed {
			break
		}
		h := fnv.New32a()
		fmt.Fprintf(h, "%s/%s/%d", hkt, project, i)
		id := fmt.Sprintf("dev%09d", h.Sum32()%1e9)
		f.mu.Lock()
		f.owners[id] = owner{hackatimeID: hkt}
		f.mu.Unlock()
		// Sessions in the last fortnight: 2h and 45m public, 1h30m unlisted.
		created := time.Now().Add(-time.Duration([]int{3, 9, 5}[i]) * 24 * time.Hour).Truncate(time.Hour)
		out = append(out, timelapse(id, fmt.Sprintf("%s, session %d", project, i+1), []string{"PUBLIC", "PUBLIC", "UNLISTED"}[i], created, []int{7200, 2700, 5400}[i], owner{hackatimeID: hkt}, ""))
	}
	write(w, map[string]any{"count": len(out), "timelapses": out})
}

func (f *Fake) query(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	f.mu.Lock()
	o, known := f.owners[id]
	f.mu.Unlock()
	blocker := ""
	switch {
	case known:
	case strings.HasPrefix(id, "gone"):
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "NOT_FOUND", "message": "Couldn't find that timelapse!"})
		return
	case strings.Contains(id, "_"):
		o = owner{slackID: id[:strings.Index(id, "_")]}
		if strings.Contains(id, "_held") {
			blocker = "This timelapse was withheld by Lapse staff."
		}
	default:
		w.WriteHeader(http.StatusNotFound)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "NOT_FOUND", "message": "Couldn't find that timelapse!"})
		return
	}
	created := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	write(w, map[string]any{"timelapse": timelapse(id, "Soldering the board", "UNLISTED", created, 5400, o, blocker)})
}

func timelapse(id, name, visibility string, created time.Time, seconds int, o owner, blocker string) map[string]any {
	var hkt, slack, block any
	if o.hackatimeID != "" {
		hkt = o.hackatimeID
	}
	if o.slackID != "" {
		slack = o.slackID
	}
	if blocker != "" {
		block = blocker
	}
	return map[string]any{
		"id": id, "name": name, "description": "", "visibility": visibility,
		"createdAt": created.UnixMilli(), "duration": seconds, "isDraft": false, "comments": []any{},
		"playbackUrl": sampleVideo, "downloadUrl": sampleVideo, "thumbnailUrl": nil, "blocker": block,
		"owner": map[string]any{"id": "devowner", "handle": "dev-maker", "displayName": "Dev Maker", "hackatimeId": hkt, "slackId": slack},
	}
}

func write(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "data": data})
}
