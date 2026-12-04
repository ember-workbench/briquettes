package charts

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/adk/v2/tool/skilltoolset/skill"
)

func TestForemanSkillMetadata(t *testing.T) {
	root := filepath.Join("..", "skills", "agents", "foreman")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, entry := range entries {
		t.Run(entry.Name(), func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(root, entry.Name(), "SKILL.md"))
			require.NoError(t, err)

			metadata, _, err := skill.ParseBytes(data)
			require.NoError(t, err, "foreman's Google ADK runtime rejects this skill")
			require.Equal(t, entry.Name(), metadata.Name)
		})
	}
}
