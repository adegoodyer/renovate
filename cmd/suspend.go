package cmd

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/operator"
)

func (a *app) suspendCmd() *cobra.Command {
	return a.setSuspendCmd(true, &cobra.Command{
		Use:   "suspend <job>... | --all",
		Short: "Stop jobs from starting runs, until resumed",
		Long: `suspend stops jobs from starting runs, scheduled or not, until they are resumed.
A run that is going finishes; queued ones wait.

The operator has to allow it: authorization.suspendFromUI in its Helm values.

It changes the RenovateJob in the cluster. If a GitOps tool manages that and
sets suspend itself, its next sync puts its own value back.`,
		Example: `  renovate suspend mrm
  renovate suspend --all   # before a maintenance window`,
	})
}

func (a *app) resumeCmd() *cobra.Command {
	return a.setSuspendCmd(false, &cobra.Command{
		Use:   "resume <job>... | --all",
		Short: "Let suspended jobs start runs again",
		Long: `resume lets suspended jobs start runs again. Queued runs start straight away;
scheduled runs missed meanwhile don't.

--all resumes every suspended job, including any suspended for another reason.

The operator has to allow it: authorization.suspendFromUI in its Helm values.`,
		Example: `  renovate resume mrm
  renovate resume --all`,
	})
}

func (a *app) setSuspendCmd(suspend bool, c *cobra.Command) *cobra.Command {
	var all bool
	names := a.completeNames(func(jobs []operator.Job, args []string) []string {
		return pickJobs(jobs, func(j operator.Job) bool { return j.Suspended != suspend && !slices.Contains(args, j.Name) })
	})
	c.ValidArgsFunction = func(c *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if all {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return names(c, args, typed)
	}
	c.Args = func(_ *cobra.Command, args []string) error {
		if all == (len(args) > 0) {
			return errors.New("name one or more jobs, or use --all for every job")
		}
		return nil
	}
	c.RunE = func(c *cobra.Command, args []string) error { return a.setSuspend(c.Context(), args, suspend) }
	c.Flags().BoolVar(&all, "all", false, "every job")
	return c
}

// setSuspend suspends or resumes the named jobs, or every job without names.
func (a *app) setSuspend(ctx context.Context, names []string, suspend bool) error {
	s, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	jobs, err := s.jobs(ctx)
	if err != nil {
		return err
	}
	if len(names) > 0 {
		var picked []operator.Job
		for _, n := range names {
			j, err := findJob(jobs, n)
			if err != nil {
				return err
			}
			picked = append(picked, j)
		}
		jobs = picked
	}
	if len(jobs) == 0 {
		return errors.New("the operator has no jobs")
	}
	if !jobs[0].MaySuspend {
		return errors.New("the operator doesn't allow this from outside: set authorization.suspendFromUI to true in its Helm values")
	}
	var done operator.SuspendResult
	err = a.send(ctx, s, func(ctx context.Context) error {
		var err error
		done, err = s.client.SetSuspend(ctx, jobs, suspend)
		return err
	})
	if err != nil {
		return err
	}
	verb := "resumed"
	if suspend {
		verb = "suspended"
	}
	told := map[string]bool{}
	for _, j := range jobs {
		id := j.Namespace + "/" + j.Name
		if told[id] {
			continue
		}
		told[id] = true
		switch {
		case slices.Contains(done.Changed, id):
			a.println(verb + " " + j.Name + affected(j, suspend))
		case slices.Contains(done.Unchanged, id) && suspend:
			a.println(j.Name + " was already suspended")
		case slices.Contains(done.Unchanged, id):
			a.println(j.Name + " wasn't suspended")
		}
	}
	return nil
}

// affected says what suspending or resuming the job means for the runs it
// has now.
func affected(j operator.Job, suspend bool) string {
	running, queued := 0, 0
	for _, r := range j.Repos {
		switch r.State {
		case operator.StateRunning:
			running++
		case operator.StateScheduled:
			queued++
		}
	}
	switch {
	case suspend && running > 0:
		return fmt.Sprintf(" - %s still going, and will finish", plural(running, "run"))
	case suspend && queued > 0:
		return fmt.Sprintf(" - %s will wait", plural(queued, "queued run"))
	case !suspend && queued > 0:
		return fmt.Sprintf(" - %s can start now", plural(queued, "queued run"))
	}
	return ""
}
