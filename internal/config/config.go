// Package config validates deployment settings and remote Agent references.
package config

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

const (
	// DefaultNamespace is the deployment namespace used outside Kubernetes.
	DefaultNamespace = "briquettes"

	namespaceNameLimit      = 63
	dnsLabelExpression      = `[a-z0-9]([-a-z0-9]*[a-z0-9])?`
	namespaceNameExpression = `^` + dnsLabelExpression + `$`
)

var namespaceNamePattern = regexp.MustCompile(namespaceNameExpression)

// ValidNamespace reports whether the deployment namespace is a Kubernetes DNS label.
func ValidNamespace(namespace string) bool {
	return len(namespace) <= namespaceNameLimit && namespaceNamePattern.MatchString(namespace)
}

const (
	httpsScheme      = "https"
	defaultHTTPSPort = 443
)

// HTTPSOrigin returns a canonical HTTPS origin with a lowercase host and no default port.
// It accepts an optional root path and rejects paths, credentials, queries and fragments.
func HTTPSOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != httpsScheme || u.Hostname() == "" || u.User != nil ||
		u.ForceQuery || u.RawQuery != "" || strings.Contains(raw, "#") || (u.Path != "" && u.Path != "/") {
		return "", errors.New("expected an HTTPS origin")
	}
	host := strings.ToLower(u.Hostname())
	if strings.Contains(host, ":") {
		address, err := netip.ParseAddr(host)
		if err != nil || !address.Is6() || address.Zone() != "" {
			return "", errors.New("invalid IPv6 host")
		}
		host = address.String()
	}
	port := uint64(defaultHTTPSPort)
	if value := u.Port(); value != "" {
		port, err = strconv.ParseUint(value, 10, 16)
		if err != nil || port == 0 {
			return "", errors.New("invalid HTTPS origin port")
		}
	}
	if port != defaultHTTPSPort {
		host = net.JoinHostPort(host, strconv.FormatUint(port, 10))
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return httpsScheme + "://" + host, nil
}
