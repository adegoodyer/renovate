package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/runlog"
	"github.com/adegoodyer/renovate/internal/term"
)

func (a *app) logsCmd() *cobra.Command {
	var follow bool
	var job string
	c := &cobra.Command{
		Use:   "logs <owner/repo>",
		Short: "The log of a repo's latest run",
		Long: `logs shows what Renovate logged in a repo's latest run. The operator keeps no
older ones, and drops the latest too once the run's pod is cleaned up, unless
its log storage is on.

With --follow it watches a run that is going, or waits for one that is queued,
and exits 1 if that run fails or is cancelled. Ctrl-C stops watching; the run
carries on.`,
		Example: `  renovate logs adegoodyer/mrm
  renovate logs adegoodyer/mrm --follow
  renovate logs adegoodyer/mrm --json | jq 'select(.level >= 40)'`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: a.completeArgs(1, func(jobs []operator.Job, _ []string) []string {
			return pickRepos(jobs, job, nil)
		}),
		RunE: func(c *cobra.Command, args []string) error {
			return a.logs(c.Context(), args[0], job, follow)
		},
	}
	c.Flags().BoolVarP(&follow, "follow", "f", false, "watch the run until it ends")
	c.Flags().StringVar(&job, "job", "", "the job, when more than one covers the repo")
	completeFlag(c, "job", a.completeNames(pickJobsCovering))
	c.Flags().BoolVar(&a.json, "json", false, "the raw log, one JSON object a line")
	return c
}

func (a *app) logs(ctx context.Context, target, jobName string, follow bool) error {
	s, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	jobs, err := s.jobs(ctx)
	if err != nil {
		return err
	}
	job, repo, err := findRepo(jobs, target, jobName)
	if err != nil {
		return err
	}
	if follow && !repo.State.Finished() {
		return a.follow(ctx, s, job, repo, repo.Options)
	}

	stream, err := s.client.Logs(ctx, job, repo.Name)
	if err != nil {
		return a.noLog(s, repo, err)
	}
	defer stream.Close()
	w := a.logWriter()
	switch repo.State {
	case operator.StateRunning:
		err = w.copyUntilQuiet(stream, a.quiet)
		if err == nil {
			a.note("this run is still going: --follow watches it")
		}
	case operator.StateScheduled:
		err = w.copy(stream)
		a.note("this is the run before: a new one is queued, and --follow waits for it")
	default:
		err = w.copy(stream)
		if follow {
			a.note("no run is queued or going: this was the latest")
		}
	}
	return s.explain(err)
}

// noLog explains a refused log. The operator answers 500 whatever the
// reason, so the repo's state has to tell them apart.
func (a *app) noLog(s *session, repo operator.Repo, err error) error {
	var status *operator.StatusError
	if !errors.As(err, &status) || status.Code != 500 {
		return s.explain(err)
	}
	if repo.State == operator.StateRunning {
		return fmt.Errorf("the run of %s has only just started and has no log yet: --follow waits for it", repo.Name)
	}
	when := ""
	if !repo.LastTransition.IsZero() && repo.State.Finished() {
		when = " (" + term.Age(a.now().Sub(repo.LastTransition)) + " ago)"
	}
	return fmt.Errorf("the log of %s's last run%s is gone: the operator drops it when the run's pod is cleaned up, unless its log storage is on", repo.Name, when)
}

// findRepo picks the one job and repo the target names.
func findRepo(jobs []operator.Job, target, jobName string) (operator.Job, operator.Repo, error) {
	none := func(err error) (operator.Job, operator.Repo, error) { return operator.Job{}, operator.Repo{}, err }
	if !strings.Contains(target, "/") {
		hint := ""
		for _, j := range jobs {
			if j.Name == target && len(j.Repos) > 0 {
				var names []string
				for _, r := range j.Repos {
					names = append(names, r.Name)
				}
				hint = " - job " + target + " covers " + strings.Join(names, ", ")
			}
		}
		return none(fmt.Errorf("name a repo as owner/repo, not %q%s", target, hint))
	}
	if jobName != "" {
		only, err := selectJobs(jobs, jobName)
		if err != nil {
			return none(err)
		}
		jobs = only
	}
	found, err := selectJobs(jobs, target)
	if err != nil {
		return none(err)
	}
	if len(found) > 1 {
		var names []string
		for _, j := range found {
			names = append(names, j.Name)
		}
		return none(fmt.Errorf("%s is in more than one job: pick one with --job (%s)", target, strings.Join(names, ", ")))
	}
	return found[0], found[0].Repos[0], nil
}

// logWriter prints log lines, and remembers what they say about the run.
type logWriter struct {
	out   io.Writer
	raw   bool
	style term.Style

	finished         bool     // Renovate said it was done
	would            []string // what a dry run left undone
	baseBranches     []string // the branches it worked on
	warnings, errors int
}

func (a *app) logWriter() *logWriter {
	return &logWriter{out: a.out, raw: a.json, style: term.NewStyle(a.out, a.noColor)}
}

func (w *logWriter) line(b []byte) error {
	l := runlog.Parse(b)
	w.finished = w.finished || l.Finished()
	if text := l.WouldDo(); text != "" && !slices.Contains(w.would, text) {
		w.would = append(w.would, text)
	}
	for _, b := range l.BaseBranches() {
		if !slices.Contains(w.baseBranches, b) {
			w.baseBranches = append(w.baseBranches, b)
		}
	}
	if l.Level >= operator.LevelError {
		w.errors++
	} else if l.Level >= operator.LevelWarn {
		w.warnings++
	}
	text := string(b)
	if !w.raw {
		text = l.Format(w.style)
	}
	_, err := fmt.Fprintln(w.out, text)
	return err
}

// copy prints the stream to its end.
func (w *logWriter) copy(s *operator.LogStream) error {
	for {
		b, err := s.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the log was cut short: %w", err)
		}
		if err := w.line(b); err != nil {
			return err
		}
	}
}

// copyUntilQuiet prints the stream until nothing has come for the gap: the
// operator holds a running log open, so that is the only sign of having
// caught up.
func (w *logWriter) copyUntilQuiet(s *operator.LogStream, gap time.Duration) error {
	type next struct {
		line []byte
		err  error
	}
	lines, stop := make(chan next), make(chan struct{})
	defer close(stop)
	go func() {
		for {
			b, err := s.Next()
			select {
			case lines <- next{b, err}:
			case <-stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		select {
		case n := <-lines:
			if errors.Is(n.err, io.EOF) {
				return nil
			}
			if n.err != nil {
				return fmt.Errorf("the log was cut short: %w", n.err)
			}
			if err := w.line(n.line); err != nil {
				return err
			}
		case <-time.After(gap):
			return nil
		}
	}
}
