package api

import (
	"testing"
	"time"
)

func TestReviewsText(t *testing.T) {
	for points, want := range map[float64]string{
		0.25: "¼ reviews", 1: "1 review", 1.25: "1¼ reviews", 2: "2 reviews", 12.5: "12½ reviews", 30.75: "30¾ reviews",
	} {
		if got := reviewsText(points); got != want {
			t.Errorf("reviewsText(%v) = %q, want %q", points, got, want)
		}
	}
}

func TestLastReviewLeadersDue(t *testing.T) {
	cases := []struct{ now, want string }{
		{"2026-12-02T13:00:00-05:00", "2026-12-02T12:00:00-05:00"}, // Wednesday afternoon
		{"2026-12-02T12:00:00-05:00", "2026-12-02T12:00:00-05:00"}, // Wednesday noon on the dot
		{"2026-12-02T11:59:00-05:00", "2026-11-29T12:00:00-05:00"}, // Wednesday morning: Sunday's
		{"2026-12-05T20:00:00-05:00", "2026-12-02T12:00:00-05:00"}, // Saturday
		{"2026-12-06T18:00:00Z", "2026-12-06T12:00:00-05:00"},      // Sunday 1 PM in New York, in UTC
		{"2026-11-02T09:00:00-05:00", "2026-11-01T12:00:00-05:00"}, // the Monday after the clocks went back
	}
	for _, c := range cases {
		now, _ := time.Parse(time.RFC3339, c.now)
		want, _ := time.Parse(time.RFC3339, c.want)
		if got := lastReviewLeadersDue(now); !got.Equal(want) {
			t.Errorf("lastReviewLeadersDue(%s) = %s, want %s", c.now, got.Format(time.RFC3339), c.want)
		}
	}
}
