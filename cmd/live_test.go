package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestLive checks status against a real operator: `task test:live
// CONTEXT=<name>`. It only reads, and is skipped everywhere else.
func TestLive(t *testing.T) {
	name := os.Getenv("RENOVATE_LIVE_CONTEXT")
	if name == "" {
		t.Skip("RENOVATE_LIVE_CONTEXT is not set")
	}
	var out, errOut bytes.Buffer
	a := &app{out: &out, errOut: &errOut, now: time.Now, open: openKube}
	if code := a.run(context.Background(), "live", []string{"status", "--json", "--context", name}); code != exitOK {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if errOut.Len() > 0 {
		t.Errorf("stderr: %s", errOut.String())
	}
	var rep report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Jobs) == 0 {
		t.Error("the operator has no jobs")
	}
	for _, j := range rep.Jobs {
		if !j.Suspended && !j.MissedRunsChecked {
			t.Errorf("job %s: schedule %q reads differently here than in the operator", j.Name, j.Schedule)
		}
		for _, r := range j.Repos {
			if r.Since == nil {
				t.Errorf("repo %s has no last change", r.Name)
			}
		}
	}
}
