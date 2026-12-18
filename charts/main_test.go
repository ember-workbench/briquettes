package charts

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

var helmBinary string

func TestMain(m *testing.M) {
	binary := os.Getenv("HELM_BIN")
	if binary == "" {
		binary = "helm"
	}
	path, err := exec.LookPath(binary)
	if err != nil {
		fmt.Fprintf(os.Stderr, "chart tests require Helm 4 on PATH or HELM_BIN pointing to the binary: %v\n", err)
		os.Exit(1)
	}
	helmBinary = path
	// Fresh checkouts have no generated skill bindings for rendering and packaging.
	prepare := exec.Command("bash", "../scripts/prepare-chart.sh")
	prepare.Stdout, prepare.Stderr = os.Stdout, os.Stderr
	if err := prepare.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "prepare chart for tests: %v\n", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}
