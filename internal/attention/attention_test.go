package attention

import (
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/renovate/internal/operator"
)

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// hourly is due at 13:00Z and next at 14:00Z.
func hourly() operator.Job {
	return operator.Job{Name: "apps", Namespace: "ops", CronExpression: "CRON_TZ=Europe/London 0 6-22 * * *",
		NextSchedule: at("2026-12-13T14:00:00Z")}
}

func TestMissed(t *testing.T) {
	no := false
	for _, tc := range []struct {
		name string
		now  string
		job  func(*operator.Job)
		repo operator.Repo
		want bool
	}{
		{"ran", "2026-12-13T13:41:00Z", nil, operator.Repo{State: "completed", LastTransition: at("2026-12-13T13:12:00Z")}, false},
		{"not since", "2026-12-13T13:41:00Z", nil, operator.Repo{State: "completed", LastTransition: at("2026-12-13T12:12:00Z")}, true},
		{"within the grace", "2026-12-13T13:14:00Z", nil, operator.Repo{State: "completed", LastTransition: at("2026-12-13T12:12:00Z")}, false},
		{"still running", "2026-12-13T13:41:00Z", nil, operator.Repo{State: "running", LastTransition: at("2026-12-13T12:12:00Z")}, false},
		{"queued", "2026-12-13T13:41:00Z", nil, operator.Repo{State: "scheduled", LastTransition: at("2026-12-13T12:12:00Z")}, false},
		{"never ran", "2026-12-13T13:41:00Z", nil, operator.Repo{State: "completed"}, false},
		{"suspended", "2026-12-13T13:41:00Z", func(j *operator.Job) { j.Suspended = true },
			operator.Repo{State: "completed", LastTransition: at("2026-12-12T12:12:00Z")}, false},
		{"rejected", "2026-12-13T13:41:00Z", func(j *operator.Job) { j.Accepted = &no },
			operator.Repo{State: "completed", LastTransition: at("2026-12-12T12:12:00Z")}, false},
	} {
		j := hourly()
		if tc.job != nil {
			tc.job(&j)
		}
		found := false
		for _, f := range Repo(j, tc.repo, at(tc.now)) {
			if strings.HasPrefix(f.Message, "missed the run due Sun 13 Dec 13:00") && f.Severity == Serious {
				found = true
			}
		}
		if found != tc.want {
			t.Errorf("%s: missed %v, want %v", tc.name, found, tc.want)
		}
	}
}

func TestLastDueOnlyWhenTheScheduleReadsTheSame(t *testing.T) {
	now := at("2026-12-13T13:41:00Z")
	// Read in whatever zone this machine is in, it must come out the same.
	old := time.Local
	time.Local = time.FixedZone("elsewhere", 5*3600)
	defer func() { time.Local = old }()

	utc := operator.Job{Name: "a", Namespace: "b", CronExpression: "0 5 * * *", NextSchedule: at("2026-12-14T05:00:00Z")}
	if due, ok := LastDue(utc, now.Local()); !ok || !due.Equal(at("2026-12-13T05:00:00Z")) {
		t.Errorf("UTC operator: got %v, %v", due, ok)
	}
	elsewhere := utc
	elsewhere.NextSchedule = at("2026-12-14T03:00:00Z")
	if _, ok := LastDue(elsewhere, now); ok {
		t.Error("trusted a schedule the operator reads in another timezone")
	}
	for _, expr := range []string{"@every 1h", "nonsense", ""} {
		j := utc
		j.CronExpression = expr
		if _, ok := LastDue(j, now); ok {
			t.Errorf("trusted %q", expr)
		}
	}
}

func TestLastDueAcrossClockChange(t *testing.T) {
	// 06:00 London was 05:00Z until the clocks went back on 25 October.
	j := operator.Job{Name: "a", Namespace: "b", CronExpression: "CRON_TZ=Europe/London 0 6 * * 1", NextSchedule: at("2026-10-26T06:00:00Z")}
	if due, ok := LastDue(j, at("2026-10-25T12:00:00Z")); !ok || !due.Equal(at("2026-10-19T05:00:00Z")) {
		t.Errorf("got %v, %v", due, ok)
	}
}

func TestRepoFindings(t *testing.T) {
	r := operator.Repo{State: "failed", LastTransition: at("2026-12-13T13:12:00Z"),
		LogIssues: &operator.LogIssues{ErrorCount: 2, WarnCount: 1, Issues: []operator.LogIssue{
			{Level: 40, Message: "slow"}, {Level: 50, Message: "broken"}, {Level: 60, Message: "dead"}}},
		PRs: &operator.PRActivity{NeedsApproval: 1}}
	want := []Finding{
		{Serious, "the last run failed"}, {Serious, "2 errors: broken; dead"},
		{Minor, "1 warning: slow"}, {Minor, "1 update waiting for approval"},
	}
	got := Repo(hourly(), r, at("2026-12-13T13:41:00Z"))
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got %v, want %v", got[i], want[i])
		}
	}
}

func TestJobRejected(t *testing.T) {
	yes, no := true, false
	if got := Job(operator.Job{Accepted: &no, AcceptedMessage: "image not allowed"}); len(got) != 1 || !strings.Contains(got[0].Message, "image not allowed") {
		t.Errorf("got %v", got)
	}
	// An operator that doesn't report it hasn't rejected anything.
	for _, a := range []*bool{&yes, nil} {
		if got := Job(operator.Job{Accepted: a}); got != nil {
			t.Errorf("got %v", got)
		}
	}
}
