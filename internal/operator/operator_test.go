package operator

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestErrors(t *testing.T) {
	for _, tc := range []struct {
		code int
		body string
		want string
	}{
		{401, `{"error":"unauthorized"}`, "wants a login"},
		{302, ``, "wants a login"},
		{500, `{"Message":"failed to load renovatejobs","StatusCode":500,"Error":{}}`, "500 to /api/v1/renovatejobs: failed to load renovatejobs"},
		{502, `bad gateway`, "502"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "/auth/login")
			w.WriteHeader(tc.code)
			_, _ = w.Write([]byte(tc.body))
		}))
		_, err := New(srv.URL).Jobs(context.Background())
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%d: got %v, want %q", tc.code, err, tc.want)
		}
	}
}

func TestSupported(t *testing.T) {
	for v, want := range map[string]bool{"7.2.0": true, "v7.10.1": true, "6.9.0": false, "70.0.0": false, "dev": false, "7": false} {
		if Supported(v) != want {
			t.Errorf("%s: want %v", v, want)
		}
	}
}

func TestPRURL(t *testing.T) {
	for _, tc := range []struct{ platform, endpoint, repo, want string }{
		{"github", "https://api.github.com", "a/b", "https://github.com/a/b/pull/7"},
		{"", "", "a/b", "https://github.com/a/b/pull/7"},
		{"github", "https://ghe.example/api/v3/", "a/b", "https://ghe.example/a/b/pull/7"},
		{"gitlab", "https://gl.example/api/v4", "a/sub/b", "https://gl.example/a/sub/b/-/merge_requests/7"},
		{"gitlab", "", "a/b", "https://gitlab.com/a/b/-/merge_requests/7"},
		{"forgejo", "https://fj.example/api/v1", "a/b", "https://fj.example/a/b/pulls/7"},
		{"gitea", "", "a/b", ""},
		{"bitbucket", "", "a/b", "https://bitbucket.org/a/b/pull-requests/7"},
		{"bitbucket-server", "https://bb.example/rest/api/latest", "PRJ/b", "https://bb.example/projects/PRJ/repos/b/pull-requests/7"},
		{"bitbucket-server", "https://bb.example", "~me/b", "https://bb.example/users/me/repos/b/pull-requests/7"},
		{"azure", "https://x", "a/b", ""},
	} {
		if got := (Job{Platform: tc.platform, PlatformEndpoint: tc.endpoint}).PRURL(tc.repo, 7); got != tc.want {
			t.Errorf("%s %s: got %q, want %q", tc.platform, tc.endpoint, got, tc.want)
		}
	}
	if got := (Job{}).PRURL("a/b", 0); got != "" {
		t.Errorf("no number: got %q", got)
	}
}
