// Package config resolves named repositories and private remote-agent references.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	// DefaultNamespace is the deployment namespace used outside Kubernetes.
	DefaultNamespace = "briquettes"

	configLimit             = 1024 * 1024
	namespaceNameLimit      = 63
	agentNameLimit          = 253
	dnsLabelExpression      = `[a-z0-9]([-a-z0-9]*[a-z0-9])?`
	namespaceNameExpression = `^` + dnsLabelExpression + `$`
	agentNameExpression     = `^` + dnsLabelExpression + `(\.` + dnsLabelExpression + `)*$`
)

var (
	namespaceNamePattern = regexp.MustCompile(namespaceNameExpression)
	agentNamePattern     = regexp.MustCompile(agentNameExpression)
)

// Config contains deployment defaults.
type Config struct {
	SandboxTemplate string `yaml:"sandboxTemplate"`
}

// Load reads and validates one bounded YAML configuration document from r.
// Unknown fields, extra documents, invalid resource names, and unsupported
// repository URLs are rejected. The caller retains ownership of r.
func Load(r io.Reader) (*Config, error) {
	body, err := io.ReadAll(io.LimitReader(r, configLimit+1))
	if err != nil {
		return nil, fmt.Errorf("read configuration: %w", err)
	}
	if len(body) > configLimit {
		return nil, fmt.Errorf("configuration exceeds size limit")
	}
	var cfg Config
	d := yaml.NewDecoder(bytes.NewReader(body))
	d.KnownFields(true)
	if err := d.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decode configuration: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("configuration must contain one document")
	}
	if !validResourceName(cfg.SandboxTemplate) {
		return nil, fmt.Errorf("a valid default sandbox template is required")
	}
	return &cfg, nil
}

// ValidNamespace reports whether the deployment namespace is a Kubernetes DNS label.
func ValidNamespace(namespace string) bool {
	return len(namespace) <= namespaceNameLimit && namespaceNamePattern.MatchString(namespace)
}

func validResourceName(name string) bool {
	return len(name) <= agentNameLimit && agentNamePattern.MatchString(name)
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
