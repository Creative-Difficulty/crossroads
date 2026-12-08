// Package robert talks to Robert (Primary Reviews), Hack Club's fraud review
// desk on Telescreen: https://telescreen.hackclub.com/robert/docs. Crossroads
// sends it each ship at the fraud check, the Fraud Squad scores it, and
// Crossroads records how it ended (api/robert.go).
//
// The API key belongs to one event, Crossroads', so no call names an event.
package robert

import (
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Project states.
const (
	AwaitingReview  = "awaiting_review"  // no fraud reviewer has scored it yet
	AwaitingOutcome = "awaiting_outcome" // scored above 4: waiting on Crossroads
	RejectedFraud   = "rejected_fraud"   // scored 4 or below: final
	Decided         = "decided"          // the organizer recorded the outcome: final
)

// DeflateField is the review field the Fraud Squad fills in with how many
// hours to cut. The event's review field has to have this key.
const DeflateField = "deflateHours"

type Config struct {
	Token   string // the event's API key, ysws_...
	BaseURL string // defaults to https://telescreen.hackclub.com
}

type Client struct {
	token   string
	baseURL string
	http    *http.Client
}

func New(cfg Config) *Client {
	return &Client{
		token:   cfg.Token,
		baseURL: strings.TrimSuffix(cmp.Or(cfg.BaseURL, "https://telescreen.hackclub.com"), "/"),
		http:    &http.Client{Timeout: 20 * time.Second},
	}
}

// Error is Robert turning a request down.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("robert: %d %s", e.Status, e.Message) }

// Permanent is whether trying the same request again can't help: Robert
// said what's wrong with it. Rate limits and Robert's own failures can.
func (e *Error) Permanent() bool {
	return e.Status == http.StatusBadRequest || e.Status == http.StatusNotFound || e.Status == http.StatusConflict
}

type Window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type Submitter struct {
	SlackID string `json:"slackId,omitempty"`
}

// NewProject is a ship to send. Hackatime projects only: Crossroads' hardware
// projects track their time on Hackatime too.
type NewProject struct {
	Name              string    `json:"name"`
	CodeURL           string    `json:"codeUrl"`
	DemoURL           string    `json:"demoUrl,omitempty"`
	Submitter         Submitter `json:"submitter"`
	HackatimeProjects []string  `json:"hackatimeProjects"`
	// Only time in here is credited: the ship's own time, so a project's
	// second ship isn't credited the first one's hours too.
	Window     Window `json:"window"`
	ExternalID string `json:"externalId"` // the ship's ID, so sending it twice is safe
}

type Review struct {
	TrustScore int `json:"trustScore"`
	// The Fraud Squad's justification: the shared one, if the event has
	// Shared justification on. Otherwise it can hold fraud intel.
	Note   *string        `json:"note"`
	Fields map[string]any `json:"fields"`
	At     time.Time      `json:"at"`
}

// DeflateSeconds is the Fraud Squad's "hours to cut", in seconds, or 0.
func (r *Review) DeflateSeconds() int32 {
	if r == nil {
		return 0
	}
	hours, _ := r.Fields[DeflateField].(float64)
	if !(hours > 0) { // NaN too
		return 0
	}
	// No ship has more seconds than an int32 holds, and converting more
	// than that would wrap around to a negative cut.
	if hours >= math.MaxInt32/3600 {
		return math.MaxInt32
	}
	return int32(hours*3600 + 0.5)
}

type Outcome struct {
	Status string    `json:"status"` // approved or rejected
	Reason *string   `json:"reason"`
	At     time.Time `json:"at"`
}

type Project struct {
	ID         string   `json:"id"`
	ExternalID *string  `json:"externalId"`
	State      string   `json:"state"`
	TrustScore *int     `json:"trustScore"`
	Review     *Review  `json:"review"`
	Outcome    *Outcome `json:"outcome"`
	// Seconds Robert credited the ship in its window; null until it has.
	CreditedSeconds *int `json:"creditedSeconds"`
}

// Submit sends a ship. Sending one again (the same ExternalID) gives back the
// project it made the first time.
func (c *Client) Submit(ctx context.Context, p NewProject) (Project, error) {
	var out struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	err := c.do(ctx, "POST", "/api/v1/ysws/projects", p, &out)
	return Project{ID: out.ID, State: out.State}, err
}

// Project reads one project.
func (c *Client) Project(ctx context.Context, id string) (Project, error) {
	var out struct {
		Project Project `json:"project"`
	}
	err := c.do(ctx, "GET", "/api/v1/ysws/projects/"+url.PathEscape(id), nil, &out)
	return out.Project, err
}

// List is one page of the event's projects in a state, newest first.
func (c *Client) List(ctx context.Context, state string, offset, limit int) (projects []Project, total int, err error) {
	q := url.Values{"state": {state}, "offset": {strconv.Itoa(offset)}, "limit": {strconv.Itoa(limit)}}
	var out struct {
		Total    int       `json:"total"`
		Projects []Project `json:"projects"`
	}
	err = c.do(ctx, "GET", "/api/v1/ysws/projects?"+q.Encode(), nil, &out)
	return out.Projects, out.Total, err
}

// SetOutcome records how a project the Fraud Squad passed ended: approved,
// or rejected with a reason.
func (c *Client) SetOutcome(ctx context.Context, id, status, reason string) error {
	body := map[string]string{"status": status}
	if reason != "" {
		body["reason"] = reason
	}
	return c.do(ctx, "POST", "/api/v1/ysws/projects/"+url.PathEscape(id)+"/outcome", body, nil)
}

// Delete withdraws a project nobody at Robert has reviewed or claimed.
func (c *Client) Delete(ctx context.Context, id, signedOffBy string) error {
	return c.do(ctx, "DELETE", "/api/v1/ysws/projects/"+url.PathEscape(id), map[string]string{"signedOffBy": signedOffBy}, nil)
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("robert: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("robert: reading the answer: %w", err)
	}
	if res.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		json.Unmarshal(data, &e)
		return &Error{Status: res.StatusCode, Message: cmp.Or(e.Message, http.StatusText(res.StatusCode))}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("robert: decoding the answer: %w", err)
	}
	return nil
}

// WebhookTolerance is how far a webhook's timestamp can be from now, so a
// captured one can't be replayed later.
const WebhookTolerance = 5 * time.Minute

// VerifyWebhook checks a webhook's X-Robert-Timestamp and X-Robert-Signature
// against its raw body: the signature is sha256= and the hex HMAC-SHA256 of
// "<timestamp>.<body>", keyed by the event's signing secret (whsec_...).
func VerifyWebhook(secret, timestamp, signature string, body []byte, now time.Time) bool {
	if secret == "" || timestamp == "" || signature == "" {
		return false
	}
	sent, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || sent < 0 {
		return false
	}
	if d := now.Sub(time.Unix(sent, 0)); d > WebhookTolerance || d < -WebhookTolerance {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(signature))
}
