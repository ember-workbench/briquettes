package sandboxexec

import (
	"context"
	"fmt"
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
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = FormatRead(ctx, strings.NewReader("line"), ReadRequest{})
	require.ErrorIs(t, err, context.Canceled)
}

func TestFileReadContinuesAfterDefaultByteBudget(t *testing.T) {
	content := strings.Repeat("source line\n", 10000)
	for _, limit := range []int{0, 10000} {
		t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
			text, err := FormatRead(t.Context(), strings.NewReader(content), ReadRequest{Limit: limit})
			require.NoError(t, err)
			require.LessOrEqual(t, len(text), 32768)
			next := strings.Count(text, "source line") + 1
			require.Contains(t, text, fmt.Sprintf("%6d|source line\n[continue with offset=%d]", next-1, next))
			resumed, err := FormatRead(t.Context(), strings.NewReader(content), ReadRequest{Offset: next, Limit: 1})
			require.NoError(t, err)
			require.Equal(t, fmt.Sprintf("%6d|source line", next), resumed)
		})
	}
}

func TestFileReadContinuesAfterDefaultLineLimit(t *testing.T) {
	text, err := FormatRead(t.Context(), strings.NewReader(strings.Repeat("x\n", 2001)), ReadRequest{})
	require.NoError(t, err)
	require.Equal(t, 2000, strings.Count(text, "|x"))
	require.Contains(t, text, "  2000|x\n[continue with offset=2001]")
}

func TestFileReadPagesAcrossSelectedRange(t *testing.T) {
	const first, last = 13, 4012
	content := strings.Repeat("source line\n", last+1)
	var actual strings.Builder
	pages := 0
	for offset := first; ; {
		text, err := FormatRead(t.Context(), strings.NewReader(content), ReadRequest{Offset: offset, Limit: last - offset + 1})
		require.NoError(t, err)
		require.LessOrEqual(t, len(text), 32768)
		lines, continuation, more := strings.Cut(text, "\n[continue with offset=")
		actual.WriteString(lines)
		actual.WriteByte('\n')
		pages++
		if !more {
			break
		}
		var next int
		_, err = fmt.Sscanf(continuation, "%d]", &next)
		require.NoError(t, err)
		require.Equal(t, offset+strings.Count(lines, "\n")+1, next)
		require.LessOrEqual(t, next, last)
		offset = next
	}
	var expected strings.Builder
	for number := first; number <= last; number++ {
		fmt.Fprintf(&expected, "%6d|source line\n", number)
	}
	require.Greater(t, pages, 1)
	require.Equal(t, expected.String(), actual.String())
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
