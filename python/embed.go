// Package python embeds the same module that uv installs from this directory.
package python

import _ "embed"

// Filename is shared by project copies and one-off worker jobs.
const Filename = "tarmac.py"

//go:embed tarmac.py
var Module string
