package cmd

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/adegoodyer/renovate/internal/kube"
)

func completeFlag(c *cobra.Command, flag string, fn cobra.CompletionFunc) {
	if err := c.RegisterFlagCompletionFunc(flag, fn); err != nil {
		panic("completion for --" + flag + ": " + err.Error())
	}
}

// completeContexts suggests the kubeconfig's contexts. An error just means no
// suggestions.
func completeContexts(_ *cobra.Command, _ []string, typed string) ([]string, cobra.ShellCompDirective) {
	names, err := kube.Contexts()
	if err != nil {
		return nil, cobra.ShellCompDirectiveError
	}
	var out []string
	for _, n := range names {
		if strings.HasPrefix(n, typed) {
			out = append(out, n)
		}
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}
