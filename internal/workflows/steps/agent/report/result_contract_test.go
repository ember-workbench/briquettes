package report

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReportResultRejectsInvalidArtifact(t *testing.T) {
	for _, ref := range []string{`{}`, `{"id":"bad","digest":"bad","media_type":"text/plain"}`} {
		_, err := Descriptor().DecodeResult([]byte(`{"outcome":"completed","summary":"Investigated","report":` + ref + `}`))
		require.Error(t, err)
	}
}
