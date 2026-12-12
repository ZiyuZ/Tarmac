package logpage

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"
	"time"
)

var (
	ansiColor    = regexp.MustCompile(`\x1b\[[0-9;]*m`)
	loguruHeader = regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d(?:\.\d+)?(?: ?(?:Z|[+-]\d\d:?\d\d))?\s+\|\s+(TRACE|DEBUG|INFO|SUCCESS|WARN|WARNING|ERROR|CRITICAL|FATAL)\s+\|\s+([^\s:|]+):[^\s:|]+:\d+ -(?: |$)`)
	plainError   = regexp.MustCompile(`\b(?:ERROR|FATAL|CRITICAL)\b|Traceback|Exception|[A-Z][A-Za-z0-9]*Error\b`)
	plainWarning = regexp.MustCompile(`(?i)\bWARN(?:ING)?\b`)
	plainLevel   = regexp.MustCompile(`(?i)^\[?(INFO|DEBUG|TRACE)\b`)
)

func normalizedLevel(level string) string {
	level = strings.ToUpper(strings.TrimSpace(level))
	if level == "WARN" {
		return "WARNING"
	}
	return level
}

// A valid SDK record or Loguru header takes precedence over words inside
// the message. Keep the original bytes untouched when returning a match.
func classify(line []byte) (level, logger string) {
	line = bytes.TrimSpace(line)
	if bytes.Contains(line, []byte("\x1b[")) {
		line = ansiColor.ReplaceAll(line, nil)
	}
	if len(line) > 0 && line[0] == '{' && bytes.Contains(line, []byte(`"tarmac_log"`)) {
		var record struct {
			Version int             `json:"tarmac_log"`
			Time    *time.Time      `json:"time"`
			Level   string          `json:"level"`
			Logger  string          `json:"logger"`
			Message *string         `json:"message"`
			Fields  json.RawMessage `json:"fields"`
		}
		if json.Unmarshal(line, &record) == nil && record.Version == 1 && record.Time != nil &&
			record.Message != nil && strings.TrimSpace(record.Logger) != "" && strings.TrimSpace(record.Level) != "" &&
			(record.Fields == nil || record.Fields[0] == '{') {
			return normalizedLevel(record.Level), record.Logger
		}
	}
	if m := loguruHeader.FindSubmatch(line); m != nil {
		return normalizedLevel(string(m[1])), string(m[2])
	}
	switch {
	case plainError.Match(line):
		return "ERROR", ""
	case plainWarning.Match(line):
		return "WARNING", ""
	}
	if m := plainLevel.FindSubmatch(line); len(m) > 1 {
		return normalizedLevel(string(m[1])), ""
	}
	return "", ""
}

func (q Query) matches(line []byte) bool {
	level, logger := classify(line)
	return (q.Logger == "" || q.Logger == logger) && (q.Level == "" || q.Level == level)
}
