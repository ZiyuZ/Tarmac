package logpage

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// MaxRecord bounds memory for whole-line filtering. Unfiltered logs always stream by byte.
const MaxRecord = 4 << 20

var ErrRecordTooLarge = errors.New("filtered log record exceeds 4 MiB. Read without --level or --logger")

// Query positions are byte offsets in the original file, including skipped records.
// Tail applies to the first page only. A nil Tail starts at Offset.
type Query struct {
	Offset int64
	Tail   *int64
	Level  string
	Logger string
}

func ParseQuery(v url.Values) (Query, error) {
	q := Query{Level: strings.TrimSpace(v.Get("level")), Logger: strings.TrimSpace(v.Get("logger"))}
	for _, key := range []string{"offset", "tail"} {
		if !v.Has(key) {
			continue
		}
		n, err := strconv.ParseInt(v.Get(key), 10, 64)
		if err != nil || n < 0 {
			return Query{}, fmt.Errorf("invalid %s", key)
		}
		if key == "tail" {
			q.Tail = &n
		} else {
			q.Offset = n
		}
	}
	return q, nil
}

func (q Query) Values() url.Values {
	v := url.Values{"offset": {strconv.FormatInt(q.Offset, 10)}}
	if q.Tail != nil {
		v.Set("tail", strconv.FormatInt(*q.Tail, 10))
	}
	if q.Level != "" {
		v.Set("level", q.Level)
	}
	if q.Logger != "" {
		v.Set("logger", q.Logger)
	}
	return v
}

func (q Query) filtered() bool { return q.Level != "" || q.Logger != "" }

// Read returns one bounded page. Apply filters at the file so a sparse tail
// does not transfer the whole log between the worker, controller and CLI.
func (q Query) Read(ctx context.Context, r io.ReaderAt, limit, size int64, done bool) (*model.WorkerLogsResponse, error) {
	q.Offset = min(max(q.Offset, 0), size)
	q.Level = normalizedLevel(q.Level)
	if q.Tail != nil {
		pos, err := q.tailStart(ctx, r, size, done)
		if err != nil {
			return nil, err
		}
		q.Offset = pos
	}
	if !q.filtered() {
		return Read(r, q.Offset, limit, size, done)
	}

	// Keep complete records (including CRLF) and wait for the next flush when
	// the writer has only produced part of a JSON record.
	sc := bufio.NewScanner(io.NewSectionReader(r, q.Offset, size-q.Offset))
	sc.Buffer(nil, MaxRecord+1)
	sc.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return i + 1, data[:i+1], nil
		}
		if len(data) > MaxRecord {
			return 0, nil, ErrRecordTooLarge
		}
		if atEOF && done && len(data) > 0 {
			return len(data), data, nil
		}
		return 0, nil, nil
	})
	var out strings.Builder
	next := q.Offset
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line := sc.Bytes()
		if len(line) > MaxRecord {
			return nil, ErrRecordTooLarge
		}
		if q.matches(line) {
			// Let one long matching record through on its own page.
			if out.Len() > 0 && int64(out.Len()+len(line)) > limit {
				break
			}
			out.Write(line)
		}
		next += int64(len(line))
		if int64(out.Len()) >= limit || next-q.Offset >= MaxRecord {
			break
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return &model.WorkerLogsResponse{Data: out.String(), NextOffset: next, EOF: done && next >= size}, nil
}

// Walk backwards a block at a time, retaining only an offset, never N lines.
func (q Query) tailStart(ctx context.Context, r io.ReaderAt, size int64, done bool) (int64, error) {
	remaining := *q.Tail
	if remaining == 0 {
		return size, nil
	}
	buf := make([]byte, 64<<10)
	start, end := size, size
	for high := size; high > q.Offset; {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		low := max(q.Offset, high-int64(len(buf)))
		block := buf[:high-low]
		if _, err := r.ReadAt(block, low); err != nil {
			return 0, err
		}
		for i := len(block) - 1; i >= -1; i-- {
			if i < 0 && low != q.Offset {
				break
			}
			if i >= 0 && block[i] != '\n' {
				continue
			}
			pos := low + int64(i) + 1
			if pos == end {
				continue
			}
			match := true
			if q.filtered() {
				if end-pos > MaxRecord {
					return 0, ErrRecordTooLarge
				}
				var line []byte
				if end <= high {
					line = block[i+1 : end-low]
				} else {
					// This record straddled one or more block boundaries.
					line = make([]byte, end-pos)
					if _, err := r.ReadAt(line, pos); err != nil {
						return 0, err
					}
				}
				if !done && end == size && line[len(line)-1] != '\n' {
					start = pos
					match = false
				} else {
					match = q.matches(line)
				}
			}
			if match {
				start = pos
				remaining--
				if remaining == 0 {
					return start, nil
				}
			}
			end = pos
		}
		high = low
	}
	return start, nil
}
