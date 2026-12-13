package worker

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// A node name and a directory path can both be reused on another machine.
// Keep a random identifier with the data, independent of worker processes.
const storageMarker = ".tarmac-storage-id"

func openStorage(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, storageMarker)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		id, err := generateRandomToken()
		if err == nil {
			_, err = f.WriteString(id)
		}
		if err == nil {
			err = f.Sync()
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return "", err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return readStorageID(dir)
}

func readStorageID(dir string) (string, error) {
	path := filepath.Join(dir, storageMarker)
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() != 48 {
		return "", errors.New("invalid storage identifier")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if _, err := hex.DecodeString(string(data)); err != nil || len(data) != 48 {
		return "", errors.New("invalid storage identifier")
	}
	return string(data), nil
}

func (s *Server) storageID(owner string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s.storageKey+"\x00"+s.cfg.DataDir+"\x00"+owner)))
}

// Check the on-disk marker too, in case the directory was replaced while
// the worker was running. GET /status only needs the cached identity.
func (s *Server) checkStorage(owner, expected string) error {
	key, err := readStorageID(s.cfg.DataDir)
	if err != nil {
		return err
	}
	if key != s.storageKey || expected != s.storageID(owner) {
		return errors.New("worker storage changed; reconnect the original storage")
	}
	return nil
}
