package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

func (a *app) discoverCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "discover <job>",
		Short: "Look for a job's repos now",
		Long: `discover makes the operator look for the repos a job covers, as it does before
every scheduled run, and waits for the result.

Each repo that is new gets a normal Renovate run straight away, which opens and
merges pull requests as the repo's Renovate config says. Repos the job no longer
covers are dropped from it, with what the operator knew of their last run. The
job's other repos don't run.

It exits 1 if the discovery fails. Ctrl-C stops watching; the discovery carries
on.`,
		Example: `  renovate discover mrm`,
		Args:    cobra.ExactArgs(1),
		ValidArgsFunction: a.completeArgs(1, func(jobs []operator.Job, _ []string) []string {
			return pickJobs(jobs, nil)
		}),
		RunE: func(c *cobra.Command, args []string) error { return a.discover(c.Context(), args[0]) },
	}
}

func (a *app) discover(ctx context.Context, target string) error {
	s, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	jobs, err := s.jobs(ctx)
	if err != nil {
		return err
	}
	before, err := findJob(jobs, target)
	if err != nil {
		return err
	}
	if before.Suspended {
		return fmt.Errorf("job %s is suspended: the operator doesn't look for its repos until it is resumed (renovate resume %s)", before.Name, before.Name)
	}
	if before.Rejected() {
		return fmt.Errorf("the operator rejected job %s, so it won't look for its repos: %s", before.Name, term.Clean(before.AcceptedMessage))
	}
	if err := a.send(ctx, s, func(ctx context.Context) error { return s.client.Discover(ctx, before) }); err != nil {
		return err
	}
	a.watching = "the discovery"
	a.note("looking for job " + before.Name + "'s repos (Ctrl-C stops watching, not the discovery)")
	now, err := a.awaitDiscovery(ctx, s, before)
	if err != nil {
		return err
	}
	if now.Discovery == operator.StateFailed {
		a.note(term.NewStyle(a.errOut, a.noColor).Red("discovery failed") + fmt.Sprintf(": its pod's log says why (namespace %s, pod %s-discovery-...)", now.Namespace, now.Name))
		return &exitError{code: exitRunFailed}
	}
	a.printDiscovered(before, now)
	return nil
}

// recordLooks is how many looks the operator gets, once a discovery has
// ended, to read the repos from its log.
const recordLooks = 5

// awaitDiscovery waits for the discovery just asked for, and for the repos
// it found to show.
func (a *app) awaitDiscovery(ctx context.Context, s *session, before operator.Job) (operator.Job, error) {
	// The state starts as the last discovery's, so its end only counts once
	// this one has shown.
	shown := before.Discovery == operator.StateRunning
	for looks := 0; ; looks++ {
		now, err := a.lookAtJob(ctx, s, before)
		if err != nil {
			return now, err
		}
		shown = shown || now.Discovery != before.Discovery
		switch {
		case now.Discovery == operator.StateFailed && shown:
			return now, nil
		case now.Discovery == operator.StateCompleted && shown:
			return a.settledRepos(ctx, s, before, now)
		case !shown && looks >= settlePolls:
			return now, fmt.Errorf("the operator took the request, but no discovery of job %s has shown: check renovate status %s", before.Name, before.Name)
		}
	}
}

// settledRepos looks until the job's repos have changed and then stayed the
// same, or haven't changed at all.
func (a *app) settledRepos(ctx context.Context, s *session, before, now operator.Job) (operator.Job, error) {
	for range recordLooks {
		next, err := a.lookAtJob(ctx, s, before)
		if err != nil {
			return now, err
		}
		settled := slices.Equal(repoNames(now), repoNames(next)) && !slices.Equal(repoNames(now), repoNames(before))
		now = next
		if settled {
			break
		}
	}
	return now, nil
}

// lookAtJob waits for the next look, and takes it.
func (a *app) lookAtJob(ctx context.Context, s *session, job operator.Job) (operator.Job, error) {
	select {
	case <-ctx.Done():
		return job, ctx.Err()
	case <-time.After(a.poll):
	}
	jobs, err := s.jobs(ctx)
	if err != nil {
		return job, err
	}
	for _, j := range jobs {
		if j.Name == job.Name && j.Namespace == job.Namespace {
			return j, nil
		}
	}
	return job, fmt.Errorf("job %s is gone", job.Name)
}

func (a *app) printDiscovered(before, now operator.Job) {
	style := term.NewStyle(a.out, a.noColor)
	had, has := repoNames(before), repoNames(now)
	for _, n := range has {
		if !slices.Contains(had, n) {
			a.println(style.Green("new   ") + term.Clean(n) + " - its first run is queued")
		}
	}
	for _, n := range had {
		if !slices.Contains(has, n) {
			a.println(style.Yellow("gone  ") + term.Clean(n))
		}
	}
	covers := fmt.Sprintf("job %s covers %s", now.Name, plural(len(has), "repo"))
	if slices.Equal(had, has) {
		covers = "nothing changed: " + covers
	}
	a.println(covers)
}

// repoNames are the job's repos, sorted.
func repoNames(j operator.Job) []string {
	names := make([]string, 0, len(j.Repos))
	for _, r := range j.Repos {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	return names
}

// findJob picks one job by name.
func findJob(jobs []operator.Job, target string) (operator.Job, error) {
	found, err := selectJobs(jobs, target)
	if err != nil {
		return operator.Job{}, err
	}
	if strings.Contains(target, "/") {
		var names []string
		for _, j := range found {
			names = append(names, j.Name)
		}
		return operator.Job{}, fmt.Errorf("name a job, not a repo: %s is in job %s", target, strings.Join(names, ", "))
	}
	if len(found) > 1 {
		return operator.Job{}, fmt.Errorf("more than one namespace has a job %s, and this command can't tell them apart", target)
	}
	return found[0], nil
}
