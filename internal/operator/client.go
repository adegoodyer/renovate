// Package operator is a client for the renovate-operator's HTTP API. The
// API has no reference docs: the types follow the operator's source, and a
// response that doesn't fit them is an error rather than an empty result.
package operator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// SupportedMajor is the operator release line this client is written for.
const SupportedMajor = "7"

// maxBody bounds a response; hundreds of repos with 100 PRs each fit.
const maxBody = 64 << 20

// Client calls the API at a base URL.
type Client struct {
	base string
	http *http.Client
}

// New returns a client for the operator at base, e.g. http://127.0.0.1:8081.
func New(base string) *Client {
	return &Client{
		base: strings.TrimRight(base, "/"),
		// No proxy (the base is a local port-forward), and no redirects: one
		// would be a login page, not the API.
		http: &http.Client{
			Transport:     &http.Transport{},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

// Version is the operator's version.
func (c *Client) Version(ctx context.Context) (string, error) {
	var v struct {
		Version string `json:"version"`
	}
	if err := c.get(ctx, "/api/v1/version", &v); err != nil {
		return "", err
	}
	if v.Version == "" {
		return "", unexpected("/api/v1/version", errors.New("no version in it"))
	}
	return v.Version, nil
}

// Supported reports whether version is in the supported release line.
func Supported(version string) bool {
	major, _, ok := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	return ok && major == SupportedMajor
}

// Jobs lists every RenovateJob with its repos.
func (c *Client) Jobs(ctx context.Context) ([]Job, error) {
	const path = "/api/v1/renovatejobs"
	var jobs []Job
	if err := c.get(ctx, path, &jobs); err != nil {
		return nil, err
	}
	if jobs == nil {
		return nil, unexpected(path, errors.New("not a list"))
	}
	for i, j := range jobs {
		if j.Name == "" || j.Namespace == "" {
			return nil, unexpected(path, fmt.Errorf("job %d has no name or namespace", i+1))
		}
		if j.Repos == nil {
			return nil, unexpected(path, fmt.Errorf("job %s has no projects list", j.Name))
		}
		for _, r := range j.Repos {
			if r.Name == "" || r.State == "" {
				return nil, unexpected(path, fmt.Errorf("job %s has a project with no name or status", j.Name))
			}
		}
	}
	return jobs, nil
}

// Run queues one repo of the job; opts may be nil. The operator starts it
// within about ten seconds, or once the job's and its own limits on parallel
// runs allow.
//
// Look at the repo's state first, as the operator accepts requests it then
// changes: while the repo is running it drops one with options, and while a
// run is queued the two become one, which keeps the options of either.
func (c *Client) Run(ctx context.Context, job Job, repo string, opts *RunOptions) error {
	body := map[string]any{"renovateJob": job.Name, "namespace": job.Namespace, "project": repo}
	if opts != nil {
		body["executionOptions"] = opts
	}
	return c.post(ctx, "/api/v1/renovate", body)
}

// RunAll queues the given repos of the job. The operator skips any that are
// queued or running by then.
func (c *Client) RunAll(ctx context.Context, job Job, repos []string) error {
	if len(repos) == 0 {
		// The operator takes an empty list to mean every repo.
		return errors.New("no repos to run")
	}
	return c.post(ctx, "/api/v1/renovate/all", map[string]any{
		"renovateJob": job.Name, "namespace": job.Namespace, "projects": repos,
	})
}

// Discover makes the operator look for the repos the job covers. New ones are
// queued; the job's others don't run. It starts nothing when a discovery is
// running already.
func (c *Client) Discover(ctx context.Context, job Job) error {
	return c.post(ctx, "/api/v1/discovery/start", map[string]any{"renovateJob": job.Name, "namespace": job.Namespace})
}

// Cancel stops the repo's running run and deletes its log. Only call it for a
// running repo: for any other the operator still deletes the last run's log.
func (c *Client) Cancel(ctx context.Context, job Job, repo string) error {
	return c.post(ctx, "/api/v1/renovate/cancel", map[string]any{"renovateJob": job.Name, "namespace": job.Namespace, "project": repo})
}

// SetSuspend suspends or resumes the jobs. When the operator can't change one
// of them it still changes the others, and answers with an error.
func (c *Client) SetSuspend(ctx context.Context, jobs []Job, suspend bool) (SuspendResult, error) {
	const path = "/api/v1/renovatejob/suspend"
	refs := make([]map[string]string, 0, len(jobs))
	for _, j := range jobs {
		refs = append(refs, map[string]string{"name": j.Name, "namespace": j.Namespace})
	}
	var done SuspendResult
	if err := c.postFor(ctx, path, map[string]any{"renovateJobs": refs, "suspend": suspend}, &done); err != nil {
		return done, err
	}
	if len(done.Changed)+len(done.Unchanged) == 0 {
		return done, unexpected(path, errors.New("no jobs in it"))
	}
	return done, nil
}

func (c *Client) get(ctx context.Context, path string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	return c.do(req, path, into)
}

// post is for requests answered with only a message.
func (c *Client) post(ctx context.Context, path string, body any) error {
	var done struct {
		Message string `json:"message"`
	}
	if err := c.postFor(ctx, path, body, &done); err != nil {
		return err
	}
	if done.Message == "" {
		return unexpected(path, errors.New("no message in it"))
	}
	return nil
}

func (c *Client) postFor(ctx context.Context, path string, body, into any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, path, into)
}

func (c *Client) do(req *http.Request, path string, into any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return callError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return fmt.Errorf("reading the operator's answer: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return statusError(resp.StatusCode, path, body)
	}
	if err := json.Unmarshal(body, into); err != nil {
		return unexpected(path, err)
	}
	return nil
}

// callError drops the URL net/http puts in front: it is the port-forward's
// random local port.
func callError(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return fmt.Errorf("calling the operator: %w", err)
}

// StatusError is an answer other than 200.
type StatusError struct {
	Code    int
	Path    string
	Message string
}

func (e *StatusError) Error() string {
	text := fmt.Sprintf("the operator answered %d to %s", e.Code, e.Path)
	if e.Message != "" {
		text += ": " + e.Message
	}
	return text
}

func statusError(code int, path string, body []byte) error {
	if code == http.StatusUnauthorized || (code >= 300 && code < 400) {
		return errors.New("the operator wants a login (its own OIDC or GitHub sign-in is on), which this CLI doesn't support")
	}
	var e struct{ Message string }
	_ = json.Unmarshal(body, &e)
	return &StatusError{Code: code, Path: path, Message: e.Message}
}

func unexpected(path string, err error) error {
	return fmt.Errorf("the operator's answer to %s isn't what this CLI expects (its API may have changed): %w", path, err)
}
