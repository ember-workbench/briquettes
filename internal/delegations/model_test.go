package delegations

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

func TestMessageAndResponseValidation(t *testing.T) {
	require.NoError(t, ValidateMessage(MessageRequest{ExpertID: "spec", Message: "Respond with ordinary prose"}))
	for _, message := range []string{"", " ", strings.Repeat("x", 1048577)} {
		require.ErrorIs(t, ValidateMessage(MessageRequest{ExpertID: "spec", Message: message}), apperr.ErrInvalid)
	}
	require.ErrorIs(t, ValidateResponse(ResponseRequest{DelegationID: "opaque/task:1"}), apperr.ErrInvalid)
	require.NoError(t, ValidateResponse(ResponseRequest{DelegationID: NewID()}))
	require.ErrorIs(t, ValidateResponse(ResponseRequest{}), apperr.ErrInvalid)
}
