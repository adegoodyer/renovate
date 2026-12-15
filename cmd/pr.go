package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

// prStates are what --state takes, and the actions each one keeps.
var prStates = map[string]func(prRow) bool{
	"open": func(p prRow) bool {
		return p.Action == "needs-approval" || (p.Number > 0 && p.Action != "merged" && p.Action != "waiting")
	},
	"merged":  func(p prRow) bool { return p.Action == "merged" },
	"waiting": func(p prRow) bool { return p.Action == "waiting" },
	"all":     func(prRow) bool { return true },
}

// prOrder puts what needs you first.
var prOrder = map[string]int{"needs-approval": 0, "created": 1, "updated": 2, "unchanged": 3, "waiting": 4, "merged": 5}

func (a *app) prCmd() *cobra.Command {
	state := "open"
	c := &cobra.Command{
		Use:   "pr [job | owner/repo]",
		Short: "Every repo's pull requests, in one list",
		Long: `pr lists the pull requests Renovate has open, across every repo the operator
covers. Name a job (no slash) or a repo (with one) to see only that.

Updates waiting for your approval on the dependency dashboard come first: they
have no pull request until you approve them.

The list is from each repo's last run, as the footer says. The operator doesn't
look again until the next one, so a listed pull request may be merged by now.`,
		Example: `  renovate pr
  renovate pr mrm              # every repo in the mrm job
  renovate pr adegoodyer/mrm   # one repo
  renovate pr --state all
  renovate pr --json | jq -r '.[].url'`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: a.completeArgs(1, func(jobs []operator.Job, _ []string) []string {
			return append(pickJobs(jobs, nil), pickRepos(jobs, "", nil)...)
		}),
		RunE: func(c *cobra.Command, args []string) error {
			if _, ok := prStates[state]; !ok {
				return fmt.Errorf("--state %q: use open, merged, waiting or all", state)
			}
			target := ""
			if len(args) > 0 {
				target = args[0]
			}
			return a.prs(c.Context(), target, state)
		},
	}
	c.Flags().StringVarP(&state, "state", "s", state, "open, merged, waiting or all")
	c.Flags().BoolVar(&a.json, "json", false, "JSON output")
	completeFlag(c, "state", cobra.FixedCompletions([]string{"open", "merged", "waiting", "all"}, cobra.ShellCompDirectiveNoFileComp))
	return c
}

// prListRow is one line of pr, and its --json schema.
type prListRow struct {
	Repo   string `json:"repo"`
	Job    string `json:"job"`
	Number int    `json:"number,omitempty"`
	Action string `json:"action"`
	Title  string `json:"title"`
	Branch string `json:"branch"`
	URL    string `json:"url,omitempty"`
	// AsOf is when the run the row comes from ended; null while a run is
	// queued or going, as the row is from the one before.
	AsOf *time.Time `json:"asOf"`
}

func (a *app) prs(ctx context.Context, target, state string) error {
	s, err := a.connect(ctx)
	if err != nil {
		return err
	}
	defer s.close()
	all, err := s.jobs(ctx)
	if err != nil {
		return err
	}
	jobs, err := selectJobs(all, target)
	if err != nil {
		return err
	}
	rep := buildReport(s.version, jobs, a.now())
	rows, sources := prList(rep, prStates[state])
	if a.json {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(rows)
	}
	a.printPRList(rep.now, rows, sources, state)
	return nil
}

// prSource is a repo the list draws on, for the footer.
type prSource struct {
	job  jobReport
	repo repoReport
}

// prList flattens the report into the rows keep wants, needing you first,
// then by repo and newest PR. A repo in two jobs is listed once, from its
// latest run.
func prList(rep report, keep func(prRow) bool) ([]prListRow, []prSource) {
	latest := map[string]prSource{}
	for _, j := range rep.Jobs {
		for _, r := range j.Repos {
			if r.PRs == nil {
				continue
			}
			if had, ok := latest[r.Name]; !ok || newer(r, had.repo) {
				latest[r.Name] = prSource{j, r}
			}
		}
	}
	rows := []prListRow{}
	var sources []prSource
	for _, src := range latest {
		var asOf *time.Time
		if src.repo.State.Finished() {
			asOf = src.repo.Since
		}
		n := len(rows)
		for _, p := range src.repo.PRs.List {
			if keep(p) {
				rows = append(rows, prListRow{
					Repo: src.repo.Name, Job: src.job.Name, Number: p.Number, Action: p.Action,
					Title: p.Title, Branch: p.Branch, URL: p.URL, AsOf: asOf,
				})
			}
		}
		if len(rows) > n || src.repo.PRs.Truncated {
			sources = append(sources, src)
		}
	}
	slices.SortFunc(rows, func(a, b prListRow) int {
		return cmp.Or(
			cmp.Compare(prOrder[a.Action], prOrder[b.Action]),
			strings.Compare(strings.ToLower(a.Repo), strings.ToLower(b.Repo)),
			cmp.Compare(b.Number, a.Number),
			strings.Compare(a.Branch, b.Branch))
	})
	slices.SortFunc(sources, func(a, b prSource) int {
		return strings.Compare(strings.ToLower(a.repo.Name), strings.ToLower(b.repo.Name))
	})
	return rows, sources
}

// newer reports whether a's run is later than b's. A run still going is
// newest, as its list is the one the operator shows.
func newer(a, b repoReport) bool {
	switch {
	case a.Since == nil:
		return false
	case b.Since == nil:
		return true
	}
	return a.Since.After(*b.Since)
}

func (a *app) printPRList(now time.Time, rows []prListRow, sources []prSource, state string) {
	style := term.NewStyle(a.out, a.noColor)
	if len(rows) > 0 {
		var table [][]string
		for _, r := range rows {
			num, where := "", r.URL
			if r.Number > 0 {
				num = "#" + strconv.Itoa(r.Number)
			}
			if where == "" {
				where = term.Clean(r.Branch)
			}
			table = append(table, []string{num, term.Clean(r.Repo), term.Clean(r.Action), term.Clean(r.Title), where})
		}
		term.Table(a.out, table, func(row, col int, cell string) string {
			switch col {
			case 0:
				return style.Link(term.Clean(rows[row].URL), cell)
			case 2:
				return colourAction(style, cell, cell)
			}
			return cell
		})
		a.println()
	}

	var truncated []string
	for _, s := range sources {
		if s.repo.PRs.Truncated {
			truncated = append(truncated, term.Clean(s.repo.Name))
		}
	}
	if len(truncated) > 0 {
		a.println(style.Dim("...and more in " + strings.Join(truncated, ", ") + ": the operator lists only the first ones"))
		a.println()
	}

	if len(sources) > 0 {
		a.println(style.Dim("As of each repo's last run"))
		var table [][]string
		for _, s := range sources {
			note := ""
			switch {
			case !s.repo.State.Finished():
				note = "listed from the run before"
			case s.job.Suspended:
				note = "job suspended"
			}
			table = append(table, []string{"  " + term.Clean(s.repo.Name), lastRun(s.repo, now), note})
		}
		term.Table(a.out, table, func(_, _ int, cell string) string { return style.Dim(cell) })
		a.println()
	}
	a.println(prSummary(rows, state))
}

// prSummary is the last line: what is listed, and how many repos it is in.
func prSummary(rows []prListRow, state string) string {
	repos := map[string]bool{}
	prs, updates := 0, 0
	for _, r := range rows {
		repos[r.Repo] = true
		if r.Number > 0 {
			prs++
		} else {
			updates++
		}
	}
	var parts []string
	switch state {
	case "open":
		parts = []string{counted(prs, "open pull request", ""), counted(updates, "update", " waiting for approval")}
	case "merged":
		parts = []string{counted(prs, "merged pull request", "")}
	case "waiting":
		parts = []string{counted(updates, "update", " waiting")}
	default:
		parts = []string{counted(prs, "pull request", ""), counted(updates, "update", " without one yet")}
	}
	parts = slices.DeleteFunc(parts, func(p string) bool { return p == "" })
	if len(parts) == 0 {
		return map[string]string{"open": "No open pull requests", "merged": "No merged pull requests",
			"waiting": "No updates waiting", "all": "No pull requests"}[state]
	}
	return strings.Join(parts, ", ") + " in " + plural(len(repos), "repo")
}

// counted is n nouns and what follows, or nothing when n is 0.
func counted(n int, noun, rest string) string {
	if n == 0 {
		return ""
	}
	return plural(n, noun) + rest
}
