package logpage

import (
	"encoding/json"
	"os"
	"testing"
)

func TestRecordClassification(t *testing.T) {
	data, err := os.ReadFile("testdata/records.json")
	if err != nil {
		t.Fatal(err)
	}
	var records []struct{ Line, Level, Logger string }
	if err := json.Unmarshal(data, &records); err != nil {
		t.Fatal(err)
	}
	for _, r := range records {
		if level, logger := classify([]byte(r.Line)); level != r.Level || logger != r.Logger {
			t.Errorf("%s: got %q/%q want %q/%q", r.Line, level, logger, r.Level, r.Logger)
		}
	}
}
