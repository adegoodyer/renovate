package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// jobLook is job "apps" at one look.
type jobLook struct {
	discovery string
	repos     []string
}

// discoverServer answers each look with the next entry of looks, then
// repeats the last, and records what was asked for.
func discoverServer(looks []jobLook, extra string, posts *[]string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			body, _ := io.ReadAll(r.Body)
			*posts = append(*posts, r.URL.Path+" "+string(body))
			_, _ = w.Write([]byte(`{"message":"discovery job started"}`))
		case r.URL.Path == "/api/v1/renovatejobs":
			var repos []string
			for _, n := range looks[0].repos {
				repos = append(repos, fmt.Sprintf(`{"name":%q,"status":"completed"}`, n))
			}
			_, _ = fmt.Fprintf(w, `[{"name":"apps","namespace":"ops","discoveryStatus":%q%s,"projects":[%s]}]`,
				looks[0].discovery, extra, strings.Join(repos, ","))
			if len(looks) > 1 {
				looks = looks[1:]
			}
		default:
			_, _ = w.Write([]byte(`{"version":"7.2.0"}`))
		}
	}
}

func TestDiscover(t *testing.T) {
	old, found := []string{"acme/web", "acme/old"}, []string{"acme/web", "acme/api"}
	for _, tc := range []struct {
		name        string
		looks       []jobLook
		code        int
		out, errOut string
	}{
		{"finds and drops repos, after the cache catches up",
			[]jobLook{{"completed", old}, {"completed", old}, {"running", old}, {"completed", old}, {"completed", found}}, 0,
			"new   acme/api - its first run is queued\ngone  acme/old\njob apps covers 2 repos\n", ""},
		{"repos show one at a time",
			[]jobLook{{"completed", nil}, {"running", nil}, {"completed", nil}, {"completed", found[:1]}, {"completed", found}}, 0,
			"new   acme/api - its first run is queued\nnew   acme/web - its first run is queued\njob apps covers 2 repos\n", ""},
		{"nothing new", []jobLook{{"completed", found}, {"running", found}, {"completed", found}}, 0, "nothing changed: job apps covers 2 repos\n", ""},
		{"the job's first", []jobLook{{"scheduled", nil}, {"completed", found[:1]}}, 0, "new   acme/web - its first run is queued\njob apps covers 1 repo\n", ""},
		{"one was running", []jobLook{{"running", nil}, {"completed", found[:1]}}, 0, "new   acme/web - its first run is queued\njob apps covers 1 repo\n", ""},
		{"fails", []jobLook{{"completed", old}, {"running", old}, {"failed", old}}, 1, "", "discovery failed: its pod's log says why (namespace ops, pod apps-discovery-...)\n"},
		{"failed before, and again", []jobLook{{"failed", old}, {"failed", old}, {"running", old}, {"failed", old}}, 1, "", "discovery failed"},
		{"never shows", []jobLook{{"completed", old}}, 2, "", "no discovery of job apps has shown"},
	} {
		var posts []string
		res := runAgainst(t, context.Background(), discoverServer(tc.looks, "", &posts), "discover", "apps", "--context", "home")
		if res.code != tc.code || res.out != tc.out || !strings.Contains(res.errOut, tc.errOut) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, res.code, res.out, res.errOut)
		}
		if want := []string{`/api/v1/discovery/start {"namespace":"ops","renovateJob":"apps"}`}; !slices.Equal(posts, want) {
			t.Errorf("%s: sent %q", tc.name, posts)
		}
	}
}

func TestDiscoverRefuses(t *testing.T) {
	for _, tc := range []struct{ name, job, target, want string }{
		{"suspended", `,"suspended":true`, "apps", "job apps is suspended"},
		{"rejected", `,"accepted":false,"acceptedMessage":"image not allowed"`, "apps", "image not allowed"},
		{"a repo", "", "acme/web", "name a job, not a repo: acme/web is in job apps"},
		{"unknown job", "", "web", `no job "web"`},
	} {
		var posts []string
		res := runAgainst(t, context.Background(), discoverServer([]jobLook{{"completed", []string{"acme/web"}}}, tc.job, &posts), "discover", tc.target, "--context", "home")
		if res.code != exitCannot || !strings.Contains(res.errOut, tc.want) || len(posts) != 0 {
			t.Errorf("%s: exit %d, stderr %q, sent %q", tc.name, res.code, res.errOut, posts)
		}
	}
}

func TestInterruptedDiscoverSaysItCarriesOn(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var posts []string
	serve := discoverServer([]jobLook{{"completed", nil}, {"running", nil}}, "", &posts)
	looks := 0
	res := runAgainst(t, ctx, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/renovatejobs" {
			if looks++; looks == 3 {
				cancel()
			}
		}
		serve(w, r)
	}, "discover", "apps", "--context", "home")
	if res.code != exitInterrupted || !strings.HasSuffix(res.errOut, "stopped watching: the discovery carries on\n") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}
