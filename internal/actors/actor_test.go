package actors

import "testing"

func TestReplacingActorDoesNotInheritAgentSession(t *testing.T) {
	ctx := WithActor(t.Context(), Actor{ID: "agent", Agent: &AgentSession{SessionID: "conversation"}})
	user := Actor{ID: "user", Name: "Alice"}
	got, ok := FromContext(WithActor(ctx, user))
	if !ok || got != user {
		t.Fatalf("got actor %+v, want %+v", got, user)
	}
	original, ok := FromContext(ctx)
	if !ok || original.Agent == nil || original.Agent.SessionID != "conversation" {
		t.Fatal("parent actor changed")
	}
}
