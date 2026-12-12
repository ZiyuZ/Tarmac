// Package logpage reads byte-addressed logs for the worker and controller.
package logpage

import (
	"errors"
	"io"
	"unicode/utf8"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Read returns one page without splitting a UTF-8 sequence across JSON strings.
// Callers validate the positive limit. If it cannot fit the first rune, return
// that rune alone so readers can still advance using NextOffset.
func Read(r io.ReaderAt, offset, limit, size int64, done bool) (*model.WorkerLogsResponse, error) {
	offset = min(max(offset, 0), size)
	buf := make([]byte, min(max(limit, utf8.UTFMax), size-offset))
	n, err := r.ReadAt(buf, offset)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	end := min(n, int(limit))
	if end > 0 && (!done || offset+int64(end) < size) {
		// The process may also have flushed only part of its last rune.
		start := end - 1
		for start > 0 && end-start < utf8.UTFMax && !utf8.RuneStart(buf[start]) {
			start--
		}
		if !utf8.FullRune(buf[start:end]) {
			end = start
			if start == 0 && (done || utf8.FullRune(buf[:n])) {
				_, end = utf8.DecodeRune(buf[:n])
			}
		}
	}
	next := offset + int64(end)
	return &model.WorkerLogsResponse{
		Data: string(buf[:end]), NextOffset: next, EOF: done && next >= size,
	}, nil
}
