package lapse

import "testing"

func TestParseID(t *testing.T) {
	for in, want := range map[string]string{
		"https://lapse.hackclub.com/timelapse/8DGAm6y2ozij":   "8DGAm6y2ozij",
		"lapse.hackclub.com/timelapse/8DGAm6y2ozij/":          "8DGAm6y2ozij",
		"https://lapse.hackclub.com/timelapse/8DGAm6y2ozij?x": "8DGAm6y2ozij",
		"  8DGAm6y2ozij ": "8DGAm6y2ozij",
		"https://evil.example.com/timelapse/8DGAm6y2ozij": "",
		"https://lapse.hackclub.com/user/8DGAm6y2ozij":    "",
		"https://lapse.hackclub.com/timelapse/a/b":        "",
		"":                  "",
		"not a link at all": "",
	} {
		if got := ParseID(in); got != want {
			t.Errorf("ParseID(%q) = %q, want %q", in, got, want)
		}
	}
}
