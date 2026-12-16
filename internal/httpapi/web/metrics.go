package web

import (
	"errors"
	"net/http"
	"time"

	"github.com/wjzhangq/portguards/internal/hub"
	"github.com/wjzhangq/portguards/internal/store"
)

type metricsListItem struct {
	ClientID         string   `json:"client_id"`
	Hostname         string   `json:"hostname"`
	ClientIP         string   `json:"client_ip"`
	Remark           string   `json:"remark"`
	MAC              string   `json:"mac"`
	Online           bool     `json:"online"`
	IntervalSecs     int      `json:"interval_secs"`
	SupportsMetrics  bool     `json:"supports_metrics"`
	SupportsInterval bool     `json:"supports_interval"`
	CollectedAt      any      `json:"collected_at"`
	Load1            *float64 `json:"load1"`
	Load5            *float64 `json:"load5"`
	Load15           *float64 `json:"load15"`
	MemUsage         *float64 `json:"mem_usage"`
	GPUUsage         *float64 `json:"gpu_usage"`
	DiskUsage        *float64 `json:"disk_usage"`
	RxToday          *int64   `json:"rx_bytes_today"`
	TxToday          *int64   `json:"tx_bytes_today"`
}

type metricsView struct {
	ClientID     string               `json:"client_id"`
	CollectedAt  time.Time            `json:"collected_at"`
	Load1        float64              `json:"load1"`
	Load5        float64              `json:"load5"`
	Load15       float64              `json:"load15"`
	CPUUsage     *float64             `json:"cpu_usage"`
	MemUsage     *float64             `json:"mem_usage"`
	MemTotal     int64                `json:"mem_total_bytes"`
	MemAvailable int64                `json:"mem_available_bytes"`
	SwapTotal    int64                `json:"swap_total_bytes"`
	SwapFree     int64                `json:"swap_free_bytes"`
	DiskUsage    *float64             `json:"disk_usage"`
	DiskHardware int64                `json:"disk_hardware_bytes"`
	DiskSize     int64                `json:"disk_size_bytes"`
	DiskUsed     int64                `json:"disk_used_bytes"`
	DiskAvail    int64                `json:"disk_avail_bytes"`
	DiskReadBps  *float64             `json:"disk_read_bps"`
	DiskWriteBps *float64             `json:"disk_write_bps"`
	GPUUsage     *float64             `json:"gpu_usage"`
	RxBytes      int64                `json:"rx_bytes"`
	TxBytes      int64                `json:"tx_bytes"`
	RxBps        *float64             `json:"rx_bps"`
	TxBps        *float64             `json:"tx_bps"`
	RxToday      int64                `json:"rx_bytes_today"`
	TxToday      int64                `json:"tx_bytes_today"`
	Day          string               `json:"day"`
	BootID       string               `json:"boot_id"`
	Filesystems  []store.MetricsFS    `json:"filesystems"`
	BlockDevices []store.MetricsBlock `json:"block_devices"`
	NICs         []store.MetricsNIC   `json:"nics"`
	GPUs         []store.MetricsGPU   `json:"gpus"`
}

func (s *Server) listMetrics(w http.ResponseWriter, r *http.Request, _ *reqCtx) error {
	rows, err := s.Store.ListMetrics(r.Context())
	if err != nil {
		return err
	}
	out := make([]metricsListItem, 0, len(rows))
	for _, row := range rows {
		out = append(out, metricsItem(row, s.Hub.Online(row.ClientID)))
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) getMetrics(w http.ResponseWriter, r *http.Request, _ *reqCtx) error {
	c, err := s.approvedClient(r)
	if err != nil {
		return err
	}
	snap, err := s.Store.HostMetrics(r.Context(), c.ID)
	if errors.Is(err, store.ErrNotFound) {
		return errf(http.StatusNotFound, "not_found", "尚无监控数据")
	}
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, metricsViewFrom(c.ID, snap))
	return nil
}

func (s *Server) setMetricsInterval(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.approvedClient(r)
	if err != nil {
		return err
	}
	var in struct {
		Secs *int `json:"secs"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	if in.Secs == nil || !store.ValidMetricsInterval(*in.Secs) {
		return badRequest("汇报间隔只能是 0、300 或 3600")
	}
	offline, err := s.Hub.SetMetricsInterval(r.Context(), c.ID, rc.User.Itcode, *in.Secs)
	if err != nil {
		return metricsErr(err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "interval_secs": *in.Secs, "offline": offline})
	return nil
}

func (s *Server) queryMetrics(w http.ResponseWriter, r *http.Request, rc *reqCtx) error {
	c, err := s.approvedClient(r)
	if err != nil {
		return err
	}
	snap, err := s.Hub.QueryMetrics(r.Context(), c.ID, rc.User.Itcode)
	if err != nil {
		return metricsErr(err)
	}
	writeJSON(w, http.StatusOK, metricsViewFrom(c.ID, snap))
	return nil
}

func (s *Server) approvedClient(r *http.Request) (*store.Client, error) {
	c, err := s.loadClient(r)
	if err != nil {
		return nil, err
	}
	if c.Approval != store.ApprovalApproved {
		return nil, errf(http.StatusConflict, "not_approved", "客户端尚未批准")
	}
	return c, nil
}

func metricsErr(err error) error {
	switch {
	case errors.Is(err, store.ErrInvalidMetrics):
		return errf(http.StatusBadGateway, "invalid_metrics", "客户端返回的监控数据不合法")
	case errors.Is(err, hub.ErrClientNotApproved):
		return errf(http.StatusConflict, "not_approved", "客户端尚未批准")
	default:
		return hubErr(err)
	}
}

func metricsItem(row store.MetricsListRow, online bool) metricsListItem {
	item := metricsListItem{
		ClientID: row.ClientID, Hostname: row.Hostname, ClientIP: row.ClientIP, Remark: row.Remark, MAC: row.MAC,
		Online: online, IntervalSecs: row.IntervalSecs,
		SupportsMetrics:  hub.SupportsCommand(row.Commands, "metrics"),
		SupportsInterval: hub.SupportsCommand(row.Commands, "metrics_interval"),
	}
	if row.Snapshot == nil {
		return item
	}
	snap := row.Snapshot
	item.CollectedAt = snap.CollectedAt
	item.Load1, item.Load5, item.Load15 = &snap.Load1, &snap.Load5, &snap.Load15
	item.MemUsage, item.GPUUsage, item.DiskUsage = snap.MemUsage, snap.GPUUsage, snap.DiskUsage
	item.RxToday, item.TxToday = &snap.NetRxToday, &snap.NetTxToday
	return item
}

func metricsViewFrom(id string, m store.HostMetrics) metricsView {
	return metricsView{
		ClientID: id, CollectedAt: m.CollectedAt, Load1: m.Load1, Load5: m.Load5, Load15: m.Load15,
		CPUUsage: m.CPUUsage, MemUsage: m.MemUsage, MemTotal: m.MemTotal, MemAvailable: m.MemAvailable,
		SwapTotal: m.SwapTotal, SwapFree: m.SwapFree, DiskUsage: m.DiskUsage, DiskHardware: m.DiskHardware,
		DiskSize: m.DiskFSSize, DiskUsed: m.DiskFSUsed, DiskAvail: m.DiskFSAvail,
		DiskReadBps: m.DiskReadBps, DiskWriteBps: m.DiskWriteBps, GPUUsage: m.GPUUsage,
		RxBytes: m.NetRxBytes, TxBytes: m.NetTxBytes, RxBps: m.NetRxBps, TxBps: m.NetTxBps,
		RxToday: m.NetRxToday, TxToday: m.NetTxToday, Day: m.NetDay, BootID: m.BootID,
		Filesystems: m.Filesystems, BlockDevices: m.BlockDevices, NICs: m.NICs, GPUs: m.GPUs,
	}
}
