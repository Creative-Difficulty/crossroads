package main

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestRunsLocally(t *testing.T) {
	t.Setenv("KUBERNETES_SERVICE_HOST", "")
	for url, want := range map[string]bool{
		"http://localhost:8080/auth/hcacallback":           true,
		"http://LOCALHOST:5173/auth/hcacallback":           true,
		"http://127.0.0.1:8080/auth/hcacallback":           true,
		"http://[::1]:8080/auth/hcacallback":               true,
		"https://localhost:8080/auth/hcacallback":          false,
		"HTTPS://crossroads.hackclub.com/auth/hcacallback": false,
		"http://crossroads.hackclub.com/auth/hcacallback":  false,
		"http://192.168.1.20:8080/auth/hcacallback":        false,
		"http://localhost.evil.com/auth/hcacallback":       false,
		"": false,
	} {
		if got := runsLocally(url); got != want {
			t.Errorf("runsLocally(%q) = %v, want %v", url, got, want)
		}
	}

	t.Setenv("KUBERNETES_SERVICE_HOST", "10.96.0.1")
	if runsLocally("http://localhost:8080/auth/hcacallback") {
		t.Error("runsLocally is true inside Kubernetes")
	}
}

func TestDevSuperadminsStayOffTheRealSite(t *testing.T) {
	for _, site := range []string{realSite, realSite + "/"} {
		for _, id := range devSuperadmins {
			if slices.Contains(superadminsFor(site), id) {
				t.Errorf("%s is a superadmin on %s", id, site)
			}
		}
	}
	for _, site := range []string{"https://crossroads-crossroads-aa59b7.k.hackclub.dev", "http://localhost:8080"} {
		if got := superadminsFor(site); !slices.Equal(got, slices.Concat(superadmins, devSuperadmins)) {
			t.Errorf("superadmins on %s: got %v", site, got)
		}
	}
}

func TestSameOrigin(t *testing.T) {
	h := sameOrigin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, c := range []struct {
		name, method string
		headers      map[string]string
		want         int
	}{
		{"the site's own fetch", "POST", map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": "https://crossroads.hackclub.com"}, http.StatusNoContent},
		{"a form on another hackclub.com site", "POST", map[string]string{"Sec-Fetch-Site": "same-site", "Origin": "https://evil.hackclub.com"}, http.StatusForbidden},
		{"a form on another site", "POST", map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://evil.example"}, http.StatusForbidden},
		{"an old browser on another site", "DELETE", map[string]string{"Origin": "https://evil.hackclub.com"}, http.StatusForbidden},
		{"an old browser on the site", "POST", map[string]string{"Origin": "https://crossroads.hackclub.com"}, http.StatusNoContent},
		{"a script", "POST", nil, http.StatusNoContent},
		{"a link from another site", "GET", map[string]string{"Sec-Fetch-Site": "cross-site"}, http.StatusNoContent},
	} {
		req := httptest.NewRequest(c.method, "https://crossroads.hackclub.com/api/admin/users/1/stamp-adjustments", strings.NewReader("{}"))
		for k, v := range c.headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: got %d, want %d", c.name, rec.Code, c.want)
		}
	}
}
