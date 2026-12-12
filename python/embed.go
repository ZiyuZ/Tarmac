// Package python bundles the same module installed by pip with the worker.
package python

import _ "embed"

//go:embed tarmac_job.py
var Module string
