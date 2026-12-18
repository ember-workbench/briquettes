package kagent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/ember-workbench/briquettes/internal/sandboxes/sandboxexec"
)

const toolFileMode = 0644

var errEditSize = errors.New("file exceeds edit size limit")

func toolPath(workspace, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if requested == "" || strings.ContainsRune(requested, 0) {
		return "", fmt.Errorf("invalid file path")
	}
	if path.IsAbs(requested) {
		return path.Clean(requested), nil
	}
	return path.Join(workspace, requested), nil
}

func (c *Tools) readToolFile(ctx context.Context, id, workspace string, r sandboxexec.ReadRequest) (string, error) {
	p, err := toolPath(workspace, r.FilePath)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(sandboxexec.DefaultTimeoutSeconds)*time.Second)
	defer cancel()
	reader, writer := io.Pipe()
	done := make(chan struct{})
	go func() { defer close(done); _ = writer.CloseWithError(c.api.ReadFile(ctx, id, p, writer)) }()
	result, err := sandboxexec.FormatRead(ctx, reader, r)
	cancel()
	_ = reader.Close()
	<-done
	return result, err
}
func (c *Tools) writeToolFile(ctx context.Context, id, workspace string, r sandboxexec.WriteRequest) (string, error) {
	p, err := toolPath(workspace, r.FilePath)
	if err != nil {
		return "", err
	}
	_, err = c.api.WriteFile(ctx, id, p, toolFileMode, strings.NewReader(r.Content))
	if err != nil {
		return "", err
	}
	return "Successfully wrote file: " + p, nil
}

func (c *Tools) editToolFile(ctx context.Context, id, workspace string, r sandboxexec.EditRequest) (string, error) {
	p, err := toolPath(workspace, r.FilePath)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(sandboxexec.DefaultTimeoutSeconds)*time.Second)
	defer cancel()
	var content editBuffer
	if err := c.api.ReadFile(ctx, id, p, &content); err != nil {
		return "", err
	}
	next, err := sandboxexec.ApplyEdit(content.String(), r)
	if err != nil {
		return "Error: " + err.Error(), nil
	}
	_, err = c.api.WriteFile(ctx, id, p, toolFileMode, strings.NewReader(next))
	if err != nil {
		return "", err
	}
	return "Successfully edited file: " + p, nil
}

type editBuffer struct{ bytes.Buffer }

func (b *editBuffer) Write(data []byte) (int, error) {
	if len(data) > sandboxexec.MaxEditFileBytes-b.Len() {
		return 0, errEditSize
	}
	return b.Buffer.Write(data)
}
