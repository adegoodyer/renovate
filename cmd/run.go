package cmd

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

func (a *app) runCmd() *cobra.Command {
	var follow, dryRun bool
	var job, branch string
	c := &cobra.Command{
		Use:   "run <job | owner/repo>",
		Short: "Run Renovate now",
		Long: `run queues a Renovate run, without asking first: of one repo (a name with a
slash), or of every repo in a job (one without). It is a normal run, like the
scheduled ones, so it opens, updates and merges pull requests as the repo's
Renovate config says.

With --follow it watches until the run ends, and exits 1 if it fails or is
cancelled. Ctrl-C stops watching; the run carries on.

With --dry-run, for one repo, Renovate only logs what it would do. --branch
makes it use the Renovate config on that branch, to try a config change before
merging it. The result is only in the log, so --follow is the way to see it.

A job's run covers the repos the operator already knows: renovate discover looks
for new ones.`,
		Example: `  renovate run adegoodyer/mrm            # one repo
  renovate run adegoodyer/mrm --follow   # and watch its log
  renovate run mrm --follow              # every repo in the mrm job
  renovate run adegoodyer/mrm --dry-run --branch new-config --follow`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: a.completeArgs(1, func(jobs []operator.Job, _ []string) []string {
			names := pickRepos(jobs, job, nil)
			if !dryRun && job == "" { // both take a repo
				names = append(names, pickJobs(jobs, nil)...)
			}
			return names
		}),
		RunE: func(c *cobra.Command, args []string) error {
			var opts *operator.RunOptions
			if branch != "" && !dryRun {
				return errors.New("--branch needs --dry-run: the operator never runs for real against another branch")
			}
			if dryRun {
				if err := checkBranch(branch); err != nil {
					return err
				}
				opts = &operator.RunOptions{DryRun: true, BaseBranch: branch}
			}
			return a.runNow(c.Context(), args[0], job, opts, follow)
		},
	}
	c.Flags().BoolVarP(&follow, "follow", "f", false, "watch until the run ends")
	c.Flags().StringVar(&job, "job", "", "the job, when more than one covers the repo")
	c.Flags().BoolVar(&dryRun, "dry-run", false, "only log what Renovate would do (one repo)")
	c.Flags().StringVar(&branch, "branch", "", "with --dry-run: use this branch and the Renovate config on it")
	completeFlag(c, "job", a.completeNames(pickJobsCovering))
	completeFlag(c, "branch", cobra.NoFileCompletions)
	return c
}

var branchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,249}$`)

// checkBranch applies the operator's rules: it refuses a bad name without
// saying why.
func checkBranch(name string) error {
	if name == "" {
		return nil
	}
	bad := !branchName.MatchString(name)
	for _, s := range []string{"..", "//", "/.", ".lock/"} {
		bad = bad || strings.Contains(name, s)
	}
	for _, s := range []string{"/", ".", ".lock"} {
		bad = bad || strings.HasSuffix(name, s)
	}
	if bad {
		return fmt.Errorf("the operator doesn't take %q as a branch: only letters, digits and . _ - / are allowed, starting with a letter or digit", name)
	}
	return nil
}

func (a *app) runNow(ctx context.Context, target, jobName string, opts *operator.RunOptions, follow bool) error {
	if opts != nil && !strings.Contains(target, "/") {
		return fmt.Errorf("a dry run takes one repo (owner/repo), not %q", target)
	}
	s, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	jobs, err := s.jobs(ctx)
	if err != nil {
		return err
	}
	if strings.Contains(target, "/") {
		job, repo, err := findRepo(jobs, target, jobName)
		if err != nil {
			return err
		}
		return a.runRepo(ctx, s, job, repo, opts, follow)
	}
	if jobName != "" {
		return errors.New("--job goes with a repo (owner/repo)")
	}
	found, err := selectJobs(jobs, target)
	if err != nil {
		return err
	}
	if len(found) > 1 {
		return fmt.Errorf("more than one namespace has a job %s: name a repo instead", target)
	}
	return a.runJob(ctx, s, found[0], follow)
}

// canRun refuses a job whose runs would only sit in the queue.
func canRun(job operator.Job) error {
	if job.Suspended {
		return fmt.Errorf("job %s is suspended: a run would wait in the queue until it is resumed (renovate resume %s)", job.Name, job.Name)
	}
	if job.Rejected() {
		return fmt.Errorf("the operator rejected job %s, so it won't run: %s", job.Name, term.Clean(job.AcceptedMessage))
	}
	return nil
}

func (a *app) runRepo(ctx context.Context, s *session, job operator.Job, repo operator.Repo, opts *operator.RunOptions, follow bool) error {
	if err := canRun(job); err != nil {
		return err
	}
	if repo.State == operator.StateRunning {
		return fmt.Errorf("%s is already running: renovate logs %s --follow watches it", repo.Name, repo.Name)
	}
	// The operator makes one run of two requests, and a dry one wins.
	if repo.QueuedDryRun() {
		return fmt.Errorf("a dry run of %s is queued, and would swallow this run: try again once it has started", repo.Name)
	}
	if opts != nil && repo.State == operator.StateScheduled {
		return fmt.Errorf("a normal run of %s is queued, and this would turn it into a dry run: try again once it has finished", repo.Name)
	}
	if err := a.send(ctx, s, func(ctx context.Context) error { return s.client.Run(ctx, job, repo.Name, opts) }); err != nil {
		return err
	}
	if opts == nil && !follow {
		a.println("queued " + repo.Name + " - renovate logs " + repo.Name + " --follow watches it")
		return nil
	}
	what := ""
	if opts != nil {
		what = "a dry run of "
	}
	if follow {
		a.watching = "the run"
		a.note("queued " + what + repo.Name + ", waiting for it to start (Ctrl-C stops watching, not the run)")
	}
	if repo.State != operator.StateScheduled {
		// The operator answers from a cache, which can still hold the run
		// before. Look often, to catch the run while it is queued: only then
		// does the operator say that it is a dry one.
		const often = 8
		before := repo
		var err error
		repo, err = a.await(ctx, s, job, repo, a.poll/often, settlePolls*often, func(r operator.Repo) bool { return moved(before, r) })
		if errors.Is(err, errStillWaiting) {
			return fmt.Errorf("the operator took the request, but %s isn't in its queue: check renovate status", repo.Name)
		}
		if err != nil {
			return err
		}
	}
	if opts != nil && !repo.QueuedDryRun() {
		a.note("warning: couldn't confirm that this is the dry run - if another run started at that moment, the operator dropped the request")
	}
	if !follow {
		a.println("queued " + what + repo.Name + " - the result is only in its log: renovate logs " + repo.Name + " --follow")
		return nil
	}
	return a.follow(ctx, s, job, repo, opts)
}

// send asks the operator to do something. A request that fails without an answer may still have
// arrived.
func (a *app) send(ctx context.Context, s *session, request func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	err := request(ctx)
	var status *operator.StatusError
	if err != nil && !errors.As(err, &status) {
		return fmt.Errorf("%w - it may have gone through all the same: check renovate status", s.explain(err))
	}
	return err
}

// moved reports whether the repo has changed state since before.
func moved(before, now operator.Repo) bool {
	return now.State != before.State || !now.LastTransition.Equal(before.LastTransition)
}

func (a *app) runJob(ctx context.Context, s *session, job operator.Job, follow bool) error {
	if err := canRun(job); err != nil {
		return err
	}
	if len(job.Repos) == 0 {
		return fmt.Errorf("the operator has found no repos for job %s", job.Name)
	}
	repos := slices.Clone(job.Repos)
	slices.SortFunc(repos, func(a, b operator.Repo) int { return strings.Compare(a.Name, b.Name) })
	var queue []operator.Repo
	var names []string
	for _, r := range repos {
		switch r.State {
		case operator.StateRunning:
			a.println("skipped " + r.Name + " - already running")
		case operator.StateScheduled:
			a.println("skipped " + r.Name + " - already queued")
		default:
			queue, names = append(queue, r), append(names, r.Name)
		}
	}
	if len(queue) == 0 {
		return fmt.Errorf("nothing to queue: every repo in job %s is already queued or running", job.Name)
	}
	if err := a.send(ctx, s, func(ctx context.Context) error { return s.client.RunAll(ctx, job, names) }); err != nil {
		return err
	}
	for _, n := range names {
		a.println("queued  " + n)
	}
	if !follow {
		return nil
	}
	return a.followJob(ctx, s, job, queue)
}

// followJob prints a line each time one of the queued repos starts or ends,
// and reports exitRunFailed unless all of them completed.
func (a *app) followJob(ctx context.Context, s *session, job operator.Job, queued []operator.Repo) error {
	a.watching = "the run"
	style := term.NewStyle(a.out, a.noColor)
	width := 0
	for _, r := range queued {
		width = max(width, len(r.Name))
	}
	say := func(r operator.Repo, text string) { a.println(fmt.Sprintf("%-*s  %s", width, r.Name, text)) }

	last := map[string]operator.Repo{} // as of the look before
	for _, r := range queued {
		last[r.Name] = r
	}
	completed, unseen := 0, 0
	for waiting := slices.Clone(queued); len(waiting) > 0; {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(a.poll):
		}
		jobs, err := s.jobs(ctx)
		if err != nil {
			return err
		}
		now := map[string]operator.Repo{}
		for _, j := range jobs {
			if j.Name == job.Name && j.Namespace == job.Namespace {
				for _, r := range j.Repos {
					now[r.Name] = r
				}
			}
		}
		anyMoved := false
		waiting = slices.DeleteFunc(waiting, func(r operator.Repo) bool {
			before := last[r.Name]
			n, ok := now[r.Name]
			if !ok {
				say(r, style.Red("gone: the operator no longer covers it"))
				return true
			}
			if !moved(before, n) {
				return false
			}
			anyMoved = true
			last[r.Name] = n
			switch {
			case before.State == operator.StateRunning && !n.State.Finished():
				say(r, style.Yellow("ended, result unknown: another run was queued meanwhile"))
				return true
			case n.State == operator.StateRunning:
				say(r, style.Cyan("started"))
				return false
			case n.State == operator.StateScheduled:
				return false
			case n.State == operator.StateCompleted:
				completed++
				text, warned := completedText(n)
				if warned {
					say(r, style.Yellow(text))
				} else {
					say(r, style.Green(text))
				}
				return true
			}
			say(r, style.Red(term.Clean(string(n.State))))
			return true
		})
		// Until the operator's cache catches up, nothing has moved at all.
		if unseen >= 0 {
			if unseen++; anyMoved {
				unseen = -1
			} else if unseen >= settlePolls {
				return fmt.Errorf("the operator took the request, but job %s's repos aren't in its queue: check renovate status", job.Name)
			}
		}
	}
	text := fmt.Sprintf("%d of %s completed", completed, plural(len(queued), "run"))
	if completed < len(queued) {
		a.println(style.Red(text))
		return &exitError{code: exitRunFailed}
	}
	a.println(style.Green(text))
	return nil
}
