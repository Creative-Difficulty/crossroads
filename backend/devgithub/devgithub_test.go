package devgithub_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/scherepi/crossroads-backend/devgithub"
)

// Reads of repos not owned by "dev-…" go to Real, with the token, under the
// path after where the fake is mounted; dev ones stay made up.
func TestPassThrough(t *testing.T) {
	var asked, auth string
	real := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked, auth = r.URL.RequestURI(), r.Header.Get("Authorization")
		w.Header().Set("X-RateLimit-Remaining", "59")
		io.WriteString(w, `{"real":true}`)
	}))
	defer real.Close()
	router := chi.NewRouter()
	router.Mount("/dev/github", (&devgithub.Fake{Real: real.URL, Token: "t0ken"}).Routes())
	srv := httptest.NewServer(router)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/dev/github/repos/Someone/thing/git/trees/HEAD?recursive=1")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != `{"real":true}` || asked != "/repos/Someone/thing/git/trees/HEAD?recursive=1" || auth != "Bearer t0ken" ||
		resp.Header.Get("X-RateLimit-Remaining") != "59" {
		t.Errorf("a real repo: got %q, asked %q with %q", body, asked, auth)
	}

	asked = ""
	resp, err = http.Get(srv.URL + "/dev/github/repos/dev-ada/thing")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || asked != "" {
		t.Errorf("a dev repo: got %d, and asked GitHub for %q", resp.StatusCode, asked)
	}
}
