package robert

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"testing"
	"time"
)

func sign(secret, ts string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyWebhook(t *testing.T) {
	now := time.Unix(1790172157, 0)
	body := []byte(`{"event":"ping"}`)
	ts := strconv.FormatInt(now.Unix(), 10)
	good := sign("whsec_x", ts, body)
	cases := []struct {
		name            string
		secret, ts, sig string
		body            []byte
		now             time.Time
		want            bool
	}{
		{"signed", "whsec_x", ts, good, body, now, true},
		{"four minutes later", "whsec_x", ts, good, body, now.Add(4 * time.Minute), true},
		{"six minutes later", "whsec_x", ts, good, body, now.Add(6 * time.Minute), false},
		{"from the future", "whsec_x", ts, good, body, now.Add(-6 * time.Minute), false},
		{"another secret", "whsec_y", ts, good, body, now, false},
		{"changed body", "whsec_x", ts, good, []byte(`{"event":"pong"}`), now, false},
		{"no signature", "whsec_x", ts, "", body, now, false},
		{"no secret", "", ts, sign("", ts, body), body, now, false},
		{"not a number", "whsec_x", "soon", sign("whsec_x", "soon", body), body, now, false},
	}
	for _, c := range cases {
		if got := VerifyWebhook(c.secret, c.ts, c.sig, c.body, c.now); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDeflateSeconds(t *testing.T) {
	for _, c := range []struct {
		review *Review
		want   int32
	}{
		{nil, 0},
		{&Review{}, 0},
		{&Review{Fields: map[string]any{DeflateField: 1.5}}, 5400},
		{&Review{Fields: map[string]any{DeflateField: -2.0}}, 0},
		{&Review{Fields: map[string]any{DeflateField: "2"}}, 0},
	} {
		if got := c.review.DeflateSeconds(); got != c.want {
			t.Errorf("%+v: %d, want %d", c.review, got, c.want)
		}
	}
}
