package sandboxexec

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func invoke(t *testing.T, ctx context.Context, root, op string, args any) string {
	t.Helper()
	b, err := json.Marshal(args)
	require.NoError(t, err)
	return Execute(ctx, root, op, b)
}

func TestCanceledMutationPreservesFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	require.NoError(t, os.WriteFile(path, []byte("original"), 0644))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, op := range []string{"write_file", "edit_file"} {
		out := invoke(t, ctx, root, op, map[string]any{"file_path": "file", "content": "changed", "old_string": "original", "new_string": "changed"})
		require.Contains(t, out, "context canceled")
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, "original", string(data))
	}
}

func TestEditBoundsReplacementExpansion(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "file")
	original := strings.Repeat("a", 8193)
	require.NoError(t, os.WriteFile(path, []byte(original), 0644))
	out := invoke(t, t.Context(), root, "edit_file", map[string]any{"file_path": "file", "old_string": "a", "new_string": strings.Repeat("b", 8193), "replace_all": true})
	require.Contains(t, out, "edit size limit")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, original, string(data))
}

func TestSpecialFilesNeverBlockTools(t *testing.T) {
	if os.Getenv("MR_FIFO_CHILD") != "" {
		result := Execute(context.Background(), os.Getenv("MR_FIFO_ROOT"), os.Getenv("MR_FIFO_OP"), json.RawMessage(`{"file_path":"pipe","path":"pipe","content":"x","old_string":"x","new_string":"y"}`))
		if !strings.HasPrefix(result, "Error:") {
			os.Exit(2)
		}
		return
	}
	root := t.TempDir()
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "pipe"), 0600))
	for _, op := range []string{"read_file", "write_file", "edit_file", "list_files"} {
		t.Run(op, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSpecialFilesNeverBlockTools$")
			// The race runtime otherwise sleeps for a second after printing PASS,
			// which is unrelated to whether the file operation blocked.
			cmd.Env = append(os.Environ(), "GORACE=atexit_sleep_ms=0", "MR_FIFO_CHILD=1", "MR_FIFO_ROOT="+root, "MR_FIFO_OP="+op)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, "%s", out)
			require.NoError(t, ctx.Err())
		})
	}
}

func TestFileOperations(t *testing.T) {
	root := t.TempDir()
	ctx := t.Context()
	require.Contains(t, invoke(t, ctx, root, "write_file", map[string]any{"file_path": "nested/demo.txt", "content": "hello\n世界\nhello\n"}), "Successfully wrote file:")
	require.Equal(t, "     2|世界", invoke(t, ctx, root, "read_file", map[string]any{"file_path": "nested/demo.txt", "offset": 2, "limit": 1}))
	require.Contains(t, invoke(t, ctx, root, "edit_file", map[string]any{"file_path": "nested/demo.txt", "old_string": "hello", "new_string": "bye"}), "appears 2 times")
	b, err := os.ReadFile(filepath.Join(root, "nested/demo.txt"))
	require.NoError(t, err)
	require.Equal(t, "hello\n世界\nhello\n", string(b))
	require.Contains(t, invoke(t, ctx, root, "edit_file", map[string]any{"file_path": "nested/demo.txt", "old_string": "hello", "new_string": "bye", "replace_all": true}), "Successfully edited file:")
	require.Equal(t, "nested/", invoke(t, ctx, root, "list_files", map[string]any{}))
	require.Contains(t, invoke(t, ctx, root, "grep_file", map[string]any{"path": "nested", "pattern": "BYE|世界", "recursive": true, "ignore_case": true}), "demo.txt:2:世界")
	require.Contains(t, invoke(t, ctx, root, "read_file", map[string]any{"file_path": "nested"}), "not a regular file")
	require.Contains(t, invoke(t, ctx, root, "edit_file", map[string]any{"file_path": "nested/demo.txt", "old_string": "", "new_string": "x"}), "old_string cannot be empty")
}

func TestBashResultsAndCancellation(t *testing.T) {
	root := t.TempDir()
	require.Equal(t, "hello", invoke(t, t.Context(), root, "bash", map[string]any{"command": "printf hello"}))
	require.Equal(t, "Command completed successfully.", invoke(t, t.Context(), root, "bash", map[string]any{"command": "true"}))
	out := invoke(t, t.Context(), root, "bash", map[string]any{"command": "printf trouble >&2; exit 7"})
	require.Contains(t, out, "exit code 7")
	require.Contains(t, out, "trouble")
	require.Contains(t, invoke(t, t.Context(), root, "bash", map[string]any{"command": "true", "timeout_seconds": 601}), "between 0 and 600")
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.Contains(t, invoke(t, ctx, root, "bash", map[string]any{"command": "sleep 20 & wait"}), "command interrupted")
}

func TestOutputBoundsAndLiteralArguments(t *testing.T) {
	root := t.TempDir()
	out := invoke(t, t.Context(), root, "bash", map[string]any{"command": "head -c 100000 /dev/zero | tr '\\0' x; printf done > finished"})
	require.Contains(t, out, "output truncated")
	require.Less(t, len(out), 66000)
	require.FileExists(t, filepath.Join(root, "finished"))
	require.Contains(t, invoke(t, t.Context(), root, "write_file", map[string]any{"file_path": "$(touch oops)'file", "content": strings.Repeat("世", 2100)}), "Successfully")
	require.NoFileExists(t, filepath.Join(root, "oops"))
	out = invoke(t, t.Context(), root, "read_file", map[string]any{"file_path": "$(touch oops)'file"})
	require.Contains(t, out, "...")
	require.Equal(t, 2000, strings.Count(out, "世"))
}
