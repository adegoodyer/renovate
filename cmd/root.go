// Package cmd is the command line.
package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/config"
	"github.com/adegoodyer/renovate/internal/kube"
	"github.com/adegoodyer/renovate/internal/operator"
)

const (
	exitOK          = 0
	exitRunFailed   = 1 // a followed run failed or was cancelled, or a discovery failed
	exitCannot      = 2
	exitInterrupted = 130
)

// exitError carries an exit code other than exitCannot. err may be nil, when
// the command has already said what happened.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit %d", e.code)
	}
	return e.err.Error()
}

// callTimeout is how long connecting may take, and then each call that isn't
// a log stream.
const callTimeout = 30 * time.Second

// app is one invocation: its output, global flags, and how it reaches the
// operator and the time, which tests replace.
type app struct {
	out, errOut io.Writer
	now         func() time.Time
	open        func(context.Context, kube.Target) (*tunnel, error)
	// poll is how often a command waiting for a run looks at its state, and
	// quiet how long a running log must pause to count as caught up.
	poll, quiet time.Duration

	configPath, kubeContext, namespace string
	json, noColor                      bool

	// watching is what the command is waiting for, e.g. "the run", when Ctrl-C
	// doesn't stop it.
	watching string
}

// tunnel is what a command needs of an open connection.
type tunnel struct {
	url     string
	close   func()
	problem func() string
}

func openKube(ctx context.Context, t kube.Target) (*tunnel, error) {
	k, err := kube.Open(ctx, t)
	if err != nil {
		return nil, err
	}
	return &tunnel{url: k.URL, close: k.Close, problem: k.Problem}, nil
}

// Execute runs the command line and returns its exit code.
func Execute(version, commit, date string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	a := newApp(os.Stdout, os.Stderr)
	return a.run(ctx, versionLine(version, commit, date), os.Args[1:])
}

func newApp(out, errOut io.Writer) *app {
	return &app{out: out, errOut: errOut, now: time.Now, open: openKube, poll: 2 * time.Second, quiet: time.Second}
}

func (a *app) run(ctx context.Context, version string, args []string) int {
	root := a.rootCmd(version)
	root.SetArgs(args)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return exitOK
	}
	if ctx.Err() != nil {
		if a.watching != "" {
			a.note("stopped watching: " + a.watching + " carries on")
		}
		return exitInterrupted
	}
	code := exitCannot
	var ee *exitError
	if errors.As(err, &ee) {
		code = ee.code
		if ee.err == nil {
			return code
		}
	}
	a.note(strings.TrimSpace(err.Error()))
	return code
}

func (a *app) rootCmd(version string) *cobra.Command {
	root := &cobra.Command{
		Use:   "renovate",
		Short: "See what the renovate-operator in your cluster is doing, and run it",
		Long: `renovate talks to the renovate-operator in a Kubernetes cluster, through a
port-forward with your kubeconfig.

It never uses the kubeconfig's current context: name one with --context, or in
the config file.`,
		Version:       version,
		Args:          cobra.NoArgs,
		RunE:          func(c *cobra.Command, _ []string) error { return c.Help() },
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetOut(a.out)
	root.SetErr(a.errOut)
	root.SetVersionTemplate("{{.Version}}\n")
	pf := root.PersistentFlags()
	pf.StringVarP(&a.configPath, "config", "c", "", "config file (default $XDG_CONFIG_HOME/renovate/config.yaml)")
	pf.StringVar(&a.kubeContext, "context", "", "kube context of the cluster")
	pf.StringVarP(&a.namespace, "namespace", "n", "", "the operator's namespace (default "+config.DefaultNamespace+")")
	pf.BoolVar(&a.noColor, "no-color", false, "no colour (also NO_COLOR)")
	root.AddCommand(a.statusCmd(), a.logsCmd(), a.runCmd(), a.discoverCmd(), a.cancelCmd(),
		a.suspendCmd(), a.resumeCmd())
	completeFlag(root, "context", completeContexts)
	completeFlag(root, "namespace", cobra.NoFileCompletions)
	return root
}

// target merges the flags over the config file.
func (a *app) target() (kube.Target, error) {
	c, err := config.Load(a.configPath)
	if err != nil {
		return kube.Target{}, err
	}
	if a.kubeContext != "" {
		c.Context = a.kubeContext
	}
	if c.Context == "" {
		path := a.configPath
		if path == "" {
			path = config.Path()
		}
		return kube.Target{}, fmt.Errorf("which cluster? Use --context <name>, or put this in %s:\n\n  context: <name>\n\n(kubectl config get-contexts lists them)", path)
	}
	namespace, service := c.For(c.Context)
	if a.namespace != "" {
		namespace = a.namespace
	}
	return kube.Target{Context: c.Context, Namespace: namespace, Service: service}, nil
}

// note tells the user something on stderr, where it can't get into piped
// output.
func (a *app) note(text string) { _, _ = fmt.Fprintln(a.errOut, "renovate: "+text) }

// session is an open connection to the operator.
type session struct {
	client  *operator.Client
	version string
	tunnel  *tunnel
	end     context.CancelFunc
}

func (s *session) close() {
	s.end()
	s.tunnel.close()
}

// connect opens the tunnel and checks the operator's version. The session
// lasts until it is closed or ctx ends; only opening it is timed.
func (a *app) connect(ctx context.Context) (*session, error) {
	target, err := a.target()
	if err != nil {
		return nil, err
	}
	ctx, end := context.WithCancelCause(ctx)
	timer := time.AfterFunc(callTimeout, func() {
		end(fmt.Errorf("no answer from %s in %s", target.Context, callTimeout))
	})
	defer timer.Stop()
	fail := func(err error) (*session, error) {
		if ctx.Err() != nil {
			err = context.Cause(ctx)
		}
		end(nil)
		return nil, err
	}
	t, err := a.open(ctx, target)
	if err != nil {
		return fail(err)
	}
	s := &session{client: operator.New(t.url), tunnel: t, end: func() { end(nil) }}
	if s.version, err = s.client.Version(ctx); err != nil {
		err = s.explain(err)
		t.close()
		return fail(err)
	}
	if !operator.Supported(s.version) {
		a.note(fmt.Sprintf("warning: the operator is %s, and this CLI is written for %s.x", s.version, operator.SupportedMajor))
	}
	return s, nil
}

func (s *session) jobs(ctx context.Context) ([]operator.Job, error) {
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	jobs, err := s.client.Jobs(ctx)
	return jobs, s.explain(err)
}

// explain adds what the port-forward reported to a failed request.
func (s *session) explain(err error) error {
	if err == nil {
		return nil
	}
	if p := s.tunnel.problem(); p != "" {
		return fmt.Errorf("%w (port-forward: %s)", err, p)
	}
	return err
}

// versionLine is what --version prints. `go install` builds carry module and
// VCS info instead of ldflags.
func versionLine(version, commit, date string) string {
	if version == "dev" {
		if bi, ok := debug.ReadBuildInfo(); ok {
			if v := bi.Main.Version; v != "" && v != "(devel)" {
				version = v
			}
		}
	}
	if commit == "none" {
		return "renovate " + version
	}
	return fmt.Sprintf("renovate %s (commit %.7s, built %s)", version, commit, date)
}
