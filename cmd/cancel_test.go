package cmd

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestCancel(t *testing.T) {
	running := one("running", start, "")
	for _, tc := range []struct {
		name        string
		looks       [][]fakeRepo
		code        int
		out, errOut string
	}{
		{"cancels, after the cache catches up", [][]fakeRepo{running, running, one("cancelled", finish, "")}, 0, "cancelled acme/web\n", ""},
		{"another was queued", [][]fakeRepo{running, one("scheduled", finish, "")}, 0, "cancelled acme/web - another run has been queued since\n", ""},
		{"ended first", [][]fakeRepo{running, one("completed", finish, "")}, 2, "", "too late: the run of acme/web had just completed"},
		{"never shows", [][]fakeRepo{running}, 2, "", "still shows as running"},
	} {
		s := &runServer{looks: tc.looks}
		res := runAgainst(t, context.Background(), s.handle, "cancel", "acme/web", "--context", "home")
		if res.code != tc.code || res.out != tc.out || !strings.Contains(res.errOut, tc.errOut) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, res.code, res.out, res.errOut)
		}
		if want := []string{`/api/v1/renovate/cancel {"namespace":"ops","project":"acme/web","renovateJob":"apps"}`}; !slices.Equal(s.posts, want) {
			t.Errorf("%s: sent %q", tc.name, s.posts)
		}
	}
}

// For a repo that isn't running, the operator would delete the last run's log.
func TestCancelSendsNothingUnlessRunning(t *testing.T) {
	for status, want := range map[string]string{
		"scheduled": "is queued, not running", "completed": "isn't running", "failed": "isn't running", "cancelled": "isn't running",
	} {
		s := &runServer{looks: [][]fakeRepo{one(status, before, "")}}
		res := runAgainst(t, context.Background(), s.handle, "cancel", "acme/web", "--context", "home")
		if res.code != exitCannot || !strings.Contains(res.errOut, want) || len(s.posts) != 0 {
			t.Errorf("%s: exit %d, stderr %q, sent %q", status, res.code, res.errOut, s.posts)
		}
	}
}
