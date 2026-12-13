package operator

import "time"

// The API calls a repo a "project"; everything else here says repo.

// Job is one RenovateJob with the repos it covers.
type Job struct {
	Name             string    `json:"name"`
	Namespace        string    `json:"namespace"`
	CronExpression   string    `json:"cronExpression"`
	NextSchedule     time.Time `json:"nextSchedule"`
	Repos            []Repo    `json:"projects"`
	Platform         string    `json:"platform"`
	PlatformEndpoint string    `json:"platformEndpoint"`
	// Accepted is nil when the operator doesn't report it.
	Accepted        *bool  `json:"accepted"`
	AcceptedMessage string `json:"acceptedMessage"`
	Suspended       bool   `json:"suspended"`
	// MaySuspend is whether the operator lets anyone suspend and resume jobs
	// through its API.
	MaySuspend bool `json:"suspendFromUI"`
	// Discovery is the last discovery's state, or scheduled when there has
	// been none or its pod has been cleaned up.
	Discovery State `json:"discoveryStatus"`
}

// Rejected reports whether the operator's policy refuses the job.
func (j Job) Rejected() bool { return j.Accepted != nil && !*j.Accepted }

// State is where a repo is in its run cycle.
type State string

const (
	StateScheduled State = "scheduled"
	StateRunning   State = "running"
	StateCompleted State = "completed"
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
)

// Finished reports whether no run is queued or going.
func (s State) Finished() bool { return s != StateScheduled && s != StateRunning }

// SuspendResult says which jobs a suspend or resume changed, as
// "namespace/name".
type SuspendResult struct {
	Changed   []string `json:"changed"`
	Unchanged []string `json:"unchanged"`
}

// Repo is one repository's state and the result of its last normal run.
type Repo struct {
	Name           string      `json:"name"`
	State          State       `json:"status"`
	LastTransition time.Time   `json:"lastTransition"`
	Duration       string      `json:"duration"`
	Result         string      `json:"renovateResultStatus"`
	PRs            *PRActivity `json:"prActivity"`
	LogIssues      *LogIssues  `json:"logIssues"`
	// Options are a queued run's. The operator clears them as it starts, and
	// a dry run leaves Result, PRs and LogIssues as the last normal run's.
	Options *RunOptions `json:"executionOptions"`
}

// QueuedDryRun reports whether the repo is waiting for a dry run.
func (r Repo) QueuedDryRun() bool {
	return r.State == StateScheduled && r.Options != nil && r.Options.DryRun
}

// RunOptions change one run.
type RunOptions struct {
	DryRun bool `json:"dryRun,omitempty"`
	// BaseBranch runs against this branch, with the Renovate config on it.
	// The operator takes it only for a dry run.
	BaseBranch string `json:"baseBranch,omitempty"`
}

// PRActivity is what the last normal run did to pull requests.
type PRActivity struct {
	Automerged    int  `json:"automerged"`
	Created       int  `json:"created"`
	Updated       int  `json:"updated"`
	NeedsApproval int  `json:"needsApproval"`
	Unchanged     int  `json:"unchanged"`
	PRs           []PR `json:"prs"`
	Truncated     bool `json:"truncated"`
}

// PR is one pull request the last normal run saw.
type PR struct {
	Branch string `json:"branch"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	Action string `json:"action"`
}

// Renovate's log levels.
const (
	LevelWarn  = 40
	LevelError = 50
)

// LogIssues counts the last normal run's warnings and errors. Issues holds
// distinct messages, so it can be shorter than the counts.
type LogIssues struct {
	WarnCount  int        `json:"warnCount"`
	ErrorCount int        `json:"errorCount"`
	Issues     []LogIssue `json:"issues"`
}

// LogIssue is one warning or error message.
type LogIssue struct {
	Level   int    `json:"level"`
	Message string `json:"message"`
}
