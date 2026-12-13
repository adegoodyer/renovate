package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

// settlePolls is how many looks the operator gets to record a run's result
// after its log ends. It checks every 10 seconds.
const settlePolls = 30

// follow prints a queued or running run's log as it comes, and reports how
// the run ended: nil when it completed, exitRunFailed when it didn't.
func (a *app) follow(ctx context.Context, s *session, job operator.Job, repo operator.Repo) error {
	said := a.watching // run has just queued it, and said so
	a.watching = true
	if repo.State == operator.StateScheduled {
		if job.Suspended {
			return fmt.Errorf("%s is queued, but job %s is suspended: the run starts once the job is resumed", repo.Name, job.Name)
		}
		if !said {
			a.note("queued, waiting for it to start (Ctrl-C stops watching, not the run)")
		}
		var err error
		repo, err = a.await(ctx, s, job, repo, -1, func(r operator.Repo) bool {
			return r.State != operator.StateScheduled
		})
		if err != nil {
			return err
		}
		if repo.State != operator.StateRunning {
			// Over between two looks.
			return a.outcome(repo, false)
		}
	}

	started := repo.LastTransition
	ended := func(r operator.Repo) bool {
		return r.State != operator.StateRunning || !r.LastTransition.Equal(started)
	}
	stream, err := a.openRunning(ctx, s, job, repo, ended)
	if err != nil {
		return err
	}
	defer stream.Close()
	w := a.logWriter()
	if err := w.copy(stream); err != nil {
		return s.explain(err)
	}
	// The log ending doesn't say how the run went, or even that it ended.
	repo, err = a.await(ctx, s, job, repo, settlePolls, ended)
	if errors.Is(err, errStillWaiting) {
		return fmt.Errorf("the log stopped but the run of %s is still going: try --follow again", repo.Name)
	}
	if err != nil {
		return err
	}
	return a.outcome(repo, w.finished)
}

// openRunning opens a running run's log, waiting while its pod starts.
func (a *app) openRunning(ctx context.Context, s *session, job operator.Job, repo operator.Repo, ended func(operator.Repo) bool) (*operator.LogStream, error) {
	for waited := false; ; waited = true {
		stream, err := s.client.Logs(ctx, job, repo.Name)
		if err == nil {
			return stream, nil
		}
		var status *operator.StatusError
		if !errors.As(err, &status) || status.Code != 500 {
			return nil, s.explain(err)
		}
		if !waited {
			a.note("started, waiting for its log")
		}
		now, err := a.await(ctx, s, job, repo, 1, func(operator.Repo) bool { return true })
		if err != nil {
			return nil, err
		}
		if ended(now) {
			if err := a.outcome(now, false); err != nil {
				return nil, err
			}
			return nil, a.noLog(s, now, &operator.StatusError{Code: 500})
		}
	}
}

var errStillWaiting = errors.New("still waiting")

// await looks at the repo every poll until done says so, up to the given
// number of looks (no limit when negative).
func (a *app) await(ctx context.Context, s *session, job operator.Job, repo operator.Repo, looks int, done func(operator.Repo) bool) (operator.Repo, error) {
	for ; looks != 0; looks-- {
		select {
		case <-ctx.Done():
			return repo, ctx.Err()
		case <-time.After(a.poll):
		}
		jobs, err := s.jobs(ctx)
		if err != nil {
			return repo, err
		}
		_, now, err := findRepo(jobs, repo.Name, job.Name)
		if err != nil {
			return repo, err
		}
		if done(now) {
			return now, nil
		}
	}
	return repo, errStillWaiting
}

// outcome reports an ended run. logFinished is whether its log reached
// Renovate's own end, which has to do when the operator has already moved on
// to the next run.
func (a *app) outcome(repo operator.Repo, logFinished bool) error {
	style := term.NewStyle(a.errOut, a.noColor)
	switch {
	case repo.State == operator.StateCompleted:
		text, warned := completedText(repo)
		if warned {
			a.note(style.Yellow("run " + text))
		} else {
			a.note(style.Green("run " + text))
		}
		return nil
	case repo.State.Finished():
		a.note(style.Red("run " + term.Clean(string(repo.State))))
		return &exitError{code: exitRunFailed}
	case logFinished:
		a.note(style.Green("run finished") + " (another has been queued since, so this is from its log)")
		return nil
	}
	a.note(style.Red("run ended before Renovate finished") + " (another has been queued since, so this is from its log)")
	return &exitError{code: exitRunFailed}
}

// completedText is "completed in 1m 5s", and whether the run logged
// problems, which it then says.
func completedText(repo operator.Repo) (text string, warned bool) {
	text = "completed"
	if repo.Duration != "" {
		text += " in " + repo.Duration
	}
	if l := repo.LogIssues; l != nil && l.ErrorCount+l.WarnCount > 0 {
		return fmt.Sprintf("%s, with %s and %s", text, plural(l.ErrorCount, "error"), plural(l.WarnCount, "warning")), true
	}
	return text, false
}
