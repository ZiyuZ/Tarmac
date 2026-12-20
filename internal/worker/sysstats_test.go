package worker

import "testing"

func TestCPUSampleDeltas(t *testing.T) {
	var c cpuSampler
	for _, tt := range []struct {
		total, idle uint64
		want        float64
	}{
		{100, 30, 0}, {100, 30, 0}, {103, 31, 66.7}, {110, 38, 0}, {120, 38, 100},
	} {
		if got := c.sample(tt.total, tt.idle); got != tt.want {
			t.Fatalf("sample(%d,%d) = %v, want %v", tt.total, tt.idle, got, tt.want)
		}
	}
}
