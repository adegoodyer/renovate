package operator

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	apiSuffix             = regexp.MustCompile(`/api/v\d+/?$`)
	bitbucketServerSuffix = regexp.MustCompile(`/rest/api/(latest|\d+(\.\d+)*)/?$`)
)

// PRURL links to a pull request by the rules the operator's own UI uses, or
// is empty when the platform isn't known.
func (j Job) PRURL(repo string, number int) string {
	if number == 0 {
		return ""
	}
	trim := func(suffix *regexp.Regexp) string {
		return strings.TrimRight(suffix.ReplaceAllString(j.PlatformEndpoint, ""), "/")
	}
	base, format := "", ""
	switch j.Platform {
	case "", "github":
		base, format = "https://github.com", "%s/%s/pull/%d"
		if j.PlatformEndpoint != "" && !strings.Contains(j.PlatformEndpoint, "api.github.com") {
			base = trim(apiSuffix)
		}
	case "gitlab":
		base, format = "https://gitlab.com", "%s/%s/-/merge_requests/%d"
		if j.PlatformEndpoint != "" {
			base = trim(apiSuffix)
		}
	case "bitbucket":
		base, format = "https://bitbucket.org", "%s/%s/pull-requests/%d"
	case "gitea", "forgejo":
		base, format = trim(apiSuffix), "%s/%s/pulls/%d"
	case "bitbucket-server":
		project, slug, ok := strings.Cut(repo, "/")
		if !ok {
			return ""
		}
		kind := "projects"
		if user, personal := strings.CutPrefix(project, "~"); personal {
			kind, project = "users", user
		}
		base, format = trim(bitbucketServerSuffix), "%s/%s/pull-requests/%d"
		repo = kind + "/" + project + "/repos/" + slug
	}
	if base == "" {
		return ""
	}
	return fmt.Sprintf(format, base, repo, number)
}
