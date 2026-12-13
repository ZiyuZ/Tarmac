//go:build !linux

package worker

import (
	"fmt"
	"io/fs"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

func sourceIdentity(string, fs.FileInfo) (string, error) {
	return "", fmt.Errorf("%w: source deletion requires a Linux worker", model.ErrInvalidInput)
}
