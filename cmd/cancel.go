package cmd

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/operator"
)

func (a *app) cancelCmd() *cobra.Command {
	var job string
	c := &cobra.Command{
		Use:   "cancel <owner/repo>",
		Short: "Stop a repo's running Renovate run",
		Long: `cancel stops a repo's Renovate run, without asking first, and deletes its log.
What the run has already pushed or merged stays; the next run carries on from
there.

Only a running run can be cancelled: the operator has no way to take one out of
the queue.`,
		Example: `  renovate cancel adegoodyer/mrm`,
		Args:    cobra.ExactArgs(1),
		ValidArgsFunction: a.completeArgs(1, func(jobs []operator.Job, _ []string) []string {
			return pickRepos(jobs, job, func(r operator.Repo) bool { return r.State == operator.StateRunning })
		}),
		RunE: func(c *cobra.Command, args []string) error { return a.cancel(c.Context(), args[0], job) },
	}
	c.Flags().StringVar(&job, "job", "", "the job, when more than one covers the repo")
	completeFlag(c, "job", a.completeNames(pickJobsCovering))
	return c
}

func (a *app) cancel(ctx context.Context, target, jobName string) error {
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
	// Anything else must not be sent: the operator would delete the last run's
	// log and duration, and cancel nothing.
	if repo.State == operator.StateScheduled {
		return fmt.Errorf("%s is queued, not running: the operator can only cancel a run once it has started", repo.Name)
	}
	if repo.State != operator.StateRunning {
		return fmt.Errorf("%s isn't running", repo.Name)
	}
	if err := a.send(ctx, s, func(ctx context.Context) error { return s.client.Cancel(ctx, job, repo.Name) }); err != nil {
		return err
	}
	before := repo
	repo, err = a.await(ctx, s, job, repo, a.poll, settlePolls, func(r operator.Repo) bool { return moved(before, r) })
	switch {
	case errors.Is(err, errStillWaiting):
		return fmt.Errorf("the operator took the request, but %s still shows as running: check renovate status", before.Name)
	case err != nil:
		return err
	case repo.State == operator.StateCompleted || repo.State == operator.StateFailed:
		return fmt.Errorf("too late: the run of %s had just %s", repo.Name, repo.State)
	case repo.State == operator.StateCancelled:
		a.println("cancelled " + repo.Name)
	default:
		a.println("cancelled " + repo.Name + " - another run has been queued since")
	}
	return nil
}
