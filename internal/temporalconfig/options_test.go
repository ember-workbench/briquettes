package temporalconfig

import "testing"

func TestOptionsDefaultsAndOverrides(t *testing.T) {
	t.Setenv("TEMPORAL_ADDRESS", "")
	t.Setenv("TEMPORAL_NAMESPACE", "")
	options := Options()
	if options.HostPort != "localhost:7233" || options.Namespace != "briquettes" {
		t.Fatalf("unexpected defaults: %+v", options)
	}
	t.Setenv("TEMPORAL_ADDRESS", "temporal.example:7233")
	t.Setenv("TEMPORAL_NAMESPACE", "isolated-test")
	options = Options()
	if options.HostPort != "temporal.example:7233" || options.Namespace != "isolated-test" {
		t.Fatalf("overrides ignored: %+v", options)
	}
}
