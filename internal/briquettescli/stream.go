package briquettescli

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"

	wire "github.com/ember-workbench/briquettes/pkg/factoryapi"
)

const eventStreamMediaType = "text/event-stream"

func (client *executionClient) stream(ctx context.Context, id string, params *wire.StreamExecutionEventsParams, out io.Writer) error {
	return client.streamWith(ctx, id, params, func(body io.Reader) error { _, err := io.Copy(out, body); return err })
}
func (client *executionClient) streamOutput(ctx context.Context, id string, params *wire.StreamExecutionEventsParams, out io.Writer, asJSON bool) error {
	return client.streamWith(ctx, id, params, func(body io.Reader) error {
		cursor, err := consumeSSE(body, out, asJSON)
		if err != nil {
			return err
		}
		if cursor != "" {
			return fmt.Errorf("execution stream disconnected; resume with --cursor %s: %w", safeText(cursor), io.ErrUnexpectedEOF)
		}
		return io.ErrUnexpectedEOF
	})
}
func (client *executionClient) streamWith(ctx context.Context, id string, params *wire.StreamExecutionEventsParams, consume func(io.Reader) error) error {
	// An SSE connection has no overall deadline. Caller cancellation owns its
	// lifetime; the normal client keeps its finite timeout for ordinary requests.
	streamingHTTP := *client.http
	streamingHTTP.Timeout = 0
	streamingClient, err := wire.NewClient(client.baseURL, wire.WithHTTPClient(&streamingHTTP))
	if err != nil {
		return err
	}
	response, err := streamingClient.StreamExecutionEvents(ctx, id, params)
	if err != nil {
		return fmt.Errorf("open execution stream: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if err := checkRESTResponse(response, http.StatusOK); err != nil {
		return err
	}
	contentType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if err != nil || contentType != eventStreamMediaType {
		return fmt.Errorf("expected %s response, received %q", eventStreamMediaType, response.Header.Get("Content-Type"))
	}
	if err := consume(response.Body); err != nil {
		return fmt.Errorf("read execution stream: %w", err)
	}
	return fmt.Errorf("execution stream disconnected; resume with --cursor using the last agent-output id: %w", io.ErrUnexpectedEOF)
}
