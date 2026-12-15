package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/artifacts"
	"github.com/ZiyuZ/Tarmac/internal/logpage"
)

type apiClient struct {
	baseURL string
	http    *http.Client
}

func newAPIClient(address string) *apiClient {
	if address == "" {
		address = os.Getenv("TARMAC_ADDRESS")
	}
	if address == "" {
		address = "http://127.0.0.1:7700"
	}
	if !strings.HasPrefix(address, "http://") && !strings.HasPrefix(address, "https://") {
		address = "http://" + address
	}
	return &apiClient{
		baseURL: strings.TrimRight(address, "/"),
		http:    &http.Client{Timeout: 30 * time.Second},
	}
}

func (c *apiClient) doJSON(ctx context.Context, method, path string, reqBody any, respBody any) (int, []byte, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Job responses can include command arguments and environment values.
		// Only expose the controller's error field on failure.
		var failure struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &failure) != nil || failure.Error == "" {
			failure.Error = http.StatusText(resp.StatusCode)
		}
		return resp.StatusCode, raw, fmt.Errorf("HTTP %d: %s", resp.StatusCode, failure.Error)
	}
	if respBody != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, respBody); err != nil {
			return resp.StatusCode, raw, fmt.Errorf("decode response: %w", err)
		}
	}
	return resp.StatusCode, raw, nil
}

func (c *apiClient) streamLogsSSE(ctx context.Context, jobID string, query logpage.Query, out io.Writer) error {
	params := query.Values()
	params.Set("follow", "1")
	u := c.baseURL + "/api/jobs/" + url.PathEscape(jobID) + "/logs?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	client := &http.Client{} // no overall timeout for SSE stream
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	sc := bufio.NewScanner(resp.Body)
	// Escaping a control byte in an SSE JSON payload can take six bytes.
	sc.Buffer(make([]byte, 64<<10), 6*logpage.MaxRecord+4096)
	var eventType string
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "event: ") {
			eventType = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")
			if eventType == "eof" {
				return nil
			}
			if eventType == "error" {
				return fmt.Errorf("log stream: %s", data)
			}
			if eventType == "log" {
				var chunk struct {
					Data string `json:"data"`
				}
				if err := json.Unmarshal([]byte(data), &chunk); err != nil {
					return fmt.Errorf("decode log stream: %w", err)
				}
				if _, err := io.WriteString(out, chunk.Data); err != nil {
					return err
				}
			}
		}
	}
	return sc.Err()
}

func (c *apiClient) downloadToFile(ctx context.Context, jobID, relPath, destDir, name string) error {
	q := url.Values{}
	q.Set("path", relPath)
	q.Set("download", "1")
	u := fmt.Sprintf("%s/api/jobs/%s/files?%s", c.baseURL, url.PathEscape(jobID), q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	f, err := artifacts.Create(destDir, name)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, resp.Body)
	return err
}

func parseInt64Default(s string, def int64) int64 {
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return def
	}
	return v
}
