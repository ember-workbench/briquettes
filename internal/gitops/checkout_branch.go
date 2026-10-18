package gitops

import (
	"net/url"
	"strings"
)

func validateRepository(repository string) error {
	u, err := url.Parse(repository)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(strings.Split(strings.Trim(u.Path, "/"), "/")) != 2 {
		return invalid("expected canonical GitHub repository")
	}
	return nil
}
