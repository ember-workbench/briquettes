package server

import (
	"context"
	"errors"
	"log/slog"

	"github.com/ember-workbench/briquettes/internal/githubapp"
	"github.com/ember-workbench/briquettes/internal/logging"
	"github.com/ember-workbench/briquettes/pkg/briquettesapi"
)

const githubUnavailableMessage = "GitHub App connection is unavailable."

// GitHubReader provides read-only installation discovery without exposing credentials.
type GitHubReader interface {
	GetInstallation(context.Context, int64) (githubapp.Installation, error)
}

// GetGitHubInstallation proves App authentication by fetching one installation.
func (h *handlers) GetGitHubInstallation(
	ctx context.Context,
	r briquettesapi.GetGitHubInstallationRequestObject,
) (briquettesapi.GetGitHubInstallationResponseObject, error) {
	ctx = logging.NewContext(ctx, slog.Int64("github_installation_id", r.InstallationID))
	if h.options.GitHub == nil {
		return briquettesapi.GetGitHubInstallation503JSONResponse{
			Code: errorCodeUnavailable, Message: githubUnavailableMessage,
		}, nil
	}
	installation, err := h.options.GitHub.GetInstallation(ctx, r.InstallationID)
	if errors.Is(err, githubapp.ErrNotFound) {
		return briquettesapi.GetGitHubInstallation404JSONResponse{
			Code: errorCodeNotFound, Message: "GitHub App installation not found.",
		}, nil
	}
	if err != nil {
		logApplicationError(ctx, err)
		return briquettesapi.GetGitHubInstallation503JSONResponse{
			Code: errorCodeUnavailable, Message: githubUnavailableMessage,
		}, nil
	}
	return briquettesapi.GetGitHubInstallation200JSONResponse{
		ID: installation.ID, Account: installation.Account,
		RepositorySelection: briquettesapi.GitHubInstallationRepositorySelection(installation.RepositorySelection),
	}, nil
}
