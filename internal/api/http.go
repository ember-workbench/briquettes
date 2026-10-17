// Package api exposes the same job service over HTTP and A2A.
// It owns request/response translation, not workflow execution or persistence.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"example.com/software-factory/internal/artifact"
	"example.com/software-factory/internal/contracts"
	"github.com/a2aproject/a2a-go/a2asrv"
)

// Jobs is the application boundary used by both transports. The implementation
// is backed by Temporal; the handlers don't need a Temporal client or SDK types.
type Jobs interface {
	Submit(context.Context, contracts.Job) (contracts.Submission, error)
	Status(context.Context, string) (contracts.JobStatus, error)
	Cancel(context.Context, string) error
	Health(context.Context) error
}

type Config struct {
	PublicURL string
	DataDir   string
	Artifacts *artifact.Store
}

type server struct {
	jobs   Jobs
	config Config
}

// NewHandler returns a standard http.Handler, so it can be hosted directly or
// mounted in another HTTP framework. A2A parsing and JSON-RPC errors are handled
// by the official SDK; our adapter only translates factory jobs and task states.
func NewHandler(jobs Jobs, config Config) http.Handler {
	server := &server{jobs: jobs, config: config}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", server.health)
	mux.HandleFunc("POST /jobs", server.submit)
	mux.HandleFunc("GET /jobs/{id}", server.status)
	mux.HandleFunc("POST /jobs/{id}/cancel", server.cancel)
	mux.HandleFunc("GET /jobs/{id}/artifacts/{file}", server.artifact)
	mux.Handle(a2asrv.WellKnownAgentCardPath, a2asrv.NewStaticAgentCardHandler(agentCard(config.PublicURL)))
	mux.Handle("POST /a2a", a2asrv.NewJSONRPCHandler(&a2aHandler{jobs: jobs}))
	mux.HandleFunc("GET /{$}", server.index)
	return mux
}

func (server *server) submit(w http.ResponseWriter, r *http.Request) {
	var job contracts.Job
	if err := decodeJSON(w, r, &job); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	submission, err := server.jobs.Submit(r.Context(), job)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, submission)
}

func (server *server) status(w http.ResponseWriter, r *http.Request) {
	status, err := server.jobs.Status(r.Context(), r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (server *server) cancel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := server.jobs.Cancel(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	response := struct {
		JobID           string `json:"job_id"`
		CancelRequested bool   `json:"cancel_requested"`
	}{JobID: id, CancelRequested: true}
	writeJSON(w, http.StatusAccepted, response)
}

func (server *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	response := struct {
		OK bool `json:"ok"`
	}{OK: server.jobs.Health(ctx) == nil}
	code := http.StatusOK
	if !response.OK {
		code = http.StatusServiceUnavailable
	}
	writeJSON(w, code, response)
}

var patchFilename = regexp.MustCompile(`^round-[1-5]\.patch$`)

func (server *server) artifact(w http.ResponseWriter, r *http.Request) {
	id, name := r.PathValue("id"), r.PathValue("file")
	if contracts.ValidJobID(id) && server.config.Artifacts != nil && len(name) == 64 {
		ref, err := server.config.Artifacts.Reference(id, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		reader, err := server.config.Artifacts.Open(r.Context(), id, ref)
		if err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Errorf("artifact unavailable"))
			return
		}
		defer reader.Close()
		w.Header().Set("Content-Type", ref.MediaType)
		w.Header().Set("Content-Disposition", "attachment; filename="+name)
		_, _ = io.Copy(w, reader)
		return
	}
	if !contracts.ValidJobID(id) || !patchFilename.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	path := filepath.Join(server.config.DataDir, id, strings.TrimSuffix(name, ".patch"), "candidate.patch")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	http.ServeFile(w, r, path)
}

func (server *server) index(w http.ResponseWriter, r *http.Request) {
	response := struct {
		Service    string `json:"service"`
		Submit     string `json:"submit"`
		A2A        string `json:"a2a"`
		TemporalUI string `json:"temporal_ui"`
	}{
		Service:    "software-factory",
		Submit:     "POST /jobs",
		A2A:        "POST /a2a",
		TemporalUI: "http://localhost:8233",
	}
	writeJSON(w, http.StatusOK, response)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected one JSON value")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("write HTTP response", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, struct {
		Error string `json:"error"`
	}{Error: err.Error()})
}

func writeServiceError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, contracts.ErrInvalidJob):
		status = http.StatusBadRequest
	case errors.Is(err, contracts.ErrJobNotFound):
		status = http.StatusNotFound
	}
	slog.Error("factory request failed", "error", err)
	writeError(w, status, err)
}
