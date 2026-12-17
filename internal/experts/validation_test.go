package experts

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ember-workbench/briquettes/internal/workitems"
)

func TestMessageAndResponseValidation(t *testing.T) {
	require.NoError(t, ValidateMessage(MessageRequest{ExpertID: "spec", Message: "Respond with ordinary prose"}))
	for _, message := range []string{"", " ", strings.Repeat("x", 1048577)} {
		require.ErrorIs(t, ValidateMessage(MessageRequest{ExpertID: "spec", Message: message}), workitems.ErrInvalid)
	}
	require.NoError(t, ValidateResponse(ResponseRequest{TaskID: "opaque/task:1"}))
	require.ErrorIs(t, ValidateResponse(ResponseRequest{}), workitems.ErrInvalid)
}
