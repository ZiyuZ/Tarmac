package cli

import (
	"flag"
	"slices"
)

// parseFlagsInterleaved parses flags appearing on either side of positional arguments.
// Arguments after "--" are always treated as positional.
func parseFlagsInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos, afterDash []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, afterDash = args[:i], args[i+1:]
	}
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	pos = append(pos, afterDash...)
	return pos, nil
}

func flagWasSet(fs *flag.FlagSet, name string) bool {
	var set bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			set = true
		}
	})
	return set
}
