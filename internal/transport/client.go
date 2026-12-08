package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// WorkerMetricEntry represents a metric point returned by GET /metrics/{exec_id}.
type WorkerMetricEntry struct {
	Timestamp int64              `json:"timestamp"`
	Phase     string             `json:"phase,omitempty"`
	Step      *float64           `json:"step,omitempty"`
	Percent   *float64           `json:"percent,omitempty"`
	Message   string             `json:"message,omitempty"`
	Metrics   map[string]float64 `json:"metrics,omitempty"`
}

// WorkerClient defines the HTTP RPC interface to a Tarmac Worker.
type WorkerClient interface {
	BaseURL() string
	Health(ctx context.Context) (*model.WorkerHealthResponse, error)
	Status(ctx context.Context) (*model.WorkerStatusResponse, error)
	Exec(ctx context.Context, req model.WorkerExecRequest) (*model.WorkerExecResponse, error)
	Cancel(ctx context.Context, execID string) error
	Logs(ctx context.Context, execID string, offset int64, limit int64) (*model.WorkerLogsResponse, error)
	Metrics(ctx context.Context, execID string) ([]WorkerMetricEntry, error)
	FilesList(ctx context.Context, execID, relPath string) (*model.WorkerFilesListResponse, error)
	DownloadFile(ctx context.Context, execID, relPath string, dst io.Writer) (int64, error)
	Ack(ctx context.Context, execID string) error
	SyncPlan(ctx context.Context, req model.SyncPlanRequest) (*model.SyncPlanResponse, error)
	SyncApply(ctx context.Context, destDir string, tarGz io.Reader) error
}

// HTTPStatusError represents a non-2xx HTTP response from a Worker.
type HTTPStatusError struct {
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("worker HTTP %d: %s", e.StatusCode, e.Body)
}

// HTTPWorkerClient implements WorkerClient over HTTP/JSON with Bearer auth.
type HTTPWorkerClient struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewHTTPWorkerClient creates a new HTTPWorkerClient.
func NewHTTPWorkerClient(baseURL, token string, httpClient *http.Client) *HTTPWorkerClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &HTTPWorkerClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		client:  httpClient,
	}
}

func (c *HTTPWorkerClient) BaseURL() string {
	return c.baseURL
}

func (c *HTTPWorkerClient) Health(ctx context.Context) (*model.WorkerHealthResponse, error) {
	var out model.WorkerHealthResponse
	if err := c.doJSON(ctx, http.MethodGet, "/health", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Status(ctx context.Context) (*model.WorkerStatusResponse, error) {
	var out model.WorkerStatusResponse
	if err := c.doJSON(ctx, http.MethodGet, "/status", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Exec(ctx context.Context, req model.WorkerExecRequest) (*model.WorkerExecResponse, error) {
	var out model.WorkerExecResponse
	if err := c.doJSON(ctx, http.MethodPost, "/exec", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Cancel(ctx context.Context, execID string) error {
	return c.doJSON(ctx, http.MethodPost, "/cancel/"+url.PathEscape(execID), nil, nil)
}

func (c *HTTPWorkerClient) Logs(ctx context.Context, execID string, offset int64, limit int64) (*model.WorkerLogsResponse, error) {
	q := url.Values{}
	q.Set("offset", strconv.FormatInt(offset, 10))
	if limit > 0 {
		q.Set("limit", strconv.FormatInt(limit, 10))
	}
	var out model.WorkerLogsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/logs/"+url.PathEscape(execID)+"?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Metrics(ctx context.Context, execID string) ([]WorkerMetricEntry, error) {
	var out []WorkerMetricEntry
	if err := c.doJSON(ctx, http.MethodGet, "/metrics/"+url.PathEscape(execID), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *HTTPWorkerClient) FilesList(ctx context.Context, execID, relPath string) (*model.WorkerFilesListResponse, error) {
	q := url.Values{}
	q.Set("list", "1")
	if relPath != "" {
		q.Set("path", relPath)
	}
	var out model.WorkerFilesListResponse
	if err := c.doJSON(ctx, http.MethodGet, "/files/"+url.PathEscape(execID)+"?"+q.Encode(), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) DownloadFile(ctx context.Context, execID, relPath string, dst io.Writer) (int64, error) {
	q := url.Values{}
	q.Set("download", "1")
	q.Set("path", relPath)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/files/"+url.PathEscape(execID)+"?"+q.Encode(), nil)
	if err != nil {
		return 0, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return 0, &HTTPStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	return io.Copy(dst, resp.Body)
}

func (c *HTTPWorkerClient) Ack(ctx context.Context, execID string) error {
	return c.doJSON(ctx, http.MethodPost, "/ack/"+url.PathEscape(execID), nil, nil)
}

func (c *HTTPWorkerClient) SyncPlan(ctx context.Context, req model.SyncPlanRequest) (*model.SyncPlanResponse, error) {
	var out model.SyncPlanResponse
	if err := c.doJSON(ctx, http.MethodPost, "/sync/plan", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) SyncApply(ctx context.Context, destDir string, tarGz io.Reader) error {
	q := url.Values{}
	q.Set("dest_dir", destDir)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/sync/apply?"+q.Encode(), tarGz)
	if err != nil {
		return err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Content-Type", "application/gzip")

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &HTTPStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	return nil
}

func (c *HTTPWorkerClient) doJSON(ctx context.Context, method, path string, reqBody any, respBody any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &HTTPStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}

	if respBody != nil {
		if err := json.NewDecoder(resp.Body).Decode(respBody); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
