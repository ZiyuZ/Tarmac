package logpage

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestQueryRead(t *testing.T) {
	const (
		train    = "{\"tarmac_log\":1,\"time\":\"2026-05-01T00:00:00Z\",\"logger\":\"train\",\"level\":\"error\",\"message\":\"错误\"}\r\n"
		info     = "{\"tarmac_log\":1,\"time\":\"2026-05-01T00:00:00Z\",\"logger\":\"train\",\"level\":\"INFO\",\"message\":\"ERROR cleared\"}\n"
		val      = "{\"tarmac_log\":1,\"time\":\"2026-05-01T00:00:00Z\",\"logger\":\"val\",\"level\":\"ERROR\",\"message\":\"failed\"}\n"
		ordinary = "loading...\nWARNING disk\nERROR: plain\nValueError: wrong\n"
		input    = ordinary + train + info + val + "last line"
	)
	for _, tc := range []struct{ params, input, want string }{
		{"tail=0", input, ""},
		{"tail=10", "", ""},
		{"tail=5", "a\nb\n", "a\nb\n"},
		{"tail=1", "a\n\n", "\n"},
		{"tail=2", "a\n中文\n😀\r\n", "中文\n😀\r\n"},
		{"tail=2", input, val + "last line"},
		{"offset=3&tail=2", "abc123\nxy", "123\nxy"},
		{"level=error", input, "ERROR: plain\nValueError: wrong\n" + train + val},
		{"level=warn&tail=1", input, "WARNING disk\n"},
		{"level=error&tail=2", input, train + val},
		{"level=ERROR&tail=1&logger=train", input, train},
		{"level=ERROR&logger=train", strings.ReplaceAll(train, "tarmac_log", "other"), ""},
		{"logger=train", input, train + info},
		{"logger=missing", input, ""},
		{"logger=train", strings.TrimSpace(train), strings.TrimSpace(train)},
	} {
		t.Run(tc.params, func(t *testing.T) {
			params, err := url.ParseQuery(tc.params)
			if err != nil {
				t.Fatal(err)
			}
			query, err := ParseQuery(params)
			if err != nil {
				t.Fatal(err)
			}
			r := strings.NewReader(tc.input)
			var result strings.Builder
			for {
				page, err := query.Read(context.Background(), r, 7, r.Size(), true)
				if err != nil {
					t.Fatal(err)
				}
				result.WriteString(page.Data)
				if page.EOF {
					if page.NextOffset != r.Size() {
						t.Fatalf("wrong EOF offset: %d", page.NextOffset)
					}
					break
				}
				if page.NextOffset <= query.Offset {
					t.Fatal("pagination did not advance")
				}
				query.Offset, query.Tail = page.NextOffset, nil
			}
			if result.String() != tc.want {
				t.Fatalf("got %q, want %q", result.String(), tc.want)
			}
		})
	}
}

func TestFilteredLivePartialLine(t *testing.T) {
	before := "WARNING wrong\nERROR old\n"
	after := "{\"tarmac_log\":1,\"time\":\"2026-05-01T00:00:00Z\",\"level\":\"ERROR\",\"logger\":\"train\",\"message\":\"now\"}\n"
	r := strings.NewReader(before + after)
	n := int64(1)
	query := Query{Tail: &n, Level: "ERROR"}
	page, err := query.Read(context.Background(), r, 65536, r.Size()-2, false)
	if err != nil || page.EOF || page.Data != "ERROR old\n" || page.NextOffset != int64(len(before)) {
		t.Fatalf("partial page %+v, %v", page, err)
	}
	query.Tail, query.Offset = nil, page.NextOffset
	page, err = query.Read(context.Background(), r, 65536, r.Size(), false)
	if err != nil || page.EOF || page.Data != after || page.NextOffset != r.Size() {
		t.Fatalf("resumed page %+v, %v", page, err)
	}
}

type countingReader struct {
	*strings.Reader
	read int
}

func (r *countingReader) ReadAt(b []byte, offset int64) (int, error) {
	n, err := r.Reader.ReadAt(b, offset)
	r.read += n
	return n, err
}

func TestTailBoundsAndCancellation(t *testing.T) {
	longLine := "ERROR " + strings.Repeat("x", 80000) + "\n"
	r := &countingReader{Reader: strings.NewReader(strings.Repeat("ok\n", 1<<20) + longLine + "INFO last\n")}
	n := int64(1)
	query := Query{Tail: &n, Level: "ERROR"}
	page, err := query.Read(context.Background(), r, 65536, r.Size(), true)
	if err != nil || page.Data != longLine || r.read > 512<<10 {
		t.Fatalf("tail: read=%d err=%v", r.read, err)
	}
	tooLong := strings.NewReader(strings.Repeat("x", MaxRecord+1))
	for _, q := range []Query{query, {Level: "ERROR"}} {
		if _, err := q.Read(context.Background(), tooLong, 65536, tooLong.Size(), true); !errors.Is(err, ErrRecordTooLarge) {
			t.Fatalf("oversized error: %v", err)
		}
	}
	page, err = (Query{Tail: &n}).Read(context.Background(), tooLong, 65536, tooLong.Size(), true)
	if err != nil || len(page.Data) != 65536 || page.EOF {
		t.Fatalf("raw tail: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := query.Read(ctx, r, 65536, r.Size(), true); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel error: %v", err)
	}
}

func TestLoguruFilters(t *testing.T) {
	line := []byte("2026-12-12 22:57:45.530 +08:00 | INFO     | job.metrics:append:116 - ERROR count=0")
	if !(Query{Level: "INFO", Logger: "job.metrics"}).matches(line) ||
		(Query{Level: "ERROR"}).matches(line) || (Query{Logger: "other"}).matches(line) {
		t.Fatal("expected Loguru header to determine severity and logger")
	}
}
