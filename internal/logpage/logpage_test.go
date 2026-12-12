package logpage

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestReadUTF8(t *testing.T) {
	input := "abc中文⚡😀\n" + strings.Repeat("a", 65520) + "现场数据"
	for _, limit := range []int64{1, 2, 3, 4, 5, 65536} {
		r := strings.NewReader(input)
		var offset int64
		for {
			page, err := Read(r, offset, limit, r.Size(), true)
			if err != nil || !utf8.ValidString(page.Data) || page.NextOffset <= offset ||
				page.Data != input[offset:page.NextOffset] || page.EOF != (page.NextOffset == r.Size()) {
				t.Fatalf("limit=%d offset=%d: %+v, %v", limit, offset, page, err)
			}
			offset = page.NextOffset
			if page.EOF {
				break
			}
		}
	}
}

func TestReadStreamingIncompleteRune(t *testing.T) {
	r := strings.NewReader("a中")
	for _, tc := range []struct {
		offset, size int64
		done         bool
		want         string
	}{
		{0, 2, false, "a"},
		{1, 3, false, ""},
		{1, 4, false, "中"},
		{4, 4, true, ""},
		{1, 3, true, "中"[:2]}, // malformed final bytes must still advance
	} {
		page, err := Read(r, tc.offset, 65536, tc.size, tc.done)
		if err != nil || page.Data != tc.want || page.NextOffset != tc.offset+int64(len(tc.want)) || page.EOF != tc.done {
			t.Errorf("read %+v: %+v, %v", tc, page, err)
		}
	}
}
