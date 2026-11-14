package workitems

import "testing"

func TestForemanResultContract(t *testing.T) {
	for _, body := range []string{
		`{"action":"delegate","agent":"researcher","instructions":"Summarize."}`,
		`{"action":"complete","summary":"Finished."}`,
	} {
		if _, err := DecodeForemanResult([]byte(body)); err != nil {
			t.Errorf("valid result %s: %v", body, err)
		}
	}
	for _, body := range []string{
		`{}`, `{"action":"wait"}`, `{"action":"complete"}`,
		`{"action":"delegate","agent":"researcher","instructions":" "}`,
		`{"action":"delegate","instructions":"Summarize."}`,
		`{"action":"delegate","agent":"researcher","instructions":"Task","summary":"Finished"}`,
		`{"action":"complete","summary":"Finished","agent":"researcher"}`,
		`{"action":"complete","summary":"Finished","taskId":"provider-id"}`,
		`{"action":"complete","summary":"Finished"} {}`,
	} {
		if _, err := DecodeForemanResult([]byte(body)); err == nil {
			t.Errorf("accepted invalid result %s", body)
		}
	}
}

func TestReportRejectsMalformedOrMissingSummary(t *testing.T) {
	for _, body := range []string{`{}`, `{"summary":" "}`, `{"summary":"ok","taskId":"private"}`, `{"summary":"ok"} {}`} {
		if _, err := DecodeReport([]byte(body)); err == nil {
			t.Errorf("accepted invalid report %s", body)
		}
	}
	report, err := DecodeReport([]byte(`{"summary":"A short report."}`))
	if err != nil || report.Summary != "A short report." {
		t.Fatalf("report = %+v, error = %v", report, err)
	}
}

func TestForemanRejectsFieldsOutsideSelectedAction(t *testing.T) {
	for _, body := range []string{
		`{"action":"complete","summary":"Done","agent":""}`,
		`{"action":"complete","summary":"Done","instructions":null}`,
		`{"action":"delegate","agent":"researcher","instructions":"Task","summary":""}`,
	} {
		if _, err := DecodeForemanResult([]byte(body)); err == nil {
			t.Errorf("accepted fields outside action contract: %s", body)
		}
	}
}
