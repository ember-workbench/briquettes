package sessions

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConversationRetainsExactIdentity(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "conversation")
	conversation, err := Open(ctx, dir, "runtime-and-schema-digest", true)
	require.NoError(t, err)
	require.NoError(t, conversation.RecordNativeID(ctx, "01900000-0000-7000-8000-000000000001"))

	reopened, err := Open(ctx, dir, "runtime-and-schema-digest", true)
	require.NoError(t, err)
	require.Equal(t, conversation.Home(), reopened.Home())
	require.Equal(t, "01900000-0000-7000-8000-000000000001", reopened.NativeID())
}

func TestConversationRejectsMissingOrIncompatibleState(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "conversation")
	conversation, err := Open(ctx, dir, "runtime", true)
	require.NoError(t, err)
	_, err = Open(ctx, dir, "different-runtime", false)
	require.ErrorContains(t, err, "identity")
	require.NoError(t, os.RemoveAll(conversation.Home()))
	_, err = Open(ctx, dir, "runtime", true)
	require.ErrorContains(t, err, "home")
}

func TestConversationCannotSwitchNativeSessions(t *testing.T) {
	ctx := context.Background()
	conversation, err := Open(ctx, filepath.Join(t.TempDir(), "conversation"), "runtime", true)
	require.NoError(t, err)
	require.NoError(t, conversation.RecordNativeID(ctx, "01900000-0000-7000-8000-000000000001"))
	require.Error(t, conversation.RecordNativeID(ctx, "01900000-0000-7000-8000-000000000002"))
	require.Error(t, conversation.RecordNativeID(ctx, "../another-home"))
}
