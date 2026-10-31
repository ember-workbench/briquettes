// Package rsync transfers directory trees over SSH with pinned host verification.
package rsync

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/pkg/process"
)

const (
	defaultSSHPort    = "22"
	sshConnectTimeout = 10 * time.Second
	diagnosticLimit   = 16 << 10
)

// Client invokes rsync using dedicated SSH credentials and pinned host keys.
type Client struct {
	User       string `json:"user"`
	KeyFile    string `json:"key_file"`
	KnownHosts string `json:"known_hosts"`
	Port       string `json:"port"`
}

func (r Client) Sync(ctx context.Context, endpoint, source, destination string, upload bool, excludes ...string) error {
	if r.User == "" || endpoint == "" || strings.ContainsAny(endpoint, " \t\r\n/@:") || strings.HasPrefix(endpoint, "-") {
		return fmt.Errorf("rsync requires a user and a plain SSH host name")
	}
	port := r.Port
	if port == "" {
		port = defaultSSHPort
	}
	ssh := []string{"ssh", "-i", r.KeyFile, "-p", port, "-o", "UserKnownHostsFile=" + r.KnownHosts, "-o", "StrictHostKeyChecking=yes", "-o", "BatchMode=yes", "-o", fmt.Sprintf("ConnectTimeout=%d", int(sshConnectTimeout/time.Second))}
	// rsync parses -e itself. Quote every fixed argument; never interpolate a shell command.
	for i := range ssh {
		ssh[i] = "'" + strings.ReplaceAll(ssh[i], "'", "'\\''") + "'"
	}
	args := []string{"-a", "--no-devices", "--no-specials", "--delete", "--mkpath", "-e", strings.Join(ssh, " ")}
	for _, exclude := range excludes {
		args = append(args, "--exclude="+exclude)
	}
	remote := r.User + "@" + endpoint + ":"
	if upload {
		destination = remote + destination
	} else {
		source = remote + source
	}
	args = append(args, "--", source, destination)
	command := exec.CommandContext(ctx, "rsync", args...)
	var output diagnosticBuffer
	command.Stdout = io.Discard
	command.Stderr = &output
	if err := process.Run(ctx, command); err != nil {
		return fmt.Errorf("rsync transfer: %w: %s", err, output.String())
	}
	return nil
}

type diagnosticBuffer struct{ bytes.Buffer }

func (b *diagnosticBuffer) Write(data []byte) (int, error) {
	length := len(data)
	if remaining := diagnosticLimit - b.Len(); remaining > 0 {
		_, _ = b.Buffer.Write(data[:min(remaining, length)])
	}
	return length, nil
}
