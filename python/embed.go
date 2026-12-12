// Package python embeds the same module that uv installs from this directory.
package python

import _ "embed"

//go:embed tarmac_job.py
var Module string
