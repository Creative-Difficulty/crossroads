// Package devhcb is a stand-in for HCB for local development, so sending
// grants can be tried end to end without real money: connecting, sending by
// hand, automatic sending, and HCB failing. It's only mounted when
// DEV_MODE=1, and in dev mode the backend talks to nothing else (main.go).
//
// It answers the same paths as HCB's v4 API (package hcb), under /dev/hcb.
// /dev/hcb itself is a page listing the grants it has "sent", with buttons to
// make the next one fail.
package devhcb

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

// What the next card grant does, set from the page.
const (
	modeOK = ""
	// HCB turns it down: nothing is sent.
	modeRefuse = "refuse"
	// HCB makes the grant, then the answer is lost, as with a timeout.
	modeLostMade = "lost-made"
	// The request fails before HCB makes anything, but Crossroads can't
	// tell that apart from lost-made.
	modeLostNotMade = "lost-not-made"
)

type grant struct {
	ID          string    `json:"id"`
	AmountCents int64     `json:"amount_cents"`
	Email       string    `json:"email"`
	Purpose     string    `json:"purpose"`
	Status      string    `json:"status"`
	CardID      *string   `json:"card_id"`
	CreatedAt   time.Time `json:"created_at"`
	// Not in HCB's answer: what else Crossroads sent, for the page.
	Sent map[string]any `json:"-"`
}

type Fake struct {
	mu     sync.Mutex
	grants []grant
	next   string
	tokens int
}

func New() *Fake { return &Fake{} }

func (f *Fake) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/", f.page)
	r.Post("/next", f.setNext)
	r.Post("/reset", f.reset)
	r.Get("/api/v4/oauth/authorize", f.authorize)
	r.Post("/api/v4/oauth/token", f.token)
	r.Get("/api/v4/user", f.user)
	r.Post("/api/v4/oauth/revoke", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, http.StatusOK, map[string]any{}) })
	r.Post("/api/v4/organizations/{org}/card_grants", f.createGrant)
	r.Get("/api/v4/organizations/{org}/card_grants", f.listGrants)
	return r
}

var approvePage = template.Must(template.New("approve").Parse(`<!doctype html>
<meta charset="utf-8"><title>Fake HCB</title>
<body style="font: 16px system-ui; max-width: 34em; margin: 4em auto">
<h1>Fake HCB</h1>
<p>Crossroads wants access to the organization's funds. This is the dev stand-in for HCB: nothing here is real.</p>
<p><a href="{{.Approve}}">Approve</a> · <a href="{{.Deny}}">Deny</a></p>
</body>`))

func (f *Fake) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || !(back.Hostname() == "localhost" || back.Hostname() == "127.0.0.1") {
		http.Error(w, "the dev HCB only sends people back to localhost", http.StatusBadRequest)
		return
	}
	link := func(k, v string) string {
		u := *back
		v2 := u.Query()
		v2.Set(k, v)
		v2.Set("state", q.Get("state"))
		u.RawQuery = v2.Encode()
		return u.String()
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	approvePage.Execute(w, map[string]string{"Approve": link("code", "dev-code"), "Deny": link("error", "access_denied")})
}

func (f *Fake) token(w http.ResponseWriter, r *http.Request) {
	r.ParseForm()
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		if r.PostForm.Get("code") != "dev-code" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
			return
		}
	case "refresh_token":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	}
	f.mu.Lock()
	f.tokens++
	n := f.tokens
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": fmt.Sprintf("dev-access-%d", n), "refresh_token": fmt.Sprintf("dev-refresh-%d", n),
		"token_type": "Bearer", "expires_in": 7200,
	})
}

func authorized(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Authorization"), "Bearer dev-access-")
}

func (f *Fake) user(w http.ResponseWriter, r *http.Request) {
	if !authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_auth"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": "usr_dev", "name": "Dev Manager", "email": "manager@hcb.test"})
}

func (f *Fake) createGrant(w http.ResponseWriter, r *http.Request) {
	if !authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_auth"})
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_json"})
		return
	}
	amount, _ := body["amount_cents"].(float64)
	email, _ := body["email"].(string)
	purpose, _ := body["purpose"].(string)
	if amount <= 0 || !strings.Contains(email, "@") || len([]rune(purpose)) > 30 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid_operation", "messages": []string{"Amount, email or purpose isn't valid"}})
		return
	}

	f.mu.Lock()
	mode := f.next
	f.next = modeOK
	var g grant
	if mode == modeOK || mode == modeLostMade {
		g = grant{
			ID: fmt.Sprintf("cdg_dev%d", len(f.grants)+1), AmountCents: int64(amount), Email: email, Purpose: purpose,
			Status: "active", CreatedAt: time.Now(), Sent: body,
		}
		f.grants = append(f.grants, g)
	}
	f.mu.Unlock()

	switch mode {
	case modeRefuse:
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid_operation", "messages": []string{"Insufficient funds (the dev HCB was told to refuse this one)"}})
	case modeLostMade, modeLostNotMade:
		http.Error(w, "upstream timed out (the dev HCB was told to lose this answer)", http.StatusGatewayTimeout)
	default:
		writeJSON(w, http.StatusCreated, g)
	}
}

func (f *Fake) listGrants(w http.ResponseWriter, r *http.Request) {
	if !authorized(r) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_auth"})
		return
	}
	f.mu.Lock()
	out := make([]grant, len(f.grants))
	for i, g := range f.grants {
		out[len(f.grants)-1-i] = g // newest first, as HCB does
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

var statusPage = template.Must(template.New("status").Parse(`<!doctype html>
<meta charset="utf-8"><title>Fake HCB</title>
<body style="font: 15px system-ui; max-width: 60em; margin: 2em auto">
<h1>Fake HCB</h1>
<p>The dev stand-in for HCB. Grants "sent" here go nowhere, and it forgets them when the backend restarts.</p>
<form method="post" action="/dev/hcb/next">
  <p>The next card grant:
  <select name="mode">
    <option value="" {{if eq .Next ""}}selected{{end}}>works</option>
    <option value="refuse" {{if eq .Next "refuse"}}selected{{end}}>is refused (insufficient funds)</option>
    <option value="lost-made" {{if eq .Next "lost-made"}}selected{{end}}>is made, but the answer is lost (Crossroads marks it unknown)</option>
    <option value="lost-not-made" {{if eq .Next "lost-not-made"}}selected{{end}}>fails before it's made, answer lost (also unknown)</option>
  </select>
  <button>Set</button></p>
</form>
<form method="post" action="/dev/hcb/reset"><button>Forget every grant</button></form>
<h2>Card grants ({{len .Grants}})</h2>
<table border="1" cellpadding="6" style="border-collapse: collapse">
<tr><th>ID</th><th>To</th><th>Amount</th><th>Purpose</th><th>Everything Crossroads sent</th><th>When</th></tr>
{{range .Grants}}<tr><td>{{.ID}}</td><td>{{.Email}}</td><td>{{.AmountCents}}¢</td><td>{{.Purpose}}</td><td><code>{{.Sent}}</code></td><td>{{.CreatedAt.Format "Jan 2 15:04:05"}}</td></tr>
{{else}}<tr><td colspan="6">None yet.</td></tr>{{end}}
</table>
</body>`))

func (f *Fake) page(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	data := struct {
		Next   string
		Grants []grant
	}{f.next, append([]grant(nil), f.grants...)}
	f.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	statusPage.Execute(w, data)
}

func (f *Fake) setNext(w http.ResponseWriter, r *http.Request) {
	mode := r.FormValue("mode")
	switch mode {
	case modeOK, modeRefuse, modeLostMade, modeLostNotMade:
	default:
		http.Error(w, "unknown mode", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.next = mode
	f.mu.Unlock()
	http.Redirect(w, r, "/dev/hcb", http.StatusSeeOther)
}

func (f *Fake) reset(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.grants, f.next = nil, modeOK
	f.mu.Unlock()
	http.Redirect(w, r, "/dev/hcb", http.StatusSeeOther)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
