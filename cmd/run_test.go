package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRepo is one repo at one look.
type fakeRepo struct{ name, status, since, extra string }

// runServer answers each look at job "apps" with the next entry of looks,
// then repeats the last, and records what was queued.
type runServer struct {
	mu     sync.Mutex
	looks  [][]fakeRepo
	job    string // more fields for the job
	log    http.HandlerFunc
	refuse int
	posts  []string
}

func (s *runServer) handle(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.Method == http.MethodPost:
		body, _ := io.ReadAll(r.Body)
		s.posts = append(s.posts, r.URL.Path+" "+string(body))
		if s.refuse != 0 {
			w.WriteHeader(s.refuse)
			_, _ = w.Write([]byte(`{"Message":"failed to run Renovate for project"}`))
			return
		}
		_, _ = w.Write([]byte(`{"message":"Renovate job triggered for project"}`))
	case r.URL.Path == "/api/v1/renovatejobs":
		var repos []string
		for _, x := range s.looks[0] {
			repos = append(repos, fmt.Sprintf(`{"name":%q,"status":%q,"lastTransition":%q%s}`, x.name, x.status, x.since, x.extra))
		}
		if len(s.looks) > 1 {
			s.looks = s.looks[1:]
		}
		_, _ = fmt.Fprintf(w, `[{"name":"apps","namespace":"ops"%s,"projects":[%s]}]`, s.job, strings.Join(repos, ","))
	case r.URL.Path == "/api/v1/logs":
		s.log(w, r)
	default:
		_, _ = w.Write([]byte(`{"version":"7.2.0"}`))
	}
}

func (s *runServer) run(t *testing.T, args ...string) result {
	t.Helper()
	return runAgainst(t, context.Background(), s.handle, append([]string{"run", "--context", "home"}, args...)...)
}

func one(status, since, extra string) []fakeRepo {
	return []fakeRepo{{"acme/web", status, since, extra}}
}

const queuedAt = "2026-12-13T12:59:55Z"

func TestRunRepo(t *testing.T) {
	s := &runServer{looks: [][]fakeRepo{one("completed", before, "")}}
	res := s.run(t, "acme/web")
	if res.code != 0 || !strings.Contains(res.out, "queued acme/web") {
		t.Errorf("exit %d, stdout %q, stderr %q", res.code, res.out, res.errOut)
	}
	if want := []string{`/api/v1/renovate {"namespace":"ops","project":"acme/web","renovateJob":"apps"}`}; !slices.Equal(s.posts, want) {
		t.Errorf("sent %q, want %q", s.posts, want)
	}
}

func TestRunRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, job, status string
		args              []string
		want              string
	}{
		{"running", "", "running", []string{"acme/web"}, "already running: renovate logs acme/web --follow"},
		{"suspended repo", `,"suspended":true`, "completed", []string{"acme/web"}, "job apps is suspended"},
		{"suspended job", `,"suspended":true`, "completed", []string{"apps"}, "job apps is suspended"},
		{"rejected", `,"accepted":false,"acceptedMessage":"image not allowed"`, "completed", []string{"acme/web"}, "image not allowed"},
		{"whole job busy", "", "running", []string{"apps"}, "nothing to queue"},
		{"unknown job", "", "completed", []string{"web"}, `no job "web"`},
		{"unknown repo", "", "completed", []string{"acme/nope"}, `no repo "acme/nope"`},
		{"--job with a job", "", "completed", []string{"apps", "--job", "apps"}, "--job goes with a repo"},
		{"no target", "", "completed", nil, "accepts 1 arg"},
	} {
		s := &runServer{looks: [][]fakeRepo{one(tc.status, before, "")}, job: tc.job}
		res := s.run(t, tc.args...)
		if res.code != exitCannot || !strings.Contains(res.errOut, tc.want) {
			t.Errorf("%s: exit %d, stderr %q", tc.name, res.code, res.errOut)
		}
		if len(s.posts) != 0 {
			t.Errorf("%s: sent %q", tc.name, s.posts)
		}
	}
}

func TestRunRefusedByTheOperator(t *testing.T) {
	s := &runServer{looks: [][]fakeRepo{one("completed", before, "")}, refuse: 500}
	res := s.run(t, "acme/web")
	if res.code != exitCannot || !strings.Contains(res.errOut, "failed to run Renovate") || strings.Contains(res.errOut, "queued all the same") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}

func TestRunWithNoAnswerMayHaveBeenQueued(t *testing.T) {
	s := &runServer{looks: [][]fakeRepo{one("completed", before, "")}}
	res := runAgainst(t, context.Background(), func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			panic(http.ErrAbortHandler)
		}
		s.handle(w, r)
	}, "run", "acme/web", "--context", "home")
	if res.code != exitCannot || !strings.Contains(res.errOut, "may have been queued all the same") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}

func TestRunRepoFollow(t *testing.T) {
	stale := one("completed", before, `,"duration":"9m 9s"`)
	for _, tc := range []struct {
		name   string
		looks  [][]fakeRepo
		code   int
		errOut string
	}{
		{"completes, after the cache catches up", [][]fakeRepo{stale, stale, stale, one("scheduled", queuedAt, ""), one("running", start, ""),
			one("running", start, ""), one("completed", finish, `,"duration":"1m 5s"`)}, 0, "run completed in 1m 5s\n"},
		{"fails", [][]fakeRepo{stale, one("scheduled", queuedAt, ""), one("running", start, ""), one("failed", finish, "")}, 1, "run failed"},
		{"was queued already", [][]fakeRepo{one("scheduled", before, ""), one("scheduled", queuedAt, ""), one("running", start, ""),
			one("completed", finish, "")}, 0, "run completed"},
		{"never reaches the queue", [][]fakeRepo{stale}, 2, "isn't in its queue"},
	} {
		s := &runServer{looks: tc.looks, log: stream(lineStart, lineEnd)}
		res := s.run(t, "acme/web", "--follow")
		if res.code != tc.code || !strings.Contains(res.errOut, tc.errOut) || strings.Contains(res.errOut, "9m 9s") {
			t.Errorf("%s: exit %d, stderr %q", tc.name, res.code, res.errOut)
		}
		if strings.Count(res.errOut, "waiting for it to start") != 1 {
			t.Errorf("%s: said it was queued more than once: %q", tc.name, res.errOut)
		}
		if wantLog := tc.code != exitCannot; strings.Contains(res.out, "Repository finished") != wantLog {
			t.Errorf("%s: stdout %q", tc.name, res.out)
		}
		if len(s.posts) != 1 {
			t.Errorf("%s: sent %q", tc.name, s.posts)
		}
	}
}

func TestRunJob(t *testing.T) {
	s := &runServer{looks: [][]fakeRepo{{
		{"acme/web", "completed", before, ""}, {"acme/busy", "running", start, ""},
		{"acme/api", "failed", before, ""}, {"acme/next", "scheduled", start, ""}}}}
	res := s.run(t, "apps")
	want := "skipped acme/busy - already running\nskipped acme/next - already queued\nqueued  acme/api\nqueued  acme/web\n"
	if res.code != 0 || res.out != want {
		t.Errorf("exit %d, got:\n%s", res.code, res.out)
	}
	// Only what was listed, so nothing runs that the user wasn't told about.
	path, body, _ := strings.Cut(s.posts[0], " ")
	var sent struct{ Projects []string }
	if err := json.Unmarshal([]byte(body), &sent); err != nil || path != "/api/v1/renovate/all" || !slices.Equal(sent.Projects, []string{"acme/api", "acme/web"}) {
		t.Errorf("sent %q, %v", s.posts, err)
	}
}

func TestRunJobFollow(t *testing.T) {
	look := func(api, web fakeRepo) []fakeRepo {
		api.name, web.name = "acme/api", "acme/web"
		return []fakeRepo{api, web}
	}
	old := fakeRepo{status: "completed", since: before}
	queued := fakeRepo{status: "scheduled", since: queuedAt}
	going := fakeRepo{status: "running", since: start}
	done := fakeRepo{status: "completed", since: finish, extra: `,"duration":"1m"`}

	s := &runServer{looks: [][]fakeRepo{look(old, old), look(old, old), look(queued, queued), look(going, queued), look(done, going), look(done, done)}}
	res := s.run(t, "apps", "-f")
	want := `queued  acme/api
queued  acme/web
acme/api  started
acme/api  completed in 1m
acme/web  started
acme/web  completed in 1m
2 of 2 runs completed
`
	if res.code != 0 || res.out != want {
		t.Errorf("exit %d, stderr %q, got:\n%s", res.code, res.errOut, res.out)
	}

	for name, end := range map[string]struct {
		repo fakeRepo
		text string
	}{
		"failed":   {fakeRepo{status: "failed", since: finish}, "acme/web  failed"},
		"requeued": {fakeRepo{status: "scheduled", since: finish}, "acme/web  ended, result unknown"},
	} {
		s := &runServer{looks: [][]fakeRepo{look(old, old), look(queued, queued), look(done, going), look(done, end.repo)}}
		res := s.run(t, "apps", "-f")
		if res.code != exitRunFailed || !strings.Contains(res.out, end.text) || !strings.Contains(res.out, "1 of 2 runs completed") {
			t.Errorf("%s: exit %d, stderr %q, got:\n%s", name, res.code, res.errOut, res.out)
		}
	}

	s = &runServer{looks: [][]fakeRepo{look(old, old)}}
	if res := s.run(t, "apps", "-f"); res.code != exitCannot || !strings.Contains(res.errOut, "aren't in its queue") {
		t.Errorf("never queued: exit %d, stderr %q", res.code, res.errOut)
	}
}

func TestInterruptedRunSaysItCarriesOn(t *testing.T) {
	s := &runServer{looks: [][]fakeRepo{one("completed", before, ""), one("scheduled", queuedAt, "")}}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	res := runAgainst(t, ctx, s.handle, "run", "acme/web", "-f", "--context", "home")
	if res.code != exitInterrupted || !strings.Contains(res.errOut, "the run carries on") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}
