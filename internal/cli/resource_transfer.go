package cli

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// Large resources can take longer than the JSON client's whole-request timeout.
func (c *apiClient) resourceStream(method, endpoint string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequest(method, c.baseURL+endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept-Encoding", "identity")
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	client := *c.http
	client.Timeout = 0
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return resp, nil
}

func (c *apiClient) putResource(base string, q url.Values, local string) ([]byte, error) {
	info, err := os.Lstat(local)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		q.Set("tar", "1")
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file or directory: %q", local)
	}

	// A source error must abort the HTTP body, not turn a partial upload into EOF.
	r, w := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := writeResource(w, local, info)
		w.CloseWithError(err)
		done <- err
	}()
	resp, err := c.resourceStream(http.MethodPut, base+q.Encode(), r)
	r.Close() // Unblock the writer if the server rejected the request early.
	if resp != nil {
		defer resp.Body.Close()
	}
	if sourceErr := <-done; sourceErr != nil && (err == nil || !errors.Is(sourceErr, io.ErrClosedPipe)) {
		return nil, sourceErr
	}
	if err != nil {
		return nil, err
	}
	return io.ReadAll(resp.Body)
}

func writeResource(w io.Writer, local string, info fs.FileInfo) error {
	if !info.IsDir() {
		f, err := os.Open(local)
		if err != nil {
			return err
		}
		return copyResource(w, f, info)
	}
	root, err := os.OpenRoot(local)
	if err != nil {
		return err
	}
	defer root.Close()
	if current, err := root.Stat("."); err != nil || !os.SameFile(info, current) {
		return fmt.Errorf("source directory changed: %q", local)
	}
	tw := tar.NewWriter(w)
	tree := root.FS()
	err = fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !model.ValidResourcePath(name) || !(info.IsDir() || info.Mode().IsRegular()) {
			return fmt.Errorf("unsupported resource entry %q", name)
		}
		h := &tar.Header{Name: name, Mode: int64(info.Mode().Perm()), ModTime: info.ModTime(), Size: info.Size(), Typeflag: tar.TypeReg}
		if info.IsDir() {
			h.Size, h.Typeflag = 0, tar.TypeDir
		}
		if err := tw.WriteHeader(h); err != nil || info.IsDir() {
			return err
		}
		f, err := tree.Open(name)
		if err != nil {
			return err
		}
		return copyResource(tw, f, info)
	})
	if err != nil {
		return err
	}
	return tw.Close() // Only a complete tree gets the tar end marker.
}

func copyResource(w io.Writer, f fs.File, info fs.FileInfo) error {
	defer f.Close()
	current, err := f.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(info, current) {
		return fmt.Errorf("source changed: %q", info.Name())
	}
	n, err := io.Copy(w, f)
	if err == nil && n != info.Size() {
		return fmt.Errorf("source size changed: %q", info.Name())
	}
	return err
}

func (c *apiClient) getResource(endpoint, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("destination already exists: %q", dest)
	} else if !os.IsNotExist(err) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(dest), ".tarmac-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	resp, err := c.resourceStream(http.MethodGet, endpoint, nil)
	if err != nil {
		f.Close()
		return err
	}
	defer resp.Body.Close()
	_, err = io.Copy(f, resp.Body)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// Link publishes the complete file atomically and cannot replace a file
	// created by another process while this request was in flight.
	return os.Link(f.Name(), dest)
}
