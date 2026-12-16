package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/adrg/xdg"

	"github.com/adegoodyer/renovate/internal/attention"
	"github.com/adegoodyer/renovate/internal/kube"
	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

var testNow = time.Date(2026, 12, 13, 13, 41, 0, 0, time.UTC)

type result struct {
	out, errOut string
	code        int
	target      kube.Target
	opened      int
	closed      int
}

// run executes the command line against a fake operator with fixed jobs.
func run(t *testing.T, version, jobs string, args ...string) result {
	t.Helper()
	return runAgainst(t, context.Background(), func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/version":
			_, _ = w.Write([]byte(`{"version":"` + version + `"}`))
		case "/api/v1/renovatejobs":
			_, _ = w.Write([]byte(jobs))
		default:
			http.NotFound(w, r)
		}
	}, args...)
}

// changes are the requests that change something, by the command that may
// send them.
var changes = map[string][]string{
	"run":      {"/api/v1/renovate", "/api/v1/renovate/all"},
	"discover": {"/api/v1/discovery/start"},
	"cancel":   {"/api/v1/renovate/cancel"},
	"suspend":  {"/api/v1/renovatejob/suspend"},
	"resume":   {"/api/v1/renovatejob/suspend"},
}

// runAgainst executes the command line against handler, and fails the test
// if the command sends anything but a GET or its own changes.
func runAgainst(t *testing.T, ctx context.Context, handler http.HandlerFunc, args ...string) result {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	xdg.Reload()
	t.Cleanup(xdg.Reload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && !slices.Contains(changes[args[0]], r.URL.Path) {
			t.Errorf("sent %s %s", r.Method, r.URL)
		}
		handler(w, r)
	}))
	defer srv.Close()
	var res result
	var out, errOut bytes.Buffer
	a := newApp(&out, &errOut)
	a.now = func() time.Time { return testNow }
	a.poll, a.quiet = time.Millisecond, 50*time.Millisecond
	a.open = func(_ context.Context, target kube.Target) (*tunnel, error) {
		res.target = target
		res.opened++
		return &tunnel{url: srv.URL, close: func() { res.closed++ }, problem: func() string { return "" }}, nil
	}
	res.code = a.run(ctx, "renovate test", args)
	res.out, res.errOut = out.String(), errOut.String()
	if res.opened != res.closed {
		t.Errorf("opened %d tunnels, closed %d", res.opened, res.closed)
	}
	return res
}

func fixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/renovatejobs.json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestStatusTable(t *testing.T) {
	res := run(t, "7.2.0", fixture(t), "status", "--context", "home")
	if res.code != 0 || res.errOut != "" {
		t.Fatalf("exit %d, stderr %q", res.code, res.errOut)
	}
	want := `   REPO              JOB     LAST RUN         TOOK    NEXT       OPEN PRS  MERGED  CREATED  UPDATED
✓  acme/infra        infra   6d ago           41s     in 16h
!  acme/shop         apps    29m ago          12m 1s  in 19m            1       1        -        1
▸  acme/web          apps    running for 40m          in 19m
✗  acme/web          infra   failed 13d ago   2m 3s   in 16h
-  (no repos found)  paused                           suspended

Needs attention
  ✗  acme/web   the last run failed
  ✗  acme/web   missed the run due Mon 7 Dec 06:00
  !  acme/shop  13 warnings: Error obtaining docker token; Package lookup failures
  !  acme/shop  2 updates waiting for approval

4 repos, 2 needing attention
`
	if res.out != want {
		t.Errorf("got:\n%s\nwant:\n%s", res.out, want)
	}
}

func TestHeldBackUpdatesAreNotOpenPRs(t *testing.T) {
	jobs := `[{"name":"apps","namespace":"renovate-operator","cronExpression":"0 6 * * *","nextSchedule":"2026-12-14T06:00:00Z","platform":"github","projects":[
		{"name":"acme/shop","lastTransition":"2026-12-13T13:40:00Z","duration":"9s","status":"completed","renovateResultStatus":"done",
		 "prActivity":{"created":1,"unchanged":2,"prs":[
			{"branch":"renovate/go-1.x","number":7,"title":"Update Go","action":"created"},
			{"branch":"renovate/chart-10.x","number":5,"title":"Update chart","action":"unchanged"},
			{"branch":"renovate/go-modules","title":"Update modules","action":"unchanged"}]}}]}]`
	res := run(t, "7.2.0", jobs, "status", "acme/shop", "--context", "home")
	want := `   REPO       JOB   LAST RUN  TOOK  NEXT    OPEN PRS  MERGED  CREATED  UPDATED
✓  acme/shop  apps  1m ago    9s    in 16h         2       -        1        -

Pull requests for acme/shop
  #7  created    Update Go       https://github.com/acme/shop/pull/7
  #5  unchanged  Update chart    https://github.com/acme/shop/pull/5
      waiting    Update modules  renovate/go-modules

As of each repo's last run
  acme/shop  1m ago

2 open pull requests in 1 repo
`
	if res.out != want {
		t.Errorf("got:\n%s\nwant:\n%s", res.out, want)
	}

	res = run(t, "7.2.0", jobs, "status", "--json", "--context", "home")
	var rep report
	if err := json.Unmarshal([]byte(res.out), &rep); err != nil {
		t.Fatal(err)
	}
	if prs := rep.Jobs[0].Repos[0].PRs; prs.Unchanged != 1 || prs.Waiting != 1 || prs.List[2].Action != "waiting" {
		t.Errorf("got %+v", prs)
	}
}

func TestPRFooterSaysWhenAListIsFromTheRunBefore(t *testing.T) {
	jobs := `[{"name":"apps","namespace":"renovate-operator","cronExpression":"0 6 * * *","nextSchedule":"2026-12-14T06:00:00Z","platform":"github","projects":[
		{"name":"acme/shop","lastTransition":"2026-12-13T13:40:00Z","status":"running",
		 "prActivity":{"unchanged":1,"needsApproval":1,"prs":[
			{"branch":"renovate/chart-10.x","number":5,"title":"Update chart","action":"unchanged"},
			{"branch":"renovate/pg-19.x","title":"Update postgres","action":"needs-approval"}]}}]}]`
	res := run(t, "7.2.0", jobs, "status", "apps", "--context", "home")
	want := `As of each repo's last run
  acme/shop  running for 1m  listed from the run before

1 open pull request, 1 update waiting for approval in 1 repo · 1 repo, 1 needing attention
`
	if !strings.HasSuffix(res.out, want) {
		t.Errorf("got:\n%s\nwant it to end:\n%s", res.out, want)
	}
}

func TestCountColours(t *testing.T) {
	style := term.Style{Enabled: true}
	cells := prCounts(&prReport{Merged: 1, Created: 2, Updated: 3})
	want := []string{"5", style.Merged("1"), style.Created("2"), style.Updated("3")}
	for i, cell := range cells {
		if got := colourCount(style, firstCount+i, cell); got != want[i] {
			t.Errorf("count %d: got %q, want %q", i, got, want[i])
		}
	}
	if got := colourCount(style, firstCount+1, "     -"); got != style.Dim("     -") {
		t.Errorf("no merges: got %q", got)
	}
}

func TestStateColours(t *testing.T) {
	style := term.Style{Enabled: true}
	for state, want := range map[operator.State]string{
		operator.StateFailed: style.Red("x"), operator.StateRunning: style.Cyan("x"),
		operator.StateScheduled: style.Cyan("x"), operator.StateCompleted: "x",
	} {
		if got := colourCell(style, repoRow{repo: &repoReport{State: state}}, lastRunCol, "x"); got != want {
			t.Errorf("%s: got %q, want %q", state, got, want)
		}
	}
	if got := colourCell(style, repoRow{job: jobReport{Suspended: true}}, nextCol, "x"); got != style.Yellow("x") {
		t.Errorf("suspended: got %q", got)
	}
}

func TestSummary(t *testing.T) {
	style := term.Style{Enabled: true}
	fine := repoRow{repo: &repoReport{}}
	warned := repoRow{repo: &repoReport{Attention: []attention.Finding{{Severity: attention.Minor}}}}
	failed := repoRow{repo: &repoReport{Attention: []attention.Finding{{Severity: attention.Serious}}}}
	rejected := repoRow{job: jobReport{Attention: []attention.Finding{{Severity: attention.Serious}}}}
	for _, tc := range []struct {
		rows []repoRow
		want string
	}{
		{nil, "0 repos"},
		{[]repoRow{fine}, style.Green("1 repo, all fine")},
		{[]repoRow{fine, warned}, style.Yellow("2 repos, 1 needing attention")},
		{[]repoRow{warned, failed, fine}, style.Red("3 repos, 2 needing attention")},
		{[]repoRow{failed, warned}, style.Red("2 repos, 2 needing attention")},
		{[]repoRow{rejected}, style.Red("0 repos, 1 job without repos needing attention")},
		{[]repoRow{rejected, warned}, style.Red("1 repo, 1 needing attention, 1 job without repos needing attention")},
	} {
		if got := summary(style, tc.rows); got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
	}
}

func TestStatusTargets(t *testing.T) {
	for _, tc := range []struct {
		target  string
		want    []string
		notWant []string
	}{
		{"infra", []string{"acme/infra", "acme/web"}, []string{"acme/shop"}},
		{"acme/web", []string{"apps", "infra", "No open pull requests · 2 repos, 1 needing attention"}, []string{"acme/shop", "acme/infra"}},
		{"acme/shop", []string{"https://github.com/acme/shop/pull/476", "As of each repo's last run\n  acme/shop  29m ago", "1 open pull request in 1 repo · 1 repo, 1 needing attention"}, []string{"acme/web"}},
	} {
		res := run(t, "7.2.0", fixture(t), "status", tc.target, "--context", "home")
		if res.code != 0 {
			t.Errorf("%s: exit %d: %s", tc.target, res.code, res.errOut)
		}
		for _, s := range tc.want {
			if !strings.Contains(res.out, s) {
				t.Errorf("%s: no %q in:\n%s", tc.target, s, res.out)
			}
		}
		for _, s := range tc.notWant {
			if strings.Contains(res.out, s) {
				t.Errorf("%s: unexpected %q in:\n%s", tc.target, s, res.out)
			}
		}
	}
}

func TestStatusUnknownTarget(t *testing.T) {
	// A bare repo name is a job, so it must not match acme/shop.
	res := run(t, "7.2.0", fixture(t), "status", "shop", "--context", "home")
	if res.code != exitCannot || !strings.Contains(res.errOut, `no job "shop" - the operator has: apps, infra, paused`) {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
	res = run(t, "7.2.0", fixture(t), "status", "acme/nope", "--context", "home")
	if res.code != exitCannot || !strings.Contains(res.errOut, "acme/infra, acme/shop, acme/web") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}

func TestStatusStripsControlCharacters(t *testing.T) {
	res := run(t, "7.2.0", fixture(t), "status", "acme/shop", "--context", "home")
	if strings.Contains(res.out, "\x1b") {
		t.Errorf("a PR title's escape codes reached the terminal:\n%q", res.out)
	}
}

func TestStatusJSON(t *testing.T) {
	res := run(t, "7.2.0", fixture(t), "status", "--json", "--context", "home")
	var rep struct {
		OperatorVersion string
		Jobs            []struct {
			Name              string
			NextRun           *time.Time
			MissedRunsChecked bool
			Attention         []any
			Repos             []struct {
				Name      string
				Attention []struct{ Severity, Message string }
			}
		}
	}
	if err := json.Unmarshal([]byte(res.out), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.OperatorVersion != "7.2.0" || len(rep.Jobs) != 3 || len(rep.Jobs[0].Repos[0].Attention) != 2 {
		t.Errorf("got %+v", rep)
	}
	if rep.Jobs[2].NextRun != nil || !rep.Jobs[0].MissedRunsChecked {
		t.Errorf("suspended job's next run or the missed-run check is wrong: %+v", rep.Jobs)
	}
	if strings.Contains(res.out, ": null,\n      \"attention\"") || rep.Jobs[0].Attention == nil {
		t.Error("an empty attention list is null")
	}
}

func TestContextIsRequired(t *testing.T) {
	res := run(t, "7.2.0", fixture(t), "status")
	if res.code != exitCannot || res.opened != 0 || !strings.Contains(res.errOut, "which cluster?") {
		t.Errorf("exit %d, opened %d, stderr %q", res.code, res.opened, res.errOut)
	}
}

func TestFlagsOverrideConfig(t *testing.T) {
	path := t.TempDir() + "/c.yaml"
	if err := os.WriteFile(path, []byte("context: home\nnamespace: one\nservice: op\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := run(t, "7.2.0", "[]", "status", "-c", path)
	if want := (kube.Target{Context: "home", Namespace: "one", Service: "op"}); res.target != want {
		t.Errorf("got %+v, want %+v", res.target, want)
	}
	res = run(t, "7.2.0", "[]", "status", "-c", path, "--context", "away", "-n", "two")
	if want := (kube.Target{Context: "away", Namespace: "two", Service: "op"}); res.target != want {
		t.Errorf("got %+v, want %+v", res.target, want)
	}
}

func TestClusterSettingsFollowTheContext(t *testing.T) {
	path := t.TempDir() + "/c.yaml"
	if err := os.WriteFile(path, []byte("context: home\nclusters:\n  away:\n    namespace: two\n    service: op\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args []string
		want kube.Target
	}{
		{nil, kube.Target{Context: "home", Namespace: "renovate-operator"}},
		{[]string{"--context", "away"}, kube.Target{Context: "away", Namespace: "two", Service: "op"}},
		{[]string{"--context", "away", "-n", "three"}, kube.Target{Context: "away", Namespace: "three", Service: "op"}},
	} {
		res := run(t, "7.2.0", "[]", append([]string{"status", "-c", path}, tc.args...)...)
		if res.target != tc.want {
			t.Errorf("%v: got %+v, want %+v", tc.args, res.target, tc.want)
		}
	}
}

func TestOtherOperatorVersionWarns(t *testing.T) {
	res := run(t, "8.0.0", fixture(t), "status", "--context", "home")
	if res.code != 0 || !strings.Contains(res.errOut, "the operator is 8.0.0") || !strings.Contains(res.out, "acme/shop") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}

func TestUnexpectedAnswerFails(t *testing.T) {
	for _, body := range []string{`<html>`, `{}`, `null`, `[{"title":"x"}]`, `[{"name":"a","namespace":"b","repositories":[]}]`,
		`[{"name":"a","namespace":"b","projects":[{"name":"x/y","state":"completed"}]}]`} {
		res := run(t, "7.2.0", body, "status", "--context", "home")
		if res.code != exitCannot || res.out != "" || !strings.Contains(res.errOut, "its API may have changed") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", body, res.code, res.out, res.errOut)
		}
	}
}
