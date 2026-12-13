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

// Repo is one repository's state and the result of its last normal run.
type Repo struct {
	Name           string      `json:"name"`
	State          State       `json:"status"`
	LastTransition time.Time   `json:"lastTransition"`
	Duration       string      `json:"duration"`
	Result         string      `json:"renovateResultStatus"`
	PRs            *PRActivity `json:"prActivity"`
	LogIssues      *LogIssues  `json:"logIssues"`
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
