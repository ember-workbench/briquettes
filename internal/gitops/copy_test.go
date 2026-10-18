package gitops

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/ember-workbench/briquettes/internal/contracts"
	"github.com/stretchr/testify/require"
)

func TestCheckoutRejectsUnsafeLinks(t *testing.T) {
	for _, mode := range []string{"escape", "cycle"} {
		t.Run(mode, func(t *testing.T) {
			a, remote := fixture(t)
			seed := filepath.Join(filepath.Dir(remote), "seed")
			target := "../outside"
			if mode == "cycle" {
				target = "other"
				require.NoError(t, os.Symlink("link", filepath.Join(seed, "other")))
			}
			require.NoError(t, os.Symlink(target, filepath.Join(seed, "link")))
			testGit(t, seed, "add", ".")
			testGit(t, seed, "commit", "-m", "link fixture")
			testGit(t, seed, "push", remote, "main")
			_, err := a.Checkout(context.Background(), contracts.CheckoutInput{
				Invocation: invocation("checkout-coder"), Workspace: testWorkspace("implement"),
				Repository: "https://github.com/example/project.git", BaseBranch: "main", WorkingBranch: "factory/job",
			})
			require.ErrorContains(t, err, "symlink")
		})
	}
}
