package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

// settlePolls is how many looks the operator gets to record a run's result
// after its log ends. It checks every 10 seconds.
const settlePolls = 30

// follow prints a queued or running run's log as it comes, and reports how
// the run ended: nil when it completed, exitRunFailed when it didn't. opts are
// the run's, as far as they are known.
func (a *app) follow(ctx context.Context, s *session, job operator.Job, repo operator.Repo, opts *operator.RunOptions) error {
	said := a.watching != "" // run has just queued it, and said so
	a.watching = "the run"
	if repo.State == operator.StateScheduled {
		if job.Suspended {
			return fmt.Errorf("%s is queued, but job %s is suspended: the run starts once the job is resumed", repo.Name, job.Name)
		}
		if !said {
			a.note("queued, waiting for it to start (Ctrl-C stops watching, not the run)")
		}
		var err error
		repo, err = a.await(ctx, s, job, repo, a.poll, -1, func(r operator.Repo) bool {
			return r.State != operator.StateScheduled
		})
		if err != nil {
			return err
		}
		if repo.State != operator.StateRunning {
			// Over between two looks.
			return a.outcome(repo, &logWriter{}, opts)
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
	repo, err = a.await(ctx, s, job, repo, a.poll, settlePolls, ended)
	if errors.Is(err, errStillWaiting) {
		return fmt.Errorf("the log stopped but the run of %s is still going: try --follow again", repo.Name)
	}
	if err != nil {
		return err
	}
	return a.outcome(repo, w, opts)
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
		now, err := a.await(ctx, s, job, repo, a.poll, 1, func(operator.Repo) bool { return true })
		if err != nil {
			return nil, err
		}
		if ended(now) {
			if err := a.outcome(now, &logWriter{}, nil); err != nil {
				return nil, err
			}
			return nil, a.noLog(s, now, &operator.StatusError{Code: 500})
		}
	}
}

var errStillWaiting = errors.New("still waiting")

// await looks at the repo at each interval until done says so, up to the
// given number of looks (no limit when negative).
func (a *app) await(ctx context.Context, s *session, job operator.Job, repo operator.Repo, every time.Duration, looks int, done func(operator.Repo) bool) (operator.Repo, error) {
	for ; looks != 0; looks-- {
		select {
		case <-ctx.Done():
			return repo, ctx.Err()
		case <-time.After(every):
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

// outcome reports an ended run. Its log has to do when the operator has
// already moved on to the next run.
func (a *app) outcome(repo operator.Repo, log *logWriter, opts *operator.RunOptions) error {
	style := term.NewStyle(a.errOut, a.noColor)
	if opts != nil && opts.DryRun || len(log.would) > 0 {
		return a.dryOutcome(style, repo, log, opts)
	}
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
	case log.finished:
		a.note(style.Green("run finished") + " (another has been queued since, so this is from its log)")
		return nil
	}
	a.note(style.Red("run ended before Renovate finished") + " (another has been queued since, so this is from its log)")
	return &exitError{code: exitRunFailed}
}

// dryOutcome reports an ended dry run from its log: the operator keeps only
// its state and duration, next to the last normal run's results.
func (a *app) dryOutcome(style term.Style, repo operator.Repo, log *logWriter, opts *operator.RunOptions) error {
	if repo.State.Finished() && repo.State != operator.StateCompleted {
		a.note(style.Red("dry run " + term.Clean(string(repo.State))))
		return &exitError{code: exitRunFailed}
	}
	if !log.finished {
		a.note(style.Red("dry run ended before Renovate finished"))
		return &exitError{code: exitRunFailed}
	}
	text := "dry run completed"
	if repo.State == operator.StateCompleted && repo.Duration != "" {
		text += " in " + repo.Duration
	}
	text += ", nothing was changed"
	if log.errors+log.warnings > 0 {
		a.note(style.Yellow(fmt.Sprintf("%s - it logged %s and %s", text, plural(log.errors, "error"), plural(log.warnings, "warning"))))
	} else {
		a.note(style.Green(text))
	}
	if opts != nil && opts.BaseBranch != "" && !slices.Contains(log.baseBranches, opts.BaseBranch) {
		return a.wrongBranch(opts.BaseBranch, log.baseBranches)
	}
	if len(log.would) == 0 {
		a.note("a real run would change nothing either")
		return nil
	}
	a.note("a real run would:")
	for _, w := range log.would {
		_, _ = fmt.Fprintln(a.errOut, "  "+w)
	}
	return nil
}

// wrongBranch is for a dry run that says nothing about the branch it was
// asked for. The operator logs a warning too, but only in its own log
// storage.
func (a *app) wrongBranch(asked string, worked []string) error {
	if len(worked) == 0 {
		return fmt.Errorf("the log doesn't show Renovate working on branch %s: check that the branch exists, and read the log", asked)
	}
	return fmt.Errorf("Renovate ran against %s, not %s: the config on the repo's default branch sets its own base branches, which wins. This result says nothing about %s",
		strings.Join(worked, ", "), asked, asked)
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
