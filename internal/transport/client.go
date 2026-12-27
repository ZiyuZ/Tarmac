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

	"github.com/ZiyuZ/Tarmac/internal/logpage"
	"github.com/ZiyuZ/Tarmac/internal/model"
)

// WorkerClient defines the HTTP RPC interface to a Tarmac Worker.
type WorkerClient interface {
	BaseURL() string
	ResolveResources(context.Context, model.ResolveResourcesRequest) (model.ResourceResolution, error)
	PromoteResource(context.Context, model.PromoteResourceRequest) (model.PromoteResourceResponse, error)
	ScanStorage(context.Context, model.WorkerStorageRequest) (model.WorkerStorageResponse, error)
	Resources(ctx context.Context, method string, query url.Values, body io.Reader, length int64) (*http.Response, error)
	Health(ctx context.Context) (*model.WorkerHealthResponse, error)
	Status(ctx context.Context, node *model.Node) (*model.WorkerStatusResponse, error)
	Shutdown(ctx context.Context, force bool) error
	Exec(ctx context.Context, req model.WorkerExecRequest) (*model.WorkerExecResponse, error)
	Cancel(ctx context.Context, execID string, graceSeconds int) error
	Logs(ctx context.Context, execID string, query logpage.Query, limit int64) (*model.WorkerLogsResponse, error)
	MetricsFrom(ctx context.Context, execID string, afterOffset int64) ([]model.WorkerMetricEntry, int64, bool, error)
	FilesList(ctx context.Context, execID, relPath string) (*model.WorkerFilesListResponse, error)
	DownloadFile(ctx context.Context, execID, relPath string, dst io.Writer) (int64, error)
	Ack(ctx context.Context, execID string) error
	PurgeOutput(ctx context.Context, req model.WorkerPurgeRequest) (model.WorkerPurgeResponse, error)
	SyncPlan(ctx context.Context, req model.SyncPlanRequest) (*model.SyncPlanResponse, error)
	SyncApply(ctx context.Context, destDir, resourceRoot string, tarGz io.Reader) error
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
	baseURL      string
	token        string
	client       *http.Client
	streamClient *http.Client
}

func NewHTTPWorkerClient(baseURL, token string, httpClient *http.Client) *HTTPWorkerClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	sc := *httpClient
	sc.Timeout = 0
	return &HTTPWorkerClient{
		baseURL:      strings.TrimRight(baseURL, "/"),
		token:        token,
		client:       httpClient,
		streamClient: &sc,
	}
}

func (c *HTTPWorkerClient) BaseURL() string { return c.baseURL }

func (c *HTTPWorkerClient) Health(ctx context.Context) (*model.WorkerHealthResponse, error) {
	var out model.WorkerHealthResponse
	if err := c.doJSON(ctx, http.MethodGet, "/health", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Status(ctx context.Context, node *model.Node) (*model.WorkerStatusResponse, error) {
	var out model.WorkerStatusResponse
	path := "/status"
	if node != nil {
		path += "?" + url.Values{"root": {node.WorkRoot, node.DataDir}, "disk": node.ExtraDiskPaths}.Encode()
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	if out.WorkerTime <= 0 {
		return nil, fmt.Errorf("invalid /status: missing worker_time")
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Shutdown(ctx context.Context, force bool) error {
	path := "/shutdown"
	if force {
		path += "?force=1"
	}
	return c.doJSON(ctx, http.MethodPost, path, nil, nil)
}

func (c *HTTPWorkerClient) Exec(ctx context.Context, req model.WorkerExecRequest) (*model.WorkerExecResponse, error) {
	var out model.WorkerExecResponse
	if err := c.doJSON(ctx, http.MethodPost, "/exec", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Cancel(ctx context.Context, execID string, graceSeconds int) error {
	return c.doJSON(ctx, http.MethodPost, "/cancel/"+url.PathEscape(execID)+"?grace_seconds="+strconv.Itoa(graceSeconds), nil, nil)
}

// NormalizeWorkerURL ensures a worker URL has an http(s) scheme and no trailing slash.
func NormalizeWorkerURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "http://" + u
	}
	return strings.TrimRight(u, "/")
}

// EnrollDirectWorker exchanges a worker password for a per-client bearer token via POST /enroll.
func EnrollDirectWorker(ctx context.Context, workerURL, password, clientID string, rotate bool) (*model.WorkerEnrollResponse, error) {
	base := NormalizeWorkerURL(workerURL)
	if base == "" {
		return nil, fmt.Errorf("%w: worker_url is required", model.ErrInvalidInput)
	}
	payload, err := json.Marshal(model.WorkerEnrollRequest{
		Password: password,
		ClientID: clientID,
		Rotate:   rotate,
	})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/enroll", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")

	hc := &http.Client{Timeout: 10 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &HTTPStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(raw))}
	}
	var out model.WorkerEnrollResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode enroll response: %w", err)
	}
	return &out, nil
}

func (c *HTTPWorkerClient) Logs(ctx context.Context, execID string, query logpage.Query, limit int64) (*model.WorkerLogsResponse, error) {
	q := query.Values()
	if limit > 0 {
		q.Set("limit", strconv.FormatInt(limit, 10))
	}
	var out model.WorkerLogsResponse
	if err := c.doJSON(ctx, http.MethodGet, "/logs/"+url.PathEscape(execID)+"?"+q.Encode(), nil, &out); err != nil {
		if status, ok := err.(*HTTPStatusError); ok && status.StatusCode == http.StatusUnprocessableEntity {
			return nil, logpage.ErrRecordTooLarge
		}
		return nil, err
	}
	return &out, nil
}

func (c *HTTPWorkerClient) MetricsFrom(ctx context.Context, execID string, afterOffset int64) ([]model.WorkerMetricEntry, int64, bool, error) {
	path := "/metrics/" + url.PathEscape(execID)
	if afterOffset > 0 {
		path += "?after_offset=" + strconv.FormatInt(afterOffset, 10)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, 0, false, err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, 0, false, &HTTPStatusError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(b))}
	}
	var out []model.WorkerMetricEntry
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, 0, false, fmt.Errorf("decode response: %w", err)
	}
	if raw := resp.Header.Get("Tarmac-Metrics-Offset"); raw != "" {
		if next, err := strconv.ParseInt(raw, 10, 64); err == nil && next >= 0 {
			return out, next, true, nil
		}
	}
	return out, 0, false, nil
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
	resp, err := c.streamClient.Do(req)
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

func (c *HTTPWorkerClient) SyncApply(ctx context.Context, destDir, resourceRoot string, tarGz io.Reader) error {
	q := url.Values{}
	q.Set("dest_dir", destDir)
	q.Set("resource_root", resourceRoot)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/sync/apply?"+q.Encode(), tarGz)
	if err != nil {
		return err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("Content-Type", "application/gzip")

	resp, err := c.streamClient.Do(req)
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

func (c *HTTPWorkerClient) doJSON(ctx context.Context, method, path string, reqBody, respBody any) error {
	return c.doJSONWithClient(ctx, c.client, method, path, reqBody, respBody)
}

func (c *HTTPWorkerClient) doJSONWithClient(ctx context.Context, hc *http.Client, method, path string, reqBody, respBody any) error {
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

	resp, err := hc.Do(req)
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

func (c *HTTPWorkerClient) PurgeOutput(ctx context.Context, req model.WorkerPurgeRequest) (model.WorkerPurgeResponse, error) {
	var out model.WorkerPurgeResponse
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	err := c.doJSONWithClient(ctx, c.streamClient, http.MethodPost, "/purge", req, &out)
	return out, err
}

func (c *HTTPWorkerClient) Resources(ctx context.Context, method string, query url.Values, body io.Reader, length int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+"/resources?"+query.Encode(), body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	req.Header.Set("Authorization", "Bearer "+c.token)
	client := *c.streamClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return client.Do(req)
}

func (c *HTTPWorkerClient) ScanStorage(ctx context.Context, req model.WorkerStorageRequest) (model.WorkerStorageResponse, error) {
	var result model.WorkerStorageResponse
	err := c.doJSONWithClient(ctx, c.streamClient, http.MethodPost, "/storage", req, &result)
	return result, err
}

func (c *HTTPWorkerClient) ResolveResources(ctx context.Context, req model.ResolveResourcesRequest) (model.ResourceResolution, error) {
	var result model.ResourceResolution
	hc := c.client
	if req.Sizes {
		hc = c.streamClient
	}
	err := c.doJSONWithClient(ctx, hc, http.MethodPost, "/resources/resolve", req, &result)
	return result, err
}

func (c *HTTPWorkerClient) PromoteResource(ctx context.Context, req model.PromoteResourceRequest) (model.PromoteResourceResponse, error) {
	var result model.PromoteResourceResponse
	err := c.doJSONWithClient(ctx, c.streamClient, http.MethodPost, "/resources/promote", req, &result)
	return result, err
}
