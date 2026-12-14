// Package hcb talks to HCB, Hack Club's bank, through its v4 API: card grants
// from the Crossroads organization to the people who bought grants in the
// shop (api/hcbgrants.go).
//
// HCB has no API keys. Crossroads is an OAuth app, and one of the org's
// managers approves it once; every call after that acts as them, with an
// access token that lasts two hours and a refresh token that gets new ones.
// HCB has no sandbox either: every grant moves real money and emails a real
// person, so only the real site may have a client (main.go).
//
// The v4 API has no public docs. This follows hackclub/hcb's source:
// app/controllers/api/v4/card_grants_controller.rb and Doorkeeper's routes.
package hcb

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	ClientID     string
	ClientSecret string
	// Where HCB sends the manager back after they approve: exactly the
	// redirect URI the app was registered with.
	RedirectURL string
	// The scopes to ask for, space-separated. Empty asks for the app's
	// defaults, whatever HCB set it up with.
	Scopes  string
	BaseURL string // defaults to https://hcb.hackclub.com
}

type Client struct {
	cfg  Config
	http *http.Client
}

func New(cfg Config) *Client {
	cfg.BaseURL = strings.TrimSuffix(cmp.Or(cfg.BaseURL, "https://hcb.hackclub.com"), "/")
	return &Client{cfg: cfg, http: &http.Client{
		Timeout: 30 * time.Second,
		// Never follow a redirect: a 307 would send the client secret, a
		// code or a refresh token on to wherever it points.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Error is HCB answering with something other than success.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("hcb: %d %s", e.Status, e.Message) }

// Refused is whether HCB certainly didn't do what was asked: it turned the
// request down (a 4xx other than a rate limit). Anything else, a 5xx, a
// timeout, a dropped connection, might have happened anyway, and HCB has no
// idempotency keys to make trying again safe.
func Refused(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status >= 400 && e.Status < 500 && e.Status != http.StatusTooManyRequests
}

// AuthorizeURL is HCB's page where a manager approves Crossroads.
func (c *Client) AuthorizeURL(state string) string {
	q := url.Values{
		"client_id":     {c.cfg.ClientID},
		"redirect_uri":  {c.cfg.RedirectURL},
		"response_type": {"code"},
		"state":         {state},
	}
	if c.cfg.Scopes != "" {
		q.Set("scope", c.cfg.Scopes)
	}
	return c.cfg.BaseURL + "/api/v4/oauth/authorize?" + q.Encode()
}

type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"-"`
	Scope        string    `json:"scope"`
}

// Exchange trades the code HCB sent back with the manager for tokens.
func (c *Client) Exchange(ctx context.Context, code string) (Token, error) {
	tok, err := c.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {c.cfg.RedirectURL}})
	if err == nil && tok.RefreshToken == "" {
		// Without one the connection would stop working in two hours.
		return Token{}, errors.New("hcb: no refresh token in the response")
	}
	return tok, err
}

// Refresh gets a new access token. HCB revokes the old refresh token once
// the new access token is used, so the new one has to be kept.
func (c *Client) Refresh(ctx context.Context, refreshToken string) (Token, error) {
	return c.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
}

func (c *Client) token(ctx context.Context, form url.Values) (Token, error) {
	form.Set("client_id", c.cfg.ClientID)
	form.Set("client_secret", c.cfg.ClientSecret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/api/v4/oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return Token{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		Token
		ExpiresIn int64 `json:"expires_in"`
	}
	if err := c.send(req, &out); err != nil {
		return Token{}, err
	}
	if out.AccessToken == "" {
		return Token{}, errors.New("hcb: no access token in the response")
	}
	// Doorkeeper's tokens last two hours; take a minute off so one is never
	// used as it runs out.
	out.Token.ExpiresAt = time.Now().Add(time.Duration(cmp.Or(out.ExpiresIn, 7200))*time.Second - time.Minute)
	return out.Token, nil
}

// Revoke tells HCB to stop honouring a token, access or refresh, so a
// disconnected or replaced connection can't be used again.
func (c *Client) Revoke(ctx context.Context, token string) error {
	form := url.Values{"token": {token}, "client_id": {c.cfg.ClientID}, "client_secret": {c.cfg.ClientSecret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/api/v4/oauth/revoke", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return c.send(req, nil)
}

// User is the HCB account a token acts as.
type User struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (c *Client) Me(ctx context.Context, accessToken string) (User, error) {
	var u User
	err := c.do(ctx, accessToken, http.MethodGet, "/api/v4/user", nil, &u)
	return u, err
}

// NewCardGrant is a card grant to send. Locks are comma-separated lists, as
// HCB takes them.
type NewCardGrant struct {
	AmountCents              int64  `json:"amount_cents"`
	Email                    string `json:"email"`
	Purpose                  string `json:"purpose,omitempty"` // 30 characters at most
	MerchantLock             string `json:"merchant_lock,omitempty"`
	CategoryLock             string `json:"category_lock,omitempty"`
	KeywordLock              string `json:"keyword_lock,omitempty"`
	InviteMessage            string `json:"invite_message,omitempty"`
	Instructions             string `json:"instructions,omitempty"`
	OneTimeUse               bool   `json:"one_time_use,omitempty"`
	PreAuthorizationRequired bool   `json:"pre_authorization_required,omitempty"`
	// YYYY-MM-DD, at most two years away. Empty uses the org's default.
	ExpirationAt string `json:"expiration_at,omitempty"`
}

// MaxPurpose is the longest purpose HCB takes.
const MaxPurpose = 30

type CardGrant struct {
	ID          string `json:"id"` // cdg_...
	AmountCents int64  `json:"amount_cents"`
	Email       string `json:"email"`
	Purpose     string `json:"purpose"`
	Status      string `json:"status"` // active, canceled or expired
	CardID      string `json:"card_id"`
	CreatedAt   string `json:"created_at"`
}

// CreateCardGrant sends a grant from org (its public ID or slug). HCB takes
// the money out of the org straight away and emails the person; they make
// the card themselves.
func (c *Client) CreateCardGrant(ctx context.Context, accessToken, org string, g NewCardGrant) (CardGrant, error) {
	var out CardGrant
	err := c.do(ctx, accessToken, http.MethodPost, "/api/v4/organizations/"+url.PathEscape(org)+"/card_grants", g, &out)
	return out, err
}

// ListCardGrants is every card grant org has sent, newest first.
func (c *Client) ListCardGrants(ctx context.Context, accessToken, org string) ([]CardGrant, error) {
	var out []CardGrant
	err := c.do(ctx, accessToken, http.MethodGet, "/api/v4/organizations/"+url.PathEscape(org)+"/card_grants", nil, &out)
	return out, err
}

func (c *Client) do(ctx context.Context, accessToken, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.send(req, out)
}

func (c *Client) send(req *http.Request, out any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		return &Error{Status: resp.StatusCode, Message: errorMessage(b)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("hcb: reading the response: %w", err)
	}
	return nil
}

// errorMessage pulls what went wrong out of HCB's error bodies:
// {"error": "invalid_operation", "messages": [...]}, or Doorkeeper's
// {"error": ..., "error_description": ...}.
func errorMessage(b []byte) string {
	var e struct {
		Error       string   `json:"error"`
		Description string   `json:"error_description"`
		Messages    []string `json:"messages"`
	}
	if json.Unmarshal(b, &e) != nil || e.Error == "" {
		s := strings.TrimSpace(string(b))
		if len(s) > 300 {
			s = s[:300]
		}
		return s
	}
	parts := []string{e.Error}
	if e.Description != "" {
		parts = append(parts, e.Description)
	}
	parts = append(parts, e.Messages...)
	return strings.Join(parts, ": ")
}
