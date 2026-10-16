// Package agent implements application work performed by Temporal activities.
// Temporal supplies delivery and retries; these activities manage repositories
// and invoke an existing coding harness to produce or review a candidate.
package agent

import (
	"example.com/software-factory/internal/harness"
)

// Activities holds the dependencies supplied to the coder/reviewer workers.
// ProjectDir is the read-only template in the image; DataDir holds candidates
// in a persistent volume; ReviewDir holds reviewer logs in a separate volume.
type Activities struct {
	Harness    *harness.Briquettes
	ProjectDir string
	DataDir    string
	ReviewDir  string
}

func clip(text string, limit int) string {
	if len(text) > limit {
		return text[:limit]
	}
	return text
}
