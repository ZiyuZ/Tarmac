package cli

import (
	"flag"
	"fmt"
	"time"
)

type retentionFlags struct {
	ephemeral bool
	seconds   int64
}

func addRetentionFlags(fs *flag.FlagSet) *retentionFlags {
	f := &retentionFlags{}
	fs.BoolVar(&f.ephemeral, "ephemeral", false, "Temporary batch. Archive on success or cancellation and delete after 1h. Keep failures")
	fs.Func("ttl", "Temporary batch retention after completion (e.g. 30m or 2h). Keep failures", func(s string) error {
		d, err := time.ParseDuration(s)
		if err != nil || d <= 0 || d%time.Second != 0 {
			return fmt.Errorf("expected a positive whole-second duration such as 30m or 2h")
		}
		f.seconds = int64(d / time.Second)
		return nil
	})
	return f
}

func (f *retentionFlags) resolve(file int64) (int64, error) {
	seconds := f.seconds
	if f.ephemeral {
		if seconds != 0 {
			return 0, fmt.Errorf("use only one of --ephemeral and --ttl")
		}
		seconds = 3600
	}
	if seconds == 0 {
		return file, nil
	}
	if file != 0 && file != seconds {
		return 0, fmt.Errorf("retention conflicts with ttl_sec in the batch file")
	}
	return seconds, nil
}
