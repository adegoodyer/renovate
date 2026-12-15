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

	"github.com/adegoodyer/renovate/internal/attention"
	"github.com/adegoodyer/renovate/internal/operator"
	"github.com/adegoodyer/renovate/internal/term"
)

func (a *app) statusCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "status [job | owner/repo]",
		Short: "Every repo's last run, next run and what needs attention",
		Long: `status shows every repo the operator covers: its last run, its next one, and
what needs attention. Name a job (no slash) or a repo (with one) to see only
that, with its pull requests.

Pull requests, warnings and errors are from the last run. The operator doesn't
look again until the next one, so a listed pull request may be merged by now.

status exits 0 even when something needs attention.`,
		Example: `  renovate status
  renovate status mrm              # every repo in the mrm job, with its PRs
  renovate status adegoodyer/mrm   # one repo
  renovate status --json`,
		Args: cobra.MaximumNArgs(1),
		ValidArgsFunction: a.completeArgs(1, func(jobs []operator.Job, _ []string) []string {
			return append(pickJobs(jobs, nil), pickRepos(jobs, "", nil)...)
		}),
		RunE: func(c *cobra.Command, args []string) error {
			target := ""
			if len(args) > 0 {
				target = args[0]
			}
			return a.status(c.Context(), target)
		},
	}
	c.Flags().BoolVar(&a.json, "json", false, "JSON output")
	return c
}

func (a *app) status(ctx context.Context, target string) error {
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
	report := buildReport(s.version, jobs, a.now())
	if a.json {
		enc := json.NewEncoder(a.out)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(report)
	}
	a.printReport(report, target != "")
	return nil
}

// selectJobs narrows jobs to the target: a job's name, or a repo's when it
// has a slash. A repo covered by two jobs is kept in both.
func selectJobs(jobs []operator.Job, target string) ([]operator.Job, error) {
	if target == "" {
		return jobs, nil
	}
	isRepo := strings.Contains(target, "/")
	var found []operator.Job
	var names []string
	for _, j := range jobs {
		if !isRepo {
			names = append(names, j.Name)
			if j.Name == target {
				found = append(found, j)
			}
			continue
		}
		var repos []operator.Repo
		for _, r := range j.Repos {
			names = append(names, r.Name)
			if r.Name == target {
				repos = append(repos, r)
			}
		}
		if len(repos) > 0 {
			j.Repos = repos
			found = append(found, j)
		}
	}
	if len(found) > 0 {
		return found, nil
	}
	kind := "job"
	if isRepo {
		kind = "repo"
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no %s %q: the operator has none", kind, target)
	}
	slices.Sort(names)
	return nil, fmt.Errorf("no %s %q - the operator has: %s", kind, target, strings.Join(slices.Compact(names), ", "))
}

// The report is what status prints, and its --json schema.
type report struct {
	OperatorVersion string      `json:"operatorVersion"`
	Jobs            []jobReport `json:"jobs"`

	now time.Time
}

type jobReport struct {
	Name      string              `json:"name"`
	Namespace string              `json:"namespace"`
	Schedule  string              `json:"schedule"`
	NextRun   *time.Time          `json:"nextRun"`
	Suspended bool                `json:"suspended"`
	Attention []attention.Finding `json:"attention"`
	// MissedRunsChecked is false when the CLI can't read the schedule the way
	// the operator does, so a missed run would go unnoticed.
	MissedRunsChecked bool         `json:"missedRunsChecked"`
	Repos             []repoReport `json:"repos"`
}

type repoReport struct {
	Name  string         `json:"name"`
	State operator.State `json:"state"`
	Since *time.Time     `json:"since"`
	// Duration and everything below it describe the last finished run.
	Duration  string              `json:"duration,omitempty"`
	Result    string              `json:"result,omitempty"`
	Attention []attention.Finding `json:"attention"`
	PRs       *prReport           `json:"prs,omitempty"`
}

type prReport struct {
	Merged        int `json:"merged"`
	Created       int `json:"created"`
	Updated       int `json:"updated"`
	NeedsApproval int `json:"needsApproval"`
	Unchanged     int `json:"unchanged"`
	// Waiting are updates Renovate holds back, e.g. by its hourly PR limit.
	// They have no PR yet; the operator calls them unchanged.
	Waiting   int     `json:"waiting"`
	Truncated bool    `json:"truncated"`
	List      []prRow `json:"list"`
}

type prRow struct {
	Number int    `json:"number,omitempty"`
	Action string `json:"action"`
	Title  string `json:"title"`
	Branch string `json:"branch"`
	URL    string `json:"url,omitempty"`
}

func buildReport(version string, jobs []operator.Job, now time.Time) report {
	rep := report{OperatorVersion: version, Jobs: []jobReport{}, now: now}
	for _, j := range jobs {
		_, checked := attention.LastDue(j, now)
		jr := jobReport{
			Name: j.Name, Namespace: j.Namespace, Schedule: j.CronExpression,
			NextRun: timePtr(j.NextSchedule), Suspended: j.Suspended,
			Attention: orEmpty(attention.Job(j)), MissedRunsChecked: checked, Repos: []repoReport{},
		}
		for _, r := range j.Repos {
			jr.Repos = append(jr.Repos, repoReport{
				Name: r.Name, State: r.State, Since: timePtr(r.LastTransition), Duration: r.Duration,
				Result: r.Result, Attention: orEmpty(attention.Repo(j, r, now)), PRs: buildPRs(j, r),
			})
		}
		rep.Jobs = append(rep.Jobs, jr)
	}
	return rep
}

func buildPRs(j operator.Job, r operator.Repo) *prReport {
	p := r.PRs
	if p == nil {
		return nil
	}
	out := &prReport{
		Merged: p.Automerged, Created: p.Created, Updated: p.Updated, NeedsApproval: p.NeedsApproval,
		Unchanged: p.Unchanged, Truncated: p.Truncated, List: []prRow{},
	}
	for _, pr := range p.PRs {
		action := pr.Action
		switch {
		case action == "automerged":
			action = "merged"
		case action == "unchanged" && pr.Number == 0:
			action = "waiting"
			out.Waiting++
			out.Unchanged--
		}
		out.List = append(out.List, prRow{
			Number: pr.Number, Action: action, Title: pr.Title, Branch: pr.Branch, URL: j.PRURL(r.Name, pr.Number),
		})
	}
	return out
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// orEmpty keeps a nil list out of the JSON.
func orEmpty(f []attention.Finding) []attention.Finding {
	if f == nil {
		return []attention.Finding{}
	}
	return f
}

const (
	glyphOK      = "✓"
	glyphSerious = "✗"
	glyphMinor   = "!"
	glyphRunning = "▸"
	glyphQueued  = "…"
	glyphOther   = "-"
)

// repoRow is one line of the table: a repo in a job, or a job with no repos.
type repoRow struct {
	job  jobReport
	repo *repoReport
}

// repoRows orders the report by repo name, then job. Jobs with no repos come
// last.
func repoRows(rep report) []repoRow {
	var rows, empty []repoRow
	for _, j := range rep.Jobs {
		if len(j.Repos) == 0 {
			empty = append(empty, repoRow{job: j})
		}
		for i := range j.Repos {
			rows = append(rows, repoRow{j, &j.Repos[i]})
		}
	}
	slices.SortStableFunc(rows, func(a, b repoRow) int {
		return cmp.Or(
			strings.Compare(strings.ToLower(a.repo.Name), strings.ToLower(b.repo.Name)),
			strings.Compare(a.job.Name, b.job.Name))
	})
	return append(rows, empty...)
}

func (a *app) printReport(rep report, detail bool) {
	style := term.NewStyle(a.out, a.noColor)
	rows := repoRows(rep)
	table := [][]string{{"", "REPO", "JOB", "LAST RUN", "TOOK", "NEXT", "OPEN PRS", "MERGED", "CREATED", "UPDATED"}}
	for _, r := range rows {
		next := nextRun(r.job, rep.now)
		if r.repo == nil {
			table = append(table, []string{repoGlyph(r), "(no repos found)", r.job.Name, "", "", next})
			continue
		}
		table = append(table, append([]string{repoGlyph(r), r.repo.Name, r.job.Name,
			lastRun(*r.repo, rep.now), r.repo.Duration, next}, prCounts(r.repo.PRs)...))
	}
	alignRight(table, firstCount)
	term.Table(a.out, table, func(row, col int, cell string) string {
		if row == 0 {
			return style.Dim(cell)
		}
		return colourCell(style, rows[row-1], col, cell)
	})
	a.println()

	findings := findingRows(rows)
	if len(findings) > 0 {
		a.println(style.Bold("Needs attention"))
		term.Table(a.out, findings, func(_, col int, cell string) string {
			if col == 0 {
				return "  " + colourGlyph(style, strings.TrimSpace(cell))
			}
			return cell
		})
		a.println()
	}
	if detail {
		for _, r := range rows {
			if r.repo != nil {
				a.printPRs(style, *r.repo)
			}
		}
	}
	var unchecked []string
	for _, j := range rep.Jobs {
		if !j.MissedRunsChecked && !j.Suspended {
			unchecked = append(unchecked, j.Name)
		}
	}
	if len(unchecked) > 0 {
		a.println(style.Dim("Can't tell whether these jobs missed a run, as their schedule reads differently here: " + strings.Join(unchecked, ", ")))
	}
	if detail {
		a.printPRFooter(style, rows, rep.now)
		return
	}
	a.println(summary(style, rows))
}

// printPRFooter ends status for a job or repo: how old each repo's pull
// requests are, and how many are open.
func (a *app) printPRFooter(style term.Style, rows []repoRow, now time.Time) {
	var ages [][]string
	prs, approval := 0, 0
	repos := map[string]bool{}
	for _, r := range rows {
		if r.repo == nil || r.repo.PRs == nil || len(r.repo.PRs.List) == 0 {
			continue
		}
		note := ""
		switch {
		case !r.repo.State.Finished():
			note = "listed from the run before"
		case r.job.Suspended:
			note = "job suspended"
		}
		ages = append(ages, []string{"  " + term.Clean(r.repo.Name), lastRun(*r.repo, now), note})
		for _, p := range r.repo.PRs.List {
			switch {
			case p.Action == "needs-approval":
				approval++
			case p.Number > 0 && p.Action != "merged" && p.Action != "waiting":
				prs++
			default:
				continue
			}
			repos[r.repo.Name] = true
		}
	}
	if len(ages) > 0 {
		a.println(style.Dim("As of each repo's last run"))
		term.Table(a.out, ages, func(_, _ int, cell string) string { return style.Dim(cell) })
		a.println()
	}
	text := openSummary(prs, approval, len(repos))
	if slices.ContainsFunc(rows, func(r repoRow) bool { return len(r.findings()) > 0 }) {
		text += " · " + summary(style, rows)
	}
	a.println(text)
}

// openSummary is the last line for a job or repo.
func openSummary(prs, approval, repos int) string {
	parts := slices.DeleteFunc([]string{
		counted(prs, "open pull request", ""), counted(approval, "update", " waiting for approval"),
	}, func(p string) bool { return p == "" })
	if len(parts) == 0 {
		return "No open pull requests"
	}
	return strings.Join(parts, ", ") + " in " + plural(repos, "repo")
}

// counted is n nouns and what follows, or nothing when n is 0.
func counted(n int, noun, rest string) string {
	if n == 0 {
		return ""
	}
	return plural(n, noun) + rest
}

// findingRows lists every finding, serious ones first. A job's own findings
// are listed once, not for each of its repos.
func findingRows(rows []repoRow) [][]string {
	var serious, minor [][]string
	add := func(name string, list []attention.Finding) {
		for _, f := range list {
			if f.Severity == attention.Serious {
				serious = append(serious, []string{"  " + glyphSerious, name, term.Clean(f.Message)})
			} else {
				minor = append(minor, []string{"  " + glyphMinor, name, term.Clean(f.Message)})
			}
		}
	}
	seen := map[string]bool{}
	for _, r := range rows {
		if key := r.job.Namespace + "/" + r.job.Name; !seen[key] {
			seen[key] = true
			add("job "+r.job.Name, r.job.Attention)
		}
		if r.repo != nil {
			add(r.repo.Name, r.repo.Attention)
		}
	}
	return slices.Concat(serious, minor)
}

// summary is the last line, in the colour of the worst finding.
func summary(style term.Style, rows []repoRow) string {
	repos, flagged, emptyJobs := 0, 0, 0
	colour := style.Green
	for _, r := range rows {
		findings := r.findings()
		if hasSerious(findings) {
			colour = style.Red
		} else if len(findings) > 0 && flagged+emptyJobs == 0 {
			colour = style.Yellow
		}
		switch {
		case r.repo != nil:
			repos++
			if len(findings) > 0 {
				flagged++
			}
		case len(findings) > 0:
			emptyJobs++
		}
	}
	text := plural(repos, "repo")
	if flagged > 0 {
		text += fmt.Sprintf(", %d needing attention", flagged)
	}
	if emptyJobs > 0 {
		text += ", " + plural(emptyJobs, "job") + " without repos needing attention"
	}
	if flagged+emptyJobs == 0 {
		if repos == 0 {
			return text
		}
		text += ", all fine"
	}
	return colour(text)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// findings are the job's and the repo's.
func (r repoRow) findings() []attention.Finding {
	if r.repo == nil {
		return r.job.Attention
	}
	return slices.Concat(r.job.Attention, r.repo.Attention)
}

func hasSerious(list []attention.Finding) bool {
	return slices.ContainsFunc(list, func(f attention.Finding) bool { return f.Severity == attention.Serious })
}

func (a *app) printPRs(style term.Style, r repoReport) {
	if r.PRs == nil || len(r.PRs.List) == 0 {
		return
	}
	a.println(style.Bold("Pull requests for " + term.Clean(r.Name)))
	var rows [][]string
	var urls []string
	for _, p := range r.PRs.List {
		where := p.URL
		if where == "" {
			where = term.Clean(p.Branch)
		}
		num := ""
		if p.Number > 0 {
			num = "#" + strconv.Itoa(p.Number)
		}
		rows = append(rows, []string{"  " + num, term.Clean(p.Action), term.Clean(p.Title), where})
		urls = append(urls, p.URL)
	}
	term.Table(a.out, rows, func(row, col int, cell string) string {
		if col == 0 {
			num := strings.TrimLeft(cell, " ")
			return cell[:len(cell)-len(num)] + style.Link(term.Clean(urls[row]), num)
		}
		if col == 1 {
			return colourAction(style, strings.TrimSpace(cell), cell)
		}
		return cell
	})
	if r.PRs.Truncated {
		a.println(style.Dim("  ...and more: the operator lists only the first ones"))
	}
	a.println()
}

func (a *app) println(s ...any) { _, _ = fmt.Fprintln(a.out, s...) }

// repoGlyph is the worst finding, else the state.
func repoGlyph(r repoRow) string {
	findings := r.findings()
	if hasSerious(findings) {
		return glyphSerious
	}
	if len(findings) > 0 {
		return glyphMinor
	}
	if r.repo == nil {
		return glyphOther
	}
	switch r.repo.State {
	case operator.StateCompleted:
		return glyphOK
	case operator.StateRunning:
		return glyphRunning
	case operator.StateScheduled:
		return glyphQueued
	}
	return glyphOther
}

func lastRun(r repoReport, now time.Time) string {
	if r.Since == nil {
		return term.Clean(string(r.State))
	}
	age := term.Age(now.Sub(*r.Since))
	switch r.State {
	case operator.StateRunning:
		return "running for " + age
	case operator.StateScheduled:
		return "queued for " + age
	}
	text := age + " ago"
	if r.State != operator.StateCompleted {
		text = term.Clean(string(r.State)) + " " + text
	}
	// Renovate can finish cleanly without doing anything, e.g. "No Config".
	if r.Result != "" && r.Result != "done" {
		text += " (" + term.Clean(r.Result) + ")"
	}
	return text
}

func nextRun(j jobReport, now time.Time) string {
	switch {
	case j.Suspended:
		return "suspended"
	case j.NextRun == nil:
		return "-"
	}
	return "in " + term.Age(j.NextRun.Sub(now))
}

// Columns of the status table. From firstCount on they are PR counts.
const (
	lastRunCol = 3
	nextCol    = 5
	firstCount = 6
	noCount    = "-"
)

// prCounts are the cells for open, merged, created and updated. Open is every
// PR the last run saw and didn't merge. Updates held back or waiting for
// approval have no PR yet.
func prCounts(p *prReport) []string {
	if p == nil {
		return nil
	}
	var cells []string
	for _, n := range []int{p.Created + p.Updated + p.Unchanged, p.Merged, p.Created, p.Updated} {
		cell := noCount
		if n > 0 {
			cell = strconv.Itoa(n)
		}
		cells = append(cells, cell)
	}
	return cells
}

func colourCell(style term.Style, r repoRow, col int, cell string) string {
	switch {
	case col == 0:
		return colourGlyph(style, cell)
	case col == lastRunCol && r.repo != nil:
		switch r.repo.State {
		case operator.StateFailed:
			return style.Red(cell)
		case operator.StateRunning, operator.StateScheduled:
			return style.Cyan(cell)
		}
	case col == nextCol && r.job.Suspended:
		return style.Yellow(cell)
	case col >= firstCount:
		return colourCount(style, col, cell)
	}
	return cell
}

func colourGlyph(style term.Style, glyph string) string {
	switch glyph {
	case glyphOK:
		return style.Green(glyph)
	case glyphSerious:
		return style.Red(glyph)
	case glyphMinor:
		return style.Yellow(glyph)
	}
	return style.Cyan(glyph)
}

// colourCount colours a count as the operator's UI does its badges. Open has
// no badge there.
func colourCount(style term.Style, col int, cell string) string {
	if strings.TrimSpace(cell) == noCount {
		return style.Dim(cell)
	}
	switch col - firstCount {
	case 1:
		return style.Merged(cell)
	case 2:
		return style.Created(cell)
	case 3:
		return style.Updated(cell)
	}
	return cell
}

func colourAction(style term.Style, action, cell string) string {
	switch action {
	case "merged":
		return style.Merged(cell)
	case "created":
		return style.Created(cell)
	case "updated":
		return style.Updated(cell)
	case "needs-approval":
		return style.NeedsApproval(cell)
	}
	return style.Dim(cell)
}

// alignRight pads the cells from column first on, so numbers line up under
// the end of their heading.
func alignRight(rows [][]string, first int) {
	for c := first; c < len(rows[0]); c++ {
		for _, row := range rows[1:] {
			if c < len(row) {
				row[c] = fmt.Sprintf("%*s", len(rows[0][c]), row[c])
			}
		}
	}
}
