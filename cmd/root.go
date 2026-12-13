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

// Exit codes. 1 is a followed run that failed or was cancelled.
const (
	exitOK     = 0
	exitCannot = 2
)

// connectTimeout covers the port-forward and the calls status makes.
const connectTimeout = 30 * time.Second

// app is one invocation: its output, global flags, and how it reaches the
// operator and the time, which tests replace.
type app struct {
	out, errOut io.Writer
	now         func() time.Time
	open        func(context.Context, kube.Target) (*tunnel, error)

	configPath, kubeContext, namespace string
	json, noColor                      bool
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
	a := &app{out: os.Stdout, errOut: os.Stderr, now: time.Now, open: openKube}
	return a.run(ctx, versionLine(version, commit, date), os.Args[1:])
}

func (a *app) run(ctx context.Context, version string, args []string) int {
	root := a.rootCmd(version)
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintln(a.errOut, "renovate: "+strings.TrimSpace(err.Error()))
		return exitCannot
	}
	return exitOK
}

func (a *app) rootCmd(version string) *cobra.Command {
	root := &cobra.Command{
		Use:   "renovate",
		Short: "See what the renovate-operator in your cluster is doing",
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
	root.AddCommand(a.statusCmd())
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
	if a.namespace != "" {
		c.Namespace = a.namespace
	}
	if c.Context == "" {
		path := a.configPath
		if path == "" {
			path = config.Path()
		}
		return kube.Target{}, fmt.Errorf("which cluster? Use --context <name>, or put this in %s:\n\n  context: <name>\n\n(kubectl config get-contexts lists them)", path)
	}
	return kube.Target{Context: c.Context, Namespace: c.Namespace, Service: c.Service}, nil
}

// connect opens the tunnel and checks the operator's version. The caller
// closes the tunnel.
func (a *app) connect(ctx context.Context) (*operator.Client, *tunnel, string, error) {
	target, err := a.target()
	if err != nil {
		return nil, nil, "", err
	}
	t, err := a.open(ctx, target)
	if err != nil {
		return nil, nil, "", timeoutError(ctx, target.Context, err)
	}
	client := operator.New(t.url)
	version, err := client.Version(ctx)
	if err != nil {
		err = timeoutError(ctx, target.Context, t.explain(err))
		t.close()
		return nil, nil, "", err
	}
	if !operator.Supported(version) {
		_, _ = fmt.Fprintf(a.errOut, "renovate: warning: the operator is %s, and this CLI is written for %s.x\n", version, operator.SupportedMajor)
	}
	return client, t, version, nil
}

// explain adds what the port-forward reported to a failed request.
func (t *tunnel) explain(err error) error {
	if p := t.problem(); p != "" {
		return fmt.Errorf("%w (port-forward: %s)", err, p)
	}
	return err
}

func timeoutError(ctx context.Context, name string, err error) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("no answer from %s in %s: %w", name, connectTimeout, err)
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
