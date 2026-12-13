package runlog

import (
	"strings"
	"testing"
	"time"

	"github.com/adegoodyer/renovate/internal/term"
)

func TestFormat(t *testing.T) {
	old := time.Local
	time.Local = time.FixedZone("plus one", 3600)
	defer func() { time.Local = old }()
	plain := term.Style{}
	for _, tc := range []struct{ name, line, want string }{
		{"fields in order, the usual ones left out",
			`{"name":"renovate","hostname":"pod","pid":21,"level":30,"logContext":"x","repository":"a/b","branch":"renovate/go-1.x","commitSha":"6176aafbb2079ee17dced","msg":"Branch updated","time":"2026-12-13T06:30:40.861Z","v":0}`,
			"07:30:40  Branch updated  branch=renovate/go-1.x commitSha=6176aaf"},
		{"quotes, numbers and empty values",
			`{"level":30,"pr":33,"prTitle":"update x to v1","labels":[],"hostType":null,"msg":"PR created","time":"2026-12-13T06:31:11Z"}`,
			`07:31:11  PR created  pr=33 prTitle="update x to v1"`},
		{"nested values only on problems", `{"level":30,"report":{"a":1},"msg":"Printing report"}`, "Printing report"},
		{"warning", `{"level":40,"warnings":["no x"],"msg":"Package lookup failures"}`, `WARN Package lookup failures  warnings=["no x"]`},
		{"error", `{"level":50,"err":{"message":"it broke","stack":"..."},"msg":"Failed"}`, `ERROR Failed  err="it broke"`},
		{"escape codes", `{"level":30,"prTitle":"\u001b[2Jhi","msg":"a\u001b[31mb"}`, "a [31mb  prTitle=[2Jhi"},
		{"not JSON", `panic: oh no`, "panic: oh no"},
		{"not an object", `[1]`, "[1]"},
	} {
		got := Parse([]byte(tc.line)).Format(plain)
		if got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestLongNestedValueIsShortened(t *testing.T) {
	got := Parse([]byte(`{"level":40,"msg":"m","w":["` + strings.Repeat("x", 5000) + `"]}`)).Format(term.Style{})
	if len(got) > maxNested+20 || !strings.HasSuffix(got, "…") {
		t.Errorf("%d bytes", len(got))
	}
}

func TestFinished(t *testing.T) {
	if !Parse([]byte(`{"msg":"Repository finished"}`)).Finished() || Parse([]byte(`{"msg":"Repository started"}`)).Finished() {
		t.Error("wrong line counted as the end")
	}
}

func TestWouldDo(t *testing.T) {
	for line, want := range map[string]string{
		`{"msg":"DRY-RUN: Would create PR","prTitle":"Update x","branch":"renovate/x"}`:                                                         "create PR (Update x)",
		`{"msg":"DRY-RUN: Would commit files to branch renovate/go-1.x. See debug logs for raw commit information","branch":"renovate/go-1.x"}`: "commit files to branch renovate/go-1.x",
		`{"msg":"DRY-RUN: Would ensure edited/blocked PR comment in PR #34","branch":"renovate/goreleaser-2.x"}`:                                "ensure edited/blocked PR comment in PR #34 (renovate/goreleaser-2.x)",
		`{"msg":"DRY-RUN: Would close Dependency Dashboard","title":"Dependency Dashboard"}`:                                                    "close Dependency Dashboard",
		`{"msg":"DRY-RUN: Would save repository cache."}`:                                                                                       "",
		`{"msg":"PR created","prTitle":"Update x"}`:                                                                                             "",
	} {
		if got := Parse([]byte(line)).WouldDo(); got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}

func TestBaseBranches(t *testing.T) {
	for line, want := range map[string]string{
		`{"msg":"x","baseBranch":"main"}`:                     "main",
		`{"msg":"baseBranches","baseBranches":["main","v1"]}`: "main v1",
		`{"msg":"config","baseBranches":["main"]}`:            "",
	} {
		if got := strings.Join(Parse([]byte(line)).BaseBranches(), " "); got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}
