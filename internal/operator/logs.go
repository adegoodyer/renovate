package operator

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
)

// LogStream is a repo's latest run log, one JSON object a line.
type LogStream struct {
	body io.ReadCloser
	r    *bufio.Reader
}

// Logs opens the log of the repo's latest run. While the operator has the
// repo as running, the stream stays open until the run ends. A queued repo
// still gives the run before.
func (c *Client) Logs(ctx context.Context, job Job, repo string) (*LogStream, error) {
	const path = "/api/v1/logs"
	q := url.Values{"namespace": {job.Namespace}, "renovate": {job.Name}, "project": {repo}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, callError(err)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		return nil, statusError(resp.StatusCode, path, body)
	}
	return &LogStream{body: resp.Body, r: bufio.NewReader(resp.Body)}, nil
}

// Next returns the next line, or io.EOF once the operator says the log is
// done. That can also mean the operator lost the run's pod, so it doesn't
// prove the run ended. A stream cut short is io.ErrUnexpectedEOF.
func (s *LogStream) Next() ([]byte, error) {
	for {
		line, err := s.r.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, err
		}
		line = bytes.TrimSpace(line)
		if bytes.Equal(line, []byte("event: done")) {
			return nil, io.EOF
		}
		if data, ok := bytes.CutPrefix(line, []byte("data: ")); ok {
			return data, nil
		}
	}
}

// Close ends the stream.
func (s *LogStream) Close() { _ = s.body.Close() }
