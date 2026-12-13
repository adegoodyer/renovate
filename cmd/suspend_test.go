package cmd

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

const suspendJobs = `[
	{"name":"apps","namespace":"ops","suspendFromUI":true,"projects":[{"name":"acme/web","status":"running"},{"name":"acme/api","status":"scheduled"}]},
	{"name":"infra","namespace":"ops","suspendFromUI":true,"projects":[{"name":"acme/infra","status":"scheduled"}]},
	{"name":"docs","namespace":"ops","suspendFromUI":true,"projects":[]}]`

func TestSuspendAndResume(t *testing.T) {
	for _, tc := range []struct {
		name, args, answer string
		code               int
		sent, out, errOut  string
	}{
		{"one", "suspend apps", `{"message":"ok","changed":["ops/apps"],"unchanged":[]}`, 0,
			`{"renovateJobs":[{"name":"apps","namespace":"ops"}],"suspend":true}`, "suspended apps - 1 run still going, and will finish\n", ""},
		{"named twice", "suspend docs docs", `{"message":"ok","changed":["ops/docs"],"unchanged":[]}`, 0,
			`{"renovateJobs":[{"name":"docs","namespace":"ops"},{"name":"docs","namespace":"ops"}],"suspend":true}`, "suspended docs\n", ""},
		{"all", "suspend --all", `{"message":"ok","changed":["ops/apps","ops/infra"],"unchanged":["ops/docs"]}`, 0,
			`{"renovateJobs":[{"name":"apps","namespace":"ops"},{"name":"infra","namespace":"ops"},{"name":"docs","namespace":"ops"}],"suspend":true}`,
			"suspended apps - 1 run still going, and will finish\nsuspended infra - 1 queued run will wait\ndocs was already suspended\n", ""},
		{"resume", "resume infra docs", `{"message":"ok","changed":["ops/infra"],"unchanged":["ops/docs"]}`, 0,
			`{"renovateJobs":[{"name":"infra","namespace":"ops"},{"name":"docs","namespace":"ops"}],"suspend":false}`,
			"resumed infra - 1 queued run can start now\ndocs wasn't suspended\n", ""},
		{"one fails", "resume infra docs", "", 2, `"suspend":false`, "", "1 of 2 RenovateJobs resumed, 1 failed"},
		{"unexpected answer", "suspend apps", `{"message":"ok"}`, 2, `"suspend":true`, "", "isn't what this CLI expects"},
		{"no jobs named", "suspend", "", 2, "", "", "name one or more jobs, or use --all"},
		{"jobs and --all", "resume apps --all", "", 2, "", "", "name one or more jobs, or use --all"},
		{"one is unknown", "suspend apps nope", "", 2, "", "", `no job "nope"`},
		{"a repo", "suspend acme/web", "", 2, "", "", "acme/web is in job apps"},
	} {
		sent := ""
		res := runAgainst(t, context.Background(), func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost:
				body, _ := io.ReadAll(r.Body)
				sent += string(body)
				if tc.answer == "" {
					w.WriteHeader(http.StatusInternalServerError)
					_, _ = w.Write([]byte(`{"message":"1 of 2 RenovateJobs resumed, 1 failed","changed":["ops/infra"],"failed":["ops/docs"]}`))
					return
				}
				_, _ = w.Write([]byte(tc.answer))
			case r.URL.Path == "/api/v1/renovatejobs":
				_, _ = w.Write([]byte(suspendJobs))
			default:
				_, _ = w.Write([]byte(`{"version":"7.2.0"}`))
			}
		}, append(strings.Fields(tc.args), "--context", "home")...)
		if res.code != tc.code || res.out != tc.out || !strings.Contains(res.errOut, tc.errOut) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, res.code, res.out, res.errOut)
		}
		if !strings.Contains(sent, tc.sent) || tc.sent == "" && sent != "" {
			t.Errorf("%s: sent %q, want %q", tc.name, sent, tc.sent)
		}
	}
}

func TestSuspendNeedsTheOperatorToAllowIt(t *testing.T) {
	res := run(t, "7.2.0", strings.ReplaceAll(suspendJobs, `"suspendFromUI":true,`, ""), "suspend", "apps", "--context", "home")
	if res.code != exitCannot || !strings.Contains(res.errOut, "authorization.suspendFromUI") {
		t.Errorf("exit %d, stderr %q", res.code, res.errOut)
	}
}
