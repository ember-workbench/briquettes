package briquettescli

import (
	"fmt"
	"io"
	"net/http"
)

// boundedTransport protects SDK decoders that buffer entire JSON-RPC responses.
// SSE uses the ordinary transport, since its body is intentionally unbounded
// in duration and copied incrementally rather than loaded into memory.
type boundedTransport struct {
	base  http.RoundTripper
	limit int64
}

func (t boundedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(request)
	if err != nil {
		return nil, err
	}
	if response.ContentLength > t.limit {
		_ = response.Body.Close()
		return nil, fmt.Errorf("API response exceeds %d bytes", t.limit)
	}
	response.Body = &boundedBody{body: response.Body, remaining: t.limit, limit: t.limit}
	return response, nil
}

type boundedBody struct {
	body             io.ReadCloser
	remaining, limit int64
}

func (b *boundedBody) Read(p []byte) (int, error) {
	if int64(len(p)) > b.remaining+1 {
		p = p[:b.remaining+1]
	}
	n, err := b.body.Read(p)
	if int64(n) > b.remaining {
		return 0, fmt.Errorf("API response exceeds %d bytes", b.limit)
	}
	b.remaining -= int64(n)
	return n, err
}
func (b *boundedBody) Close() error { return b.body.Close() }
