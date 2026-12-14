package hcb

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestClient(t *testing.T) {
	var got struct {
		path, auth, contentType string
		form                    url.Values
		grant                   map[string]any
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth, got.contentType = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		switch r.URL.Path {
		case "/api/v4/oauth/token":
			r.ParseForm()
			got.form = r.PostForm
			json.NewEncoder(w).Encode(map[string]any{"access_token": "a", "refresh_token": "r", "expires_in": 7200})
		case "/api/v4/organizations/ysws-crossroads/card_grants":
			json.NewDecoder(r.Body).Decode(&got.grant)
			if got.grant["amount_cents"] == 999.0 {
				w.WriteHeader(422)
				w.Write([]byte(`{"error":"invalid_operation","messages":["Insufficient funds"]}`))
				return
			}
			w.WriteHeader(201)
			w.Write([]byte(`{"id":"cdg_abc","amount_cents":1500,"email":"a@b.c","status":"active","card_id":null}`))
		default:
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	c := New(Config{ClientID: "id", ClientSecret: "secret", RedirectURL: "https://x.test/cb", BaseURL: server.URL + "/"})
	ctx := context.Background()

	u, _ := url.Parse(c.AuthorizeURL("st"))
	if u.Path != "/api/v4/oauth/authorize" || u.Query().Get("client_id") != "id" || u.Query().Get("redirect_uri") != "https://x.test/cb" ||
		u.Query().Get("state") != "st" || u.Query().Get("response_type") != "code" || u.Query().Has("scope") {
		t.Errorf("authorize URL %s", u)
	}

	tok, err := c.Exchange(ctx, "code1")
	if err != nil || tok.AccessToken != "a" || tok.RefreshToken != "r" || time.Until(tok.ExpiresAt) < time.Hour {
		t.Fatalf("exchange: %+v %v", tok, err)
	}
	if got.form.Get("grant_type") != "authorization_code" || got.form.Get("code") != "code1" || got.form.Get("client_secret") != "secret" ||
		got.form.Get("redirect_uri") != "https://x.test/cb" {
		t.Errorf("token form %v", got.form)
	}
	if _, err := c.Refresh(ctx, "r0"); err != nil || got.form.Get("grant_type") != "refresh_token" || got.form.Get("refresh_token") != "r0" {
		t.Errorf("refresh form %v %v", got.form, err)
	}

	g, err := c.CreateCardGrant(ctx, "tok", "ysws-crossroads", NewCardGrant{AmountCents: 1500, Email: "a@b.c", Purpose: "p", OneTimeUse: true})
	if err != nil || g.ID != "cdg_abc" {
		t.Fatalf("create: %+v %v", g, err)
	}
	if got.auth != "Bearer tok" || got.contentType != "application/json" || got.grant["email"] != "a@b.c" ||
		got.grant["one_time_use"] != true || got.grant["purpose"] != "p" {
		t.Errorf("sent %+v", got)
	}
	// Settings left empty aren't sent, so HCB uses its defaults.
	for _, k := range []string{"merchant_lock", "expiration_at", "pre_authorization_required", "invite_message"} {
		if _, ok := got.grant[k]; ok {
			t.Errorf("sent empty %s", k)
		}
	}

	_, err = c.CreateCardGrant(ctx, "tok", "ysws-crossroads", NewCardGrant{AmountCents: 999, Email: "a@b.c"})
	if !Refused(err) || !strings.Contains(err.Error(), "Insufficient funds") {
		t.Errorf("refusal: %v", err)
	}
	if _, err := c.ListCardGrants(ctx, "tok", "nope"); Refused(err) || err == nil {
		t.Errorf("a 500 counts as refused: %v", err)
	}
	if Refused(errors.New("timeout")) || Refused(&Error{Status: 429}) {
		t.Error("a timeout or rate limit counts as refused")
	}
}
