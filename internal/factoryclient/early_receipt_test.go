package factoryclient

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type endlessUpload struct{}

func (endlessUpload) Read(p []byte) (int, error) { clear(p); return len(p), nil }
func TestEarlyUploadReceiptRejectsIncompleteBody(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).EnableFullDuplex()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, "{}")
		_ = http.NewResponseController(w).Flush()
	}))
	defer server.Close()
	client, err := New(server.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if _, err := client.Put(context.Background(), "job", "application/json", io.LimitReader(endlessUpload{}, 64<<20)); err == nil {
			t.Fatal("expected invalid receipt")
		}
	}
}
