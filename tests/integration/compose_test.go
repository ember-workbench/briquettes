package integration

import (
	"reflect"
	"testing"
)

func TestComposeUsesRemoteFixtureDefinition(t *testing.T) {
	t.Setenv("FACTORY_COMPOSE_PROJECT", "isolated-ci-123")
	t.Setenv("FACTORY_COMPOSE_FILES", "../ci/compose.yaml")
	want := []string{"compose", "-p", "isolated-ci-123", "-f", "../ci/compose.yaml", "restart", "coder"}
	if got := composeArgs("restart", "coder"); !reflect.DeepEqual(got, want) {
		t.Fatalf("remote test control used host bind-mount definition: %v", got)
	}
}
