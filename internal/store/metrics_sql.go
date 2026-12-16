package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

var hostMetricsCols = []string{
	"client_id", "collected_at", "received_at",
	"load1", "load5", "load15", "cpu_usage",
	"mem_total", "mem_available", "mem_usage",
	"swap_total", "swap_free",
	"disk_hardware", "disk_fs_size", "disk_fs_used", "disk_fs_avail", "disk_usage",
	"disk_read_bps", "disk_write_bps",
	"net_rx_bytes", "net_tx_bytes", "net_rx_bps", "net_tx_bps",
	"net_rx_today", "net_tx_today", "net_day",
	"gpu_mem_total", "gpu_mem_used", "gpu_usage",
	"detail",
}

// ReplaceHostMetrics upserts the latest snapshot for clientID.
func (s *Store) ReplaceHostMetrics(ctx context.Context, clientID string, m HostMetrics) error {
	detail, err := m.detailJSON()
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireClient(ctx, tx, clientID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, metricsUpsertSQL(), m.insertArgs(clientID, string(detail))...); err != nil {
		return err
	}
	return tx.Commit()
}

// HostMetrics returns the stored snapshot. ErrNotFound when the client has none.
func (s *Store) HostMetrics(ctx context.Context, clientID string) (HostMetrics, error) {
	q := `SELECT ` + strings.Join(hostMetricsCols[1:], ", ") + ` FROM host_metrics WHERE client_id=?`
	return scanHostMetrics(s.DB.QueryRowContext(ctx, q, clientID))
}

// SetMetricsInterval stores 0, 300, or 3600. Other values are rejected.
func (s *Store) SetMetricsInterval(ctx context.Context, id string, secs int) error {
	if !ValidMetricsInterval(secs) {
		return invalidMetrics("interval")
	}
	return s.UpdateClientFields(ctx, id, Fields{"metrics_interval_secs": secs})
}

// ListMetrics returns approved clients, newest snapshot attached when present.
func (s *Store) ListMetrics(ctx context.Context) ([]MetricsListRow, error) {
	const q = `SELECT c.id, c.hostname, c.client_ip, c.remark, c.mac, c.commands, c.metrics_interval_secs,
		m.collected_at, m.load1, m.load5, m.load15, m.mem_usage, m.gpu_usage, m.disk_usage,
		m.net_rx_today, m.net_tx_today
		FROM clients c LEFT JOIN host_metrics m ON m.client_id = c.id
		WHERE c.approval = ? ORDER BY c.hostname, c.client_ip, c.id`
	rows, err := s.DB.QueryContext(ctx, q, ApprovalApproved)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MetricsListRow{}
	for rows.Next() {
		row, err := scanMetricsListRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func metricsUpsertSQL() string {
	sets := make([]string, 0, len(hostMetricsCols)-1)
	for _, col := range hostMetricsCols[1:] {
		sets = append(sets, col+"=excluded."+col)
	}
	return `INSERT INTO host_metrics (` + strings.Join(hostMetricsCols, ", ") + `) VALUES (` +
		qmarks(len(hostMetricsCols)) + `) ON CONFLICT(client_id) DO UPDATE SET ` + strings.Join(sets, ", ")
}

func qmarks(n int) string {
	b := make([]byte, 0, n*2)
	for i := 0; i < n; i++ {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '?')
	}
	return string(b)
}

func (m HostMetrics) insertArgs(clientID, detail string) []any {
	return []any{
		clientID, m.CollectedAt.Unix(), m.ReceivedAt.Unix(),
		m.Load1, m.Load5, m.Load15, fArg(m.CPUUsage),
		m.MemTotal, m.MemAvailable, fArg(m.MemUsage),
		m.SwapTotal, m.SwapFree,
		m.DiskHardware, m.DiskFSSize, m.DiskFSUsed, m.DiskFSAvail, fArg(m.DiskUsage),
		fArg(m.DiskReadBps), fArg(m.DiskWriteBps),
		m.NetRxBytes, m.NetTxBytes, fArg(m.NetRxBps), fArg(m.NetTxBps),
		m.NetRxToday, m.NetTxToday, m.NetDay,
		iArg(m.GPUMemTotal), iArg(m.GPUMemUsed), fArg(m.GPUUsage),
		detail,
	}
}

func fArg(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func iArg(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func scanHostMetrics(r scanner) (HostMetrics, error) {
	var m HostMetrics
	var collected, received int64
	var cpu, memU, diskU, readB, writeB, rxB, txB, gpuU sql.NullFloat64
	var gpuT, gpuUsed sql.NullInt64
	var detail string
	err := r.Scan(
		&collected, &received, &m.Load1, &m.Load5, &m.Load15, &cpu,
		&m.MemTotal, &m.MemAvailable, &memU, &m.SwapTotal, &m.SwapFree,
		&m.DiskHardware, &m.DiskFSSize, &m.DiskFSUsed, &m.DiskFSAvail, &diskU, &readB, &writeB,
		&m.NetRxBytes, &m.NetTxBytes, &rxB, &txB, &m.NetRxToday, &m.NetTxToday, &m.NetDay,
		&gpuT, &gpuUsed, &gpuU, &detail)
	if err != nil {
		return HostMetrics{}, mapErr(err)
	}
	return applyMetricsScan(&m, collected, received, cpu, memU, diskU, readB, writeB, rxB, txB, gpuT, gpuUsed, gpuU, detail)
}

func applyMetricsScan(m *HostMetrics, collected, received int64, cpu, memU, diskU, readB, writeB, rxB, txB sql.NullFloat64,
	gpuT, gpuUsed sql.NullInt64, gpuU sql.NullFloat64, detail string) (HostMetrics, error) {
	m.CollectedAt, m.ReceivedAt = ut(collected), ut(received)
	m.CPUUsage, m.MemUsage, m.DiskUsage = nullF(cpu), nullF(memU), nullF(diskU)
	m.DiskReadBps, m.DiskWriteBps = nullF(readB), nullF(writeB)
	m.NetRxBps, m.NetTxBps = nullF(rxB), nullF(txB)
	m.GPUMemTotal, m.GPUMemUsed, m.GPUUsage = nullI(gpuT), nullI(gpuUsed), nullF(gpuU)
	if err := applyDetail(m, detail); err != nil {
		return HostMetrics{}, err
	}
	return *m, nil
}

func applyDetail(m *HostMetrics, detail string) error {
	var body metricsDetail
	if err := json.Unmarshal([]byte(detail), &body); err != nil {
		return err
	}
	m.BootID = body.BootID
	m.Filesystems = orFS(body.Filesystems)
	m.BlockDevices = orBlocks(body.BlockDevices)
	m.NICs = orNICs(body.NICs)
	m.GPUs = orGPUs(body.GPUs)
	return nil
}

func nullF(n sql.NullFloat64) *float64 {
	if !n.Valid {
		return nil
	}
	v := n.Float64
	return &v
}

func nullI(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func scanMetricsListRow(rows *sql.Rows) (MetricsListRow, error) {
	var row MetricsListRow
	var commands sql.NullString
	var collected, rx, tx sql.NullInt64
	var l1, l5, l15, mem, gpu, disk sql.NullFloat64
	err := rows.Scan(&row.ClientID, &row.Hostname, &row.ClientIP, &row.Remark, &row.MAC, &commands,
		&row.IntervalSecs, &collected, &l1, &l5, &l15, &mem, &gpu, &disk, &rx, &tx)
	if err != nil {
		return MetricsListRow{}, err
	}
	if commands.Valid {
		row.Commands = json.RawMessage(commands.String)
	}
	if !collected.Valid {
		return row, nil
	}
	snap := HostMetrics{CollectedAt: ut(collected.Int64), Load1: l1.Float64, Load5: l5.Float64, Load15: l15.Float64,
		MemUsage: nullF(mem), GPUUsage: nullF(gpu), DiskUsage: nullF(disk),
		NetRxToday: rx.Int64, NetTxToday: tx.Int64}
	row.Snapshot = &snap
	return row, nil
}
