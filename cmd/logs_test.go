package cmd

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	lineStart = `{"level":30,"msg":"Repository started","time":"2026-12-13T13:00:01Z","v":0}`
	lineWarn  = `{"level":40,"msg":"Package lookup failures","time":"2026-12-13T13:00:02Z","v":0}`
	lineEnd   = `{"level":30,"result":"done","msg":"Repository finished","time":"2026-12-13T13:00:03Z","v":0}`

	gone = 500
)

// state is what the fake operator says about acme/web at one look.
type state struct {
	status, since, extra string
}

// logServer answers each look at the jobs with the next state, then repeats
// the last, and each request for the log with the next entry of logs.
type logServer struct {
	mu        sync.Mutex
	states    []state
	logs      []func(http.ResponseWriter, *http.Request)
	suspended bool
	query     string
}

func (l *logServer) handle(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	var log func(http.ResponseWriter, *http.Request)
	var s state
	switch r.URL.Path {
	case "/api/v1/renovatejobs":
		s = l.states[0]
		if len(l.states) > 1 {
			l.states = l.states[1:]
		}
	case "/api/v1/logs":
		l.query = r.URL.RawQuery
		log = l.logs[0]
		if len(l.logs) > 1 {
			l.logs = l.logs[1:]
		}
	}
	l.mu.Unlock()
	switch {
	case log != nil:
		log(w, r)
	case s.status != "":
		_, _ = fmt.Fprintf(w, `[{"name":"apps","namespace":"ops","suspended":%v,"projects":[{"name":"acme/web","status":%q,"lastTransition":%q%s}]}]`,
			l.suspended, s.status, s.since, s.extra)
	default:
		_, _ = w.Write([]byte(`{"version":"7.2.0"}`))
	}
}

// stream sends the lines, then the operator's done event.
func stream(lines ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		for _, l := range lines {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", l)
		}
		_, _ = fmt.Fprint(w, "event: done\ndata: {}\n\n")
	}
}

// hang sends the lines and leaves the stream open, as for a running run.
func hang(lines ...string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		for _, l := range lines {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", l)
		}
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
}

func refuse(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(gone)
	_, _ = w.Write([]byte(`{"Message":"failed to get logs for project, probably the completed job has been cleaned up already","StatusCode":500,"Error":{}}`))
}

const (
	before = "2026-12-13T12:13:00Z"
	start  = "2026-12-13T13:00:00Z"
	finish = "2026-12-13T13:12:00Z"
)

func TestLogs(t *testing.T) {
	type handlers = []func(http.ResponseWriter, *http.Request)
	for _, tc := range []struct {
		name   string
		states []state
		logs   handlers
		args   []string
		code   int
		out    []string
		errOut string
	}{
		{"finished run", []state{{"completed", finish, ""}}, handlers{stream(lineStart, lineEnd)}, nil,
			0, []string{"Repository started", "Repository finished"}, ""},
		{"expired", []state{{"completed", finish, ""}}, handlers{refuse}, nil,
			2, nil, "the log of acme/web's last run (29m ago) is gone"},
		{"running, without follow, stops when caught up", []state{{"running", start, ""}}, handlers{hang(lineStart)}, nil,
			0, []string{"Repository started"}, "still going"},
		{"just started, without follow", []state{{"running", start, ""}}, handlers{refuse}, nil,
			2, nil, "only just started"},
		{"queued, without follow, is the run before", []state{{"scheduled", start, ""}}, handlers{stream(lineStart)}, nil,
			0, []string{"Repository started"}, "this is the run before"},
		{"cut short", []state{{"completed", finish, ""}},
			handlers{func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("data: " + lineStart + "\n\n")) }}, nil,
			2, []string{"Repository started"}, "cut short"},

		{"follow a run that completes", []state{{"running", start, ""}, {"running", start, ""},
			{"completed", finish, `,"duration":"12m 1s","logIssues":{"warnCount":1,"errorCount":0}`}},
			handlers{stream(lineStart, lineWarn, lineEnd)}, []string{"-f"},
			0, []string{"Package lookup failures"}, "run completed in 12m 1s, with 0 errors and 1 warning"},
		{"follow a run that fails", []state{{"running", start, ""}, {"failed", finish, ""}},
			handlers{stream(lineStart)}, []string{"-f"}, 1, []string{"Repository started"}, "run failed"},
		{"follow a run that is cancelled", []state{{"running", start, ""}, {"cancelled", finish, ""}},
			handlers{stream(lineStart)}, []string{"-f"}, 1, nil, "run cancelled"},
		{"follow waits for the queue and the pod", []state{{"scheduled", start, ""}, {"scheduled", start, ""}, {"running", start, ""},
			{"running", start, ""}, {"completed", finish, ""}},
			handlers{refuse, stream(lineStart, lineEnd)}, []string{"-f"}, 0, []string{"Repository finished"}, "run completed"},
		{"the pod never came up", []state{{"running", start, ""}, {"failed", finish, ""}},
			handlers{refuse}, []string{"-f"}, 1, nil, "run failed"},
		{"another run queued since, log complete", []state{{"running", start, ""}, {"scheduled", finish, ""}},
			handlers{stream(lineStart, lineEnd)}, []string{"-f"}, 0, nil, "run finished (another has been queued since"},
		{"another run queued since, log incomplete", []state{{"running", start, ""}, {"scheduled", finish, ""}},
			handlers{stream(lineStart)}, []string{"-f"}, 1, nil, "run ended before Renovate finished"},
		{"another run already going", []state{{"running", start, ""}, {"running", finish, ""}},
			handlers{stream(lineStart, lineEnd)}, []string{"-f"}, 0, nil, "run finished"},
		{"the log stops but the run goes on", []state{{"running", start, ""}},
			handlers{stream(lineStart)}, []string{"-f"}, 2, nil, "still going: try --follow again"},
		{"follow with nothing going", []state{{"failed", before, ""}},
			handlers{stream(lineStart)}, []string{"-f"}, 0, []string{"Repository started"}, "this was the latest"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := &logServer{states: tc.states, logs: tc.logs}
			res := runAgainst(t, context.Background(), srv.handle, append([]string{"logs", "acme/web", "--context", "home"}, tc.args...)...)
			if res.code != tc.code {
				t.Errorf("exit %d, want %d", res.code, tc.code)
			}
			for _, s := range tc.out {
				if strings.Count(res.out, s) != 1 {
					t.Errorf("want %q once in stdout:\n%s", s, res.out)
				}
			}
			if !strings.Contains(res.errOut, tc.errOut) || (tc.errOut == "" && res.errOut != "") {
				t.Errorf("stderr %q, want %q", res.errOut, tc.errOut)
			}
			if want := "namespace=ops&project=acme%2Fweb&renovate=apps"; srv.query != want {
				t.Errorf("asked for %q, want %q", srv.query, want)
			}
		})
	}
}

func TestLogsJSONIsTheRawLog(t *testing.T) {
	srv := &logServer{states: []state{{"completed", finish, ""}}, logs: []func(http.ResponseWriter, *http.Request){stream(lineStart, lineEnd)}}
	res := runAgainst(t, context.Background(), srv.handle, "logs", "acme/web", "--json", "--context", "home")
	if res.out != lineStart+"\n"+lineEnd+"\n" {
		t.Errorf("got %q", res.out)
	}
}

func TestFollowRefusesSuspendedQueue(t *testing.T) {
	srv := &logServer{states: []state{{"scheduled", start, ""}}, suspended: true}
	res := runAgainst(t, context.Background(), srv.handle, "logs", "acme/web", "-f", "--context", "home")
	if res.code != exitCannot || !strings.Contains(res.errOut, "job apps is suspended") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}

func TestInterruptedFollow(t *testing.T) {
	for name, s := range map[string]state{"watching": {"running", start, ""}, "queued": {"scheduled", start, ""}} {
		srv := &logServer{states: []state{s}, logs: []func(http.ResponseWriter, *http.Request){hang(lineStart)}}
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		res := runAgainst(t, ctx, srv.handle, "logs", "acme/web", "-f", "--context", "home")
		cancel()
		if res.code != exitInterrupted || !strings.HasSuffix(res.errOut, "stopped watching: the run carries on\n") ||
			strings.Contains(res.errOut, "context") || strings.Contains(res.errOut, "cut short") {
			t.Errorf("%s: exit %d, stderr %q", name, res.code, res.errOut)
		}
	}
}

func TestLogsPicksTheRepo(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"infra"}, `name a repo as owner/repo, not "infra" - job infra covers acme/infra, acme/web`},
		{[]string{"acme/web"}, "acme/web is in more than one job: pick one with --job (apps, infra)"},
		{[]string{"acme/shop", "--job", "infra"}, `no repo "acme/shop" - the operator has: acme/infra, acme/web`},
		{[]string{"acme/web", "--job", "nope"}, `no job "nope"`},
	} {
		res := run(t, "7.2.0", fixture(t), append([]string{"logs", "--context", "home"}, tc.args...)...)
		if res.code != exitCannot || !strings.Contains(res.errOut, tc.want) {
			t.Errorf("%v: exit %d, stderr %q", tc.args, res.code, res.errOut)
		}
	}
}
