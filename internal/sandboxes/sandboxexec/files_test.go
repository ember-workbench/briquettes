package sandboxexec

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadableFilePages(t *testing.T) {
	text, err := FormatRead(t.Context(), strings.NewReader("first\n世界\nlast\n"), ReadRequest{Offset: 2, Limit: 1})
	require.NoError(t, err)
	require.Equal(t, "     2|世界", text)
	text, err = FormatRead(t.Context(), strings.NewReader(strings.Repeat("世", 2100)), ReadRequest{})
	require.NoError(t, err)
	require.Equal(t, 2000, strings.Count(text, "世"))
	require.Contains(t, text, "...")
	text, err = FormatRead(t.Context(), strings.NewReader(strings.Repeat("source line\n", 10000)), ReadRequest{Limit: 10000})
	require.NoError(t, err)
	require.Greater(t, len(text), 65536)
	require.Contains(t, text, " 10000|source line")
	require.Equal(t, 10000, strings.Count(text, "source line"))
	require.NotContains(t, text, "output truncated")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = FormatRead(ctx, strings.NewReader("line"), ReadRequest{})
	require.ErrorIs(t, err, context.Canceled)
}
func TestExactEditsValidateBeforeReturningReplacement(t *testing.T) {
	_, err := ApplyEdit("same same", EditRequest{OldString: "same", NewString: "changed"})
	require.ErrorContains(t, err, "appears 2 times")
	text, err := ApplyEdit("same same", EditRequest{OldString: "same", NewString: "changed", ReplaceAll: true})
	require.NoError(t, err)
	require.Equal(t, "changed changed", text)
	_, err = ApplyEdit("original", EditRequest{OldString: "", NewString: "x"})
	require.ErrorContains(t, err, "cannot be empty")
	_, err = ApplyEdit("original", EditRequest{OldString: "original", NewString: "original"})
	require.ErrorContains(t, err, "must be different")
	_, err = ApplyEdit(strings.Repeat("a", 8193), EditRequest{OldString: "a", NewString: strings.Repeat("b", 8193), ReplaceAll: true})
	require.ErrorContains(t, err, "edit size limit")
}
