package cmd

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/kube"
	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

// completeTimeout is how long Tab waits for the operator, which normally
// takes a tenth of a second.
const completeTimeout = 2 * time.Second

func completeFlag(c *cobra.Command, flag string, fn cobra.CompletionFunc) {
	if err := c.RegisterFlagCompletionFunc(flag, fn); err != nil {
		panic("completion for --" + flag + ": " + err.Error())
	}
}

// completeContexts suggests the kubeconfig's contexts. An error just means no
// suggestions.
func completeContexts(_ *cobra.Command, _ []string, typed string) ([]string, cobra.ShellCompDirective) {
	names, err := kube.Contexts()
	if err != nil {
		return nil, cobra.ShellCompDirectiveError
	}
	var out []string
	for _, n := range names {
		if strings.HasPrefix(n, typed) {
			out = append(out, n)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// pickNames chooses what to suggest from the operator's jobs, given the
// arguments already there.
type pickNames func(jobs []operator.Job, args []string) []string

// completeArgs suggests names from the operator for up to limit arguments.
func (a *app) completeArgs(limit int, pick pickNames) cobra.CompletionFunc {
	names := a.completeNames(pick)
	return func(c *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		if len(args) >= limit {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		return names(c, args, typed)
	}
}

// completeNames suggests names from the operator. An error just means no
// suggestions.
func (a *app) completeNames(pick pickNames) cobra.CompletionFunc {
	return func(c *cobra.Command, args []string, typed string) ([]string, cobra.ShellCompDirective) {
		const directive = cobra.ShellCompDirectiveNoFileComp
		ctx, cancel := context.WithTimeout(c.Context(), completeTimeout)
		defer cancel()
		s, err := a.connect(ctx)
		if err != nil {
			return nil, directive
		}
		defer s.close()
		jobs, err := s.jobs(ctx)
		if err != nil {
			return nil, directive
		}
		names := pick(jobs, args)
		slices.Sort(names)
		return slices.DeleteFunc(slices.Compact(names), func(n string) bool {
			return !strings.HasPrefix(n, typed) || term.Clean(n) != n
		}), directive
	}
}

// pickJobs names the jobs that keep wants, or every job when it is nil.
func pickJobs(jobs []operator.Job, keep func(operator.Job) bool) []string {
	var names []string
	for _, j := range jobs {
		if keep == nil || keep(j) {
			names = append(names, j.Name)
		}
	}
	return names
}

// pickRepos names the repos that keep wants, or every repo when it is nil, in
// the named job or in all of them.
func pickRepos(jobs []operator.Job, jobName string, keep func(operator.Repo) bool) []string {
	var names []string
	for _, j := range jobs {
		if jobName != "" && j.Name != jobName {
			continue
		}
		for _, r := range j.Repos {
			if keep == nil || keep(r) {
				names = append(names, r.Name)
			}
		}
	}
	return names
}

// pickJobsCovering is for --job: the jobs with the repo named, or every job
// before there is one.
func pickJobsCovering(jobs []operator.Job, args []string) []string {
	return pickJobs(jobs, func(j operator.Job) bool {
		return len(args) == 0 || slices.Contains(repoNames(j), args[0])
	})
}
