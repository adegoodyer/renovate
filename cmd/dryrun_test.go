package cmd

import (
	"slices"
	"strings"
	"testing"
)

const (
	dryQueued = `,"executionOptions":{"dryRun":true,"baseBranch":"new-config"}`
	// What the operator keeps showing: the last normal run's problems.
	oldIssues = `,"duration":"41s","logIssues":{"warnCount":13,"errorCount":2}`

	lineBranch = `{"level":30,"msg":"Dependency extraction complete","baseBranch":"new-config","time":"2026-12-13T13:00:02Z"}`
	lineMaster = `{"level":30,"msg":"Dependency extraction complete","baseBranch":"master","time":"2026-12-13T13:00:02Z"}`
	lineWould  = `{"level":30,"msg":"DRY-RUN: Would create PR","prTitle":"Update x to v2","time":"2026-12-13T13:00:02Z"}`
)

func dryLooks(queued []fakeRepo, end []fakeRepo) [][]fakeRepo {
	old := one("completed", before, "")
	return [][]fakeRepo{old, old, queued, one("running", start, ""), end}
}

func TestDryRunRequest(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, `{"executionOptions":{"dryRun":true},"namespace":"ops","project":"acme/web","renovateJob":"apps"}`},
		{[]string{"--branch", "new-config"}, `{"executionOptions":{"dryRun":true,"baseBranch":"new-config"},"namespace":"ops","project":"acme/web","renovateJob":"apps"}`},
	} {
		s := &runServer{looks: dryLooks(one("scheduled", queuedAt, dryQueued), nil)}
		res := s.run(t, append([]string{"acme/web", "--dry-run"}, tc.args...)...)
		if res.code != 0 || res.errOut != "" || !strings.Contains(res.out, "queued a dry run of acme/web") {
			t.Errorf("exit %d, stdout %q, stderr %q", res.code, res.out, res.errOut)
		}
		if want := []string{"/api/v1/renovate " + tc.want}; !slices.Equal(s.posts, want) {
			t.Errorf("sent %q, want %q", s.posts, want)
		}
	}
}

func TestDryRunRefuses(t *testing.T) {
	for _, tc := range []struct {
		name  string
		looks []fakeRepo
		args  []string
		want  string
	}{
		{"a job", one("completed", before, ""), []string{"apps", "--dry-run"}, "takes one repo"},
		{"branch alone", one("completed", before, ""), []string{"acme/web", "--branch", "x"}, "--branch needs --dry-run"},
		{"bad branch", one("completed", before, ""), []string{"acme/web", "--dry-run", "--branch", "renovate/a-(b)"}, "doesn't take"},
		{"already running", one("running", start, ""), []string{"acme/web", "--dry-run"}, "already running"},
		{"normal run queued", one("scheduled", start, ""), []string{"acme/web", "--dry-run"}, "would turn it into a dry run"},
		{"normal run while a dry one is queued", one("scheduled", start, dryQueued), []string{"acme/web"}, "would swallow this run"},
	} {
		s := &runServer{looks: [][]fakeRepo{tc.looks}}
		res := s.run(t, tc.args...)
		if res.code != exitCannot || !strings.Contains(res.errOut, tc.want) || len(s.posts) != 0 {
			t.Errorf("%s: exit %d, sent %q, stderr %q", tc.name, res.code, s.posts, res.errOut)
		}
	}
}

func TestDryRunFollow(t *testing.T) {
	seen := one("scheduled", queuedAt, dryQueued)
	for _, tc := range []struct {
		name    string
		looks   [][]fakeRepo
		log     []string
		code    int
		want    []string
		notWant string
	}{
		{"says what would happen, not the last run's problems", dryLooks(seen, one("completed", finish, oldIssues)),
			[]string{lineStart, lineBranch, lineWould, lineWould, lineEnd}, 0,
			[]string{"dry run completed in 41s, nothing was changed\n", "a real run would:\n  create PR (Update x to v2)\n"}, "13 warnings"},
		{"its own warnings", dryLooks(seen, one("completed", finish, oldIssues)), []string{lineBranch, lineWarn, lineEnd}, 0,
			[]string{"0 errors and 1 warning", "a real run would change nothing either"}, "13 warnings"},
		{"ran against another branch", dryLooks(seen, one("completed", finish, "")), []string{lineMaster, lineWould, lineEnd}, 2,
			[]string{"Renovate ran against master, not new-config"}, "a real run would"},
		{"no branch at all", dryLooks(seen, one("completed", finish, "")), []string{lineStart, lineEnd}, 2,
			[]string{"check that the branch exists"}, "would change nothing"},
		{"fails", dryLooks(seen, one("failed", finish, "")), []string{lineStart}, 1, []string{"dry run failed"}, "nothing was changed"},
		{"not seen while queued", dryLooks(one("running", start, ""), one("completed", finish, "")), []string{lineBranch, lineEnd}, 0,
			[]string{"couldn't confirm that this is the dry run"}, "isn't in its queue"},
	} {
		s := &runServer{looks: tc.looks, log: stream(tc.log...)}
		res := s.run(t, "acme/web", "--dry-run", "--branch", "new-config", "-f")
		if res.code != tc.code {
			t.Errorf("%s: exit %d, want %d", tc.name, res.code, tc.code)
		}
		for _, w := range tc.want {
			if strings.Count(res.errOut, w) != 1 {
				t.Errorf("%s: want %q once in:\n%s", tc.name, w, res.errOut)
			}
		}
		if strings.Contains(res.errOut, tc.notWant) {
			t.Errorf("%s: unexpected %q in:\n%s", tc.name, tc.notWant, res.errOut)
		}
	}
}

// Following someone else's dry run must not report the last normal run's
// problems as its own.
func TestLogsFollowKnowsADryRun(t *testing.T) {
	s := &logServer{states: []state{{"running", start, ""}, {"completed", finish, oldIssues}},
		logs: logHandlers{stream(lineStart, lineWould, lineEnd)}}
	res := runAgainst(t, t.Context(), s.handle, "logs", "acme/web", "-f", "--context", "home")
	if res.code != 0 || !strings.Contains(res.errOut, "dry run completed in 41s") || strings.Contains(res.errOut, "13 warnings") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}
