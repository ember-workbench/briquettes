// Package contracts defines the factory's inputs, outputs, and validation rules.
// It has no dependency on Temporal, HTTP, or a coding harness.
package contracts

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	DefaultRounds = 3
	MaximumRounds = 5
)

var (
	ErrInvalidJob  = errors.New("invalid job")
	ErrJobNotFound = errors.New("job not found")
	jobIDPattern   = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)
)

func ValidJobID(id string) bool {
	return jobIDPattern.MatchString(id)
}

// PrepareJob fills optional fields and validates the submitted request.
func PrepareJob(job Job) (Job, error) {
	if job.ID == "" {
		id, err := NewJobID()
		if err != nil {
			return Job{}, fmt.Errorf("generate job ID: %w", err)
		}
		job.ID = id
	}
	if !ValidJobID(job.ID) {
		return Job{}, fmt.Errorf("%w: job_id must contain 1–80 letters, digits, underscores, or hyphens", ErrInvalidJob)
	}
	if strings.TrimSpace(job.Task) == "" {
		job.Task = DefaultTask
	}
	if len(job.Task) > 16000 {
		return Job{}, fmt.Errorf("%w: task exceeds 16000 bytes", ErrInvalidJob)
	}
	if job.MaxRounds == 0 {
		job.MaxRounds = DefaultRounds
	}
	if job.MaxRounds < 1 || job.MaxRounds > MaximumRounds {
		return Job{}, fmt.Errorf("%w: max_rounds must be between 1 and %d", ErrInvalidJob, MaximumRounds)
	}
	return job, nil
}

// NewJobID generates the same bounded ID format accepted by both transports.
func NewJobID() (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(id[:]), nil
}

// Submission acknowledges durable acceptance, not completion of the job.
type Submission struct {
	JobID     string `json:"job_id"`
	StatusURL string `json:"status_url"`
}
