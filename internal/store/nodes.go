package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

// --- Nodes CRUD ---

// CreateNode inserts a new node.
func (s *Store) CreateNode(ctx context.Context, n *model.Node) error {
	if n == nil || n.ID == "" || n.Kind == "" {
		return fmt.Errorf("%w: node id and kind are required", model.ErrInvalidInput)
	}
	now := model.NowUnix()
	if n.CreatedAt == 0 {
		n.CreatedAt = now
	}
	if n.UpdatedAt == 0 {
		n.UpdatedAt = now
	}
	if n.SSHPort == 0 {
		n.SSHPort = 22
	}
	if n.AuthMode == "" {
		n.AuthMode = model.AuthModeKey
	}
	if n.NvidiaSMI == "" {
		n.NvidiaSMI = "nvidia-smi"
	}
	if n.Status == "" {
		n.Status = model.NodeStatusOffline
	}

	tagsJSON, err := marshalJSONOrDefault(n.Tags, "[]")
	if err != nil {
		return err
	}
	envJSON, err := marshalJSONOrDefault(n.Env, "{}")
	if err != nil {
		return err
	}
	gpuJSON, err := marshalJSONOrDefault(n.GPUSnapshot, "[]")
	if err != nil {
		return err
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO nodes (
			id, kind, worker_url, ssh_host, ssh_user, ssh_port, auth_mode, password_enc,
			work_root, resource_root, data_dir, nvidia_smi, priority, is_default, enabled, paused, auto_connect,
			tags_json, env_json, token, worker_port, status, last_error, last_seen_at,
			gpu_snapshot_json, cpu_percent, mem_used_mb, mem_total_mb, disk_free_gb, disk_total_gb, os_info, hostname, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, string(n.Kind), n.WorkerURL, n.SSHHost, n.SSHUser, n.SSHPort, string(n.AuthMode), n.PasswordEnc,
		n.WorkRoot, n.ResourceRoot, n.DataDir, n.NvidiaSMI, n.Priority, boolToInt(n.IsDefault), boolToInt(n.Enabled), boolToInt(n.Paused), n.AutoConnect,
		tagsJSON, envJSON, n.Token, n.WorkerPort, string(n.Status), n.LastError, n.LastSeenAt,
		gpuJSON, n.CPUPercent, n.MemUsedMB, n.MemTotalMB, n.DiskFreeGB, n.DiskTotalGB, n.OSInfo, n.Hostname, n.CreatedAt, n.UpdatedAt,
	)
	if err != nil {
		if isUniqueConstraintErr(err) {
			return fmt.Errorf("%w: node %s", model.ErrAlreadyExists, n.ID)
		}
		return err
	}
	return nil
}

// GetNode fetches a node by ID.
func (s *Store) GetNode(ctx context.Context, id string) (*model.Node, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, kind, worker_url, ssh_host, ssh_user, ssh_port, auth_mode, password_enc,
			work_root, resource_root, data_dir, nvidia_smi, priority, is_default, enabled, paused, auto_connect,
			tags_json, env_json, token, worker_port, status, last_error, last_seen_at,
			gpu_snapshot_json, cpu_percent, mem_used_mb, mem_total_mb, disk_free_gb, disk_total_gb, os_info, hostname, created_at, updated_at
		FROM nodes WHERE id = ?`, id)
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: node %s", model.ErrNotFound, id)
	}
	return n, err
}

// ListNodes returns all nodes ordered by priority DESC, id ASC.
func (s *Store) ListNodes(ctx context.Context) ([]*model.Node, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, kind, worker_url, ssh_host, ssh_user, ssh_port, auth_mode, password_enc,
			work_root, resource_root, data_dir, nvidia_smi, priority, is_default, enabled, paused, auto_connect,
			tags_json, env_json, token, worker_port, status, last_error, last_seen_at,
			gpu_snapshot_json, cpu_percent, mem_used_mb, mem_total_mb, disk_free_gb, disk_total_gb, os_info, hostname, created_at, updated_at
		FROM nodes ORDER BY priority DESC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var nodes []*model.Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return nodes, rows.Err()
}

// UpdateNode updates an existing node.
func (s *Store) UpdateNode(ctx context.Context, n *model.Node) error {
	if n == nil || n.ID == "" {
		return fmt.Errorf("%w: node id is required", model.ErrInvalidInput)
	}
	n.UpdatedAt = model.NowUnix()
	tagsJSON, err := marshalJSONOrDefault(n.Tags, "[]")
	if err != nil {
		return err
	}
	envJSON, err := marshalJSONOrDefault(n.Env, "{}")
	if err != nil {
		return err
	}
	gpuJSON, err := marshalJSONOrDefault(n.GPUSnapshot, "[]")
	if err != nil {
		return err
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE nodes SET
			kind = ?, worker_url = ?, ssh_host = ?, ssh_user = ?, ssh_port = ?, auth_mode = ?, password_enc = ?,
			work_root = ?, resource_root = ?, data_dir = ?, nvidia_smi = ?, priority = ?, is_default = ?, enabled = ?, paused = ?, auto_connect = ?,
			tags_json = ?, env_json = ?, token = ?, worker_port = ?, status = ?, last_error = ?, last_seen_at = ?,
			gpu_snapshot_json = ?, cpu_percent = ?, mem_used_mb = ?, mem_total_mb = ?, disk_free_gb = ?, disk_total_gb = ?, os_info = ?, hostname = ?, updated_at = ?
		WHERE id = ?`,
		string(n.Kind), n.WorkerURL, n.SSHHost, n.SSHUser, n.SSHPort, string(n.AuthMode), n.PasswordEnc,
		n.WorkRoot, n.ResourceRoot, n.DataDir, n.NvidiaSMI, n.Priority, boolToInt(n.IsDefault), boolToInt(n.Enabled), boolToInt(n.Paused), n.AutoConnect,
		tagsJSON, envJSON, n.Token, n.WorkerPort, string(n.Status), n.LastError, n.LastSeenAt,
		gpuJSON, n.CPUPercent, n.MemUsedMB, n.MemTotalMB, n.DiskFreeGB, n.DiskTotalGB, n.OSInfo, n.Hostname, n.UpdatedAt, n.ID,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, n.ID)
	}
	return nil
}

// UpdateNodeTelemetry updates only runtime status/telemetry columns for a node,
// avoiding clobbering concurrent user config changes (paused, is_default, enabled, etc.).
func (s *Store) UpdateNodeTelemetry(ctx context.Context, n *model.Node) error {
	if n == nil || n.ID == "" {
		return fmt.Errorf("%w: node id is required", model.ErrInvalidInput)
	}
	n.UpdatedAt = model.NowUnix()
	gpuJSON, err := marshalJSONOrDefault(n.GPUSnapshot, "[]")
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE nodes SET
			status = ?, last_error = ?, last_seen_at = ?,
			gpu_snapshot_json = ?, cpu_percent = ?, mem_used_mb = ?, mem_total_mb = ?,
			disk_free_gb = ?, disk_total_gb = ?, os_info = ?, hostname = ?, updated_at = ?
		WHERE id = ?`,
		string(n.Status), n.LastError, n.LastSeenAt,
		gpuJSON, n.CPUPercent, n.MemUsedMB, n.MemTotalMB,
		n.DiskFreeGB, n.DiskTotalGB, n.OSInfo, n.Hostname, n.UpdatedAt, n.ID,
	)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, n.ID)
	}
	return nil
}

// DeleteNode deletes a node by ID.
func (s *Store) DeleteNode(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, id)
	}
	return nil
}

// SetDefaultNode marks id as the sole default node in a transaction.
func (s *Store) SetDefaultNode(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET is_default = 0`); err != nil {
		return err
	}
	now := model.NowUnix()
	res, err := tx.ExecContext(ctx, `UPDATE nodes SET is_default = 1, updated_at = ? WHERE id = ?`, now, id)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: node %s", model.ErrNotFound, id)
	}
	return tx.Commit()
}

func scanNode(row scanner) (*model.Node, error) {
	var n model.Node
	var kind, authMode, status string
	var isDefault, enabled, paused int
	var tagsJSON, envJSON, gpuJSON string

	err := row.Scan(
		&n.ID, &kind, &n.WorkerURL, &n.SSHHost, &n.SSHUser, &n.SSHPort, &authMode, &n.PasswordEnc,
		&n.WorkRoot, &n.ResourceRoot, &n.DataDir, &n.NvidiaSMI, &n.Priority, &isDefault, &enabled, &paused, &n.AutoConnect,
		&tagsJSON, &envJSON, &n.Token, &n.WorkerPort, &status, &n.LastError, &n.LastSeenAt,
		&gpuJSON, &n.CPUPercent, &n.MemUsedMB, &n.MemTotalMB, &n.DiskFreeGB, &n.DiskTotalGB, &n.OSInfo, &n.Hostname, &n.CreatedAt, &n.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	n.Kind = model.NodeKind(kind)
	n.AuthMode = model.AuthMode(authMode)
	n.Status = model.NodeStatus(status)
	n.IsDefault = isDefault != 0
	n.Enabled = enabled != 0
	n.Paused = paused != 0

	if err := json.Unmarshal([]byte(tagsJSON), &n.Tags); err != nil {
		n.Tags = []string{}
	}
	if err := json.Unmarshal([]byte(envJSON), &n.Env); err != nil {
		n.Env = map[string]string{}
	}
	if err := json.Unmarshal([]byte(gpuJSON), &n.GPUSnapshot); err != nil {
		n.GPUSnapshot = []model.GPUInfo{}
	}
	return &n, nil
}

// --- Node Usage CRUD ---

// AppendNodeUsage records a host & GPU resource usage sample for a node.
func (s *Store) AppendNodeUsage(ctx context.Context, u *model.NodeUsage) error {
	if u == nil || u.NodeID == "" {
		return fmt.Errorf("%w: node_id is required", model.ErrInvalidInput)
	}
	if u.CreatedAt == 0 {
		u.CreatedAt = model.NowUnix()
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO node_usage (
			node_id, cpu_percent, mem_used_mb, mem_total_mb,
			gpu_util_avg, vram_used_mb, vram_total_mb, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.NodeID, u.CPUPercent, u.MemUsedMB, u.MemTotalMB,
		u.GPUUtilAvg, u.VRAMUsedMB, u.VRAMTotalMB, u.CreatedAt,
	)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil {
		u.ID = id
	}
	return nil
}

// DeleteNodeUsageBefore also expires samples from offline and removed nodes.
func (s *Store) DeleteNodeUsageBefore(ctx context.Context, cutoff int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM node_usage WHERE created_at < ?`, cutoff)
	return err
}

// ListNodeUsage returns node usage samples for nodeID with created_at >= sinceUnix, ordered by created_at ASC.
func (s *Store) ListNodeUsage(ctx context.Context, nodeID string, sinceUnix int64) ([]*model.NodeUsage, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, node_id, cpu_percent, mem_used_mb, mem_total_mb,
			gpu_util_avg, vram_used_mb, vram_total_mb, created_at
		FROM node_usage
		WHERE node_id = ? AND created_at >= ?
		ORDER BY created_at ASC, id ASC`, nodeID, sinceUnix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []*model.NodeUsage
	for rows.Next() {
		var u model.NodeUsage
		if err := rows.Scan(
			&u.ID, &u.NodeID, &u.CPUPercent, &u.MemUsedMB, &u.MemTotalMB,
			&u.GPUUtilAvg, &u.VRAMUsedMB, &u.VRAMTotalMB, &u.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, &u)
	}
	return out, rows.Err()
}
