package cmd

import (
	"encoding/json"
	"strings"
	"testing"
)

const prJobs = `[
 {"name":"apps","namespace":"renovate-operator","cronExpression":"0 * * * *","nextSchedule":"2026-12-13T14:00:00Z","platform":"github","projects":[
  {"name":"acme/shop","lastTransition":"2026-12-13T13:12:00Z","duration":"9s","status":"completed","renovateResultStatus":"done",
   "prActivity":{"automerged":1,"created":1,"updated":1,"needsApproval":1,"unchanged":2,"truncated":true,"prs":[
    {"branch":"renovate/runner-2.x","number":2,"title":"Update runner","action":"automerged"},
    {"branch":"renovate/go-1.x","number":7,"title":"Update Go","action":"created"},
    {"branch":"renovate/chart-10.x","number":5,"title":"Update chart","action":"updated"},
    {"branch":"renovate/postgres-19.x","title":"Update Postgres to v19","action":"needs-approval"},
    {"branch":"renovate/lint","number":3,"title":"Update lint","action":"unchanged"},
    {"branch":"renovate/go-modules","title":"Update modules","action":"unchanged"}]}},
  {"name":"acme/web","lastTransition":"2026-12-13T13:01:00Z","status":"running",
   "prActivity":{"unchanged":1,"prs":[{"branch":"renovate/node-26.x","number":9,"title":"Update Node","action":"unchanged"}]}}]},
 {"name":"infra","namespace":"renovate-operator","cronExpression":"0 6 * * *","platform":"github","suspended":true,"projects":[
  {"name":"acme/infra","lastTransition":"2026-12-12T13:41:00Z","duration":"41s","status":"completed","renovateResultStatus":"done",
   "prActivity":{"unchanged":1,"prs":[{"branch":"renovate/aws-6.x","number":12,"title":"Update aws","action":"unchanged"}]}},
  {"name":"acme/quiet","lastTransition":"2026-12-12T13:41:00Z","duration":"5s","status":"completed","renovateResultStatus":"done",
   "prActivity":{"prs":[]}}]}]`

func TestPRList(t *testing.T) {
	res := run(t, "7.2.0", prJobs, "pr", "--context", "home")
	if res.code != 0 || res.errOut != "" {
		t.Fatalf("exit %d, stderr %q", res.code, res.errOut)
	}
	want := `     acme/shop   needs-approval  Update Postgres to v19  renovate/postgres-19.x
#7   acme/shop   created         Update Go               https://github.com/acme/shop/pull/7
#5   acme/shop   updated         Update chart            https://github.com/acme/shop/pull/5
#12  acme/infra  unchanged       Update aws              https://github.com/acme/infra/pull/12
#3   acme/shop   unchanged       Update lint             https://github.com/acme/shop/pull/3
#9   acme/web    unchanged       Update Node             https://github.com/acme/web/pull/9

...and more in acme/shop: the operator lists only the first ones

As of each repo's last run
  acme/infra  24h ago          job suspended
  acme/shop   29m ago
  acme/web    running for 40m  listed from the run before

5 open pull requests, 1 update waiting for approval in 3 repos
`
	if res.out != want {
		t.Errorf("got:\n%s\nwant:\n%s", res.out, want)
	}
}

func TestPRTargets(t *testing.T) {
	for _, tc := range []struct {
		args    []string
		summary string
		absent  string
	}{
		{[]string{"pr", "infra"}, "1 open pull request in 1 repo", "acme/shop"},
		{[]string{"pr", "acme/web"}, "1 open pull request in 1 repo", "acme/infra"},
		{[]string{"pr", "acme/quiet"}, "No open pull requests", "As of"},
		{[]string{"pr", "--state", "merged"}, "1 merged pull request in 1 repo", "Update Go"},
		{[]string{"pr", "-s", "waiting"}, "1 update waiting in 1 repo", "Update Go"},
		{[]string{"pr", "--state", "all"}, "6 pull requests, 2 updates without one yet in 3 repos", "\n\n\n"},
	} {
		res := run(t, "7.2.0", prJobs, append(tc.args, "--context", "home")...)
		if res.code != 0 {
			t.Errorf("%v: exit %d, stderr %q", tc.args, res.code, res.errOut)
			continue
		}
		lines := strings.Split(strings.TrimSpace(res.out), "\n")
		if got := lines[len(lines)-1]; got != tc.summary {
			t.Errorf("%v: last line %q, want %q", tc.args, got, tc.summary)
		}
		if strings.Contains(res.out, tc.absent) {
			t.Errorf("%v: has %q:\n%s", tc.args, tc.absent, res.out)
		}
	}
}

func TestPRErrors(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"pr", "nope"}, `no job "nope"`},
		{[]string{"pr", "acme/nope"}, `no repo "acme/nope"`},
		{[]string{"pr", "--state", "closed"}, `--state "closed"`},
	} {
		res := run(t, "7.2.0", prJobs, append(tc.args, "--context", "home")...)
		if res.code != 2 || !strings.Contains(res.errOut, tc.want) {
			t.Errorf("%v: exit %d, stderr %q, want 2 and %q", tc.args, res.code, res.errOut, tc.want)
		}
	}
}

func TestPRJSON(t *testing.T) {
	res := run(t, "7.2.0", prJobs, "pr", "--json", "--context", "home")
	var rows []prListRow
	if err := json.Unmarshal([]byte(res.out), &rows); err != nil {
		t.Fatalf("%v:\n%s", err, res.out)
	}
	if len(rows) != 6 {
		t.Fatalf("got %d rows, want 6", len(rows))
	}
	first, second := rows[0], rows[1]
	if first.Action != "needs-approval" || first.Number != 0 || first.URL != "" || first.Branch != "renovate/postgres-19.x" {
		t.Errorf("first row %+v", first)
	}
	if second.Number != 7 || second.Repo != "acme/shop" || second.Job != "apps" || second.URL != "https://github.com/acme/shop/pull/7" || second.AsOf == nil {
		t.Errorf("second row %+v", second)
	}
	if web := rows[5]; web.Repo != "acme/web" || web.AsOf != nil {
		t.Errorf("a running repo's row should have no asOf: %+v", web)
	}

	res = run(t, "7.2.0", prJobs, "pr", "acme/quiet", "--json", "--context", "home")
	if strings.TrimSpace(res.out) != "[]" {
		t.Errorf("empty list as %q, want []", res.out)
	}
}

func TestPRRepoInTwoJobsIsListedOnce(t *testing.T) {
	jobs := `[
	 {"name":"old","namespace":"renovate-operator","cronExpression":"0 6 * * *","platform":"github","projects":[
	  {"name":"acme/shop","lastTransition":"2026-12-10T06:00:00Z","duration":"9s","status":"completed",
	   "prActivity":{"unchanged":1,"prs":[{"branch":"renovate/go-1.x","number":4,"title":"Update Go to 1.26","action":"unchanged"}]}}]},
	 {"name":"new","namespace":"renovate-operator","cronExpression":"0 6 * * *","platform":"github","projects":[
	  {"name":"acme/shop","lastTransition":"2026-12-13T06:00:00Z","duration":"9s","status":"completed",
	   "prActivity":{"created":1,"prs":[{"branch":"renovate/go-1.x","number":7,"title":"Update Go to 1.27","action":"created"}]}}]}]`
	res := run(t, "7.2.0", jobs, "pr", "--json", "--context", "home")
	var rows []prListRow
	if err := json.Unmarshal([]byte(res.out), &rows); err != nil {
		t.Fatalf("%v:\n%s", err, res.out)
	}
	if len(rows) != 1 || rows[0].Number != 7 || rows[0].Job != "new" {
		t.Errorf("got %+v, want only #7 from the newer run", rows)
	}
}
