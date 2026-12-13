// Package attention decides what about a job or repo needs a person.
package attention

import (
	"fmt"
	"strings"
	"time"

	cron "github.com/netresearch/go-cron"

	"github.com/adegoodyer/renovate/internal/operator"
)

// Severity ranks a finding.
type Severity string

const (
	Serious Severity = "serious"
	Minor   Severity = "minor"
)

// Finding is one thing that needs attention.
type Finding struct {
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

// MissedGrace is how long after its scheduled time a run may take to show
// up: the operator looks for repos first, then queues them.
const MissedGrace = 15 * time.Minute

// Job returns what is wrong with the job itself.
func Job(j operator.Job) []Finding {
	if !j.Rejected() {
		return nil
	}
	msg := "the operator rejected this job"
	if j.AcceptedMessage != "" {
		msg += ": " + j.AcceptedMessage
	}
	return []Finding{{Serious, msg}}
}

// Repo returns what is wrong with one repo of the job, serious findings
// first.
func Repo(j operator.Job, r operator.Repo, now time.Time) []Finding {
	var out []Finding
	if r.State == operator.StateFailed {
		out = append(out, Finding{Serious, "the last run failed"})
	}
	if due, ok := missed(j, r, now); ok {
		out = append(out, Finding{Serious, "missed the run due " + due.In(now.Location()).Format("Mon 2 Jan 15:04")})
	}
	if l := r.LogIssues; l != nil && l.ErrorCount > 0 {
		out = append(out, Finding{Serious, issues(l, l.ErrorCount, "error", operator.LevelError)})
	}
	if l := r.LogIssues; l != nil && l.WarnCount > 0 {
		out = append(out, Finding{Minor, issues(l, l.WarnCount, "warning", operator.LevelWarn)})
	}
	if p := r.PRs; p != nil && p.NeedsApproval > 0 {
		out = append(out, Finding{Minor, plural(p.NeedsApproval, "update") + " waiting for approval"})
	}
	return out
}

// missed reports the last scheduled run when nothing has happened to the
// repo since. A rejected or suspended job isn't expected to run, and a repo
// that has never changed state may be newer than the last scheduled time.
func missed(j operator.Job, r operator.Repo, now time.Time) (time.Time, bool) {
	if j.Suspended || j.Rejected() || !r.State.Finished() || r.LastTransition.IsZero() {
		return time.Time{}, false
	}
	due, ok := LastDue(j, now)
	if !ok || now.Sub(due) <= MissedGrace || !r.LastTransition.Before(due) {
		return time.Time{}, false
	}
	return due, true
}

// LastDue is when the job was last due to run. The operator only reports the
// next time, so this reads the schedule itself - and trusts its reading only
// if it gives the same next time. That rules out a schedule with no CRON_TZ
// on an operator that isn't in UTC, and "@every", which counts from when the
// operator started.
func LastDue(j operator.Job, now time.Time) (time.Time, bool) {
	// The key the operator hashes "H" fields with.
	s, err := cron.FullParser().ParseWithHashKey(j.CronExpression, j.Name+"-"+j.Namespace)
	if err != nil {
		return time.Time{}, false
	}
	back, ok := s.(cron.ScheduleWithPrev)
	if !ok || j.NextSchedule.IsZero() || !s.Next(now.UTC()).Equal(j.NextSchedule) {
		return time.Time{}, false
	}
	due := back.Prev(now.UTC())
	return due, !due.IsZero()
}

// issues is "13 warnings: first message; second message".
func issues(l *operator.LogIssues, count int, noun string, level int) string {
	var msgs []string
	for _, i := range l.Issues {
		// Fatal (60) counts as an error.
		if i.Level == level || (level == operator.LevelError && i.Level > level) {
			msgs = append(msgs, i.Message)
		}
	}
	text := plural(count, noun)
	if len(msgs) > 0 {
		text += ": " + strings.Join(msgs, "; ")
	}
	return text
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
