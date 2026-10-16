// submit starts a factory job and optionally polls it to completion.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"example.com/software-factory/internal/contracts"
)

func main() {
	exitCode, err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(exitCode)
}

func run() (int, error) {
	baseURL := os.Getenv("FACTORY_URL")
	if baseURL == "" {
		baseURL = "http://localhost:8000"
	}
	url := flag.String("url", baseURL, "Factory API URL")
	useA2A := flag.Bool("a2a", false, "Use the official A2A client for submission and polling")
	wait := flag.Bool("wait", false, "Wait for completion")
	rounds := flag.Int("rounds", contracts.DefaultRounds, "Maximum coder/reviewer rounds")
	id := flag.String("id", "", "Stable HTTP job ID or A2A message ID for deduplication")
	flag.Parse()

	task := strings.Join(flag.Args(), " ")
	if task == "" {
		task = contracts.DefaultTask
	}
	jobs := newJobClient(*url, *useA2A)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
	defer cancel()

	submission, err := jobs.submit(ctx, contracts.Job{ID: *id, Task: task, MaxRounds: *rounds})
	if err != nil {
		return 0, err
	}
	if err := printJSON(submission); err != nil {
		return 0, err
	}
	if !*wait {
		return 0, nil
	}
	return waitForJob(ctx, jobs, submission.JobID)
}

func waitForJob(ctx context.Context, jobs *jobClient, id string) (int, error) {
	previous := ""
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		status, err := jobs.status(ctx, id)
		if err != nil {
			return 0, err
		}
		progress := status.State
		if status.Progress != nil {
			progress = fmt.Sprintf("%s round=%d stage=%s", status.State, status.Progress.Round, status.Progress.Stage)
		}
		if progress != previous {
			fmt.Fprintln(os.Stderr, progress)
			previous = progress
		}

		if status.State != "running" {
			if err := printJSON(status); err != nil {
				return 0, err
			}
			if status.State != "completed" {
				return 1, nil
			}
			if status.Result != nil && status.Result.Outcome != "approved" {
				return 2, nil
			}
			return 0, nil
		}

		select {
		case <-ctx.Done():
			return 0, fmt.Errorf("stopped waiting; job %s continues in Temporal: %w", id, ctx.Err())
		case <-ticker.C:
		}
	}
}

func printJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}
