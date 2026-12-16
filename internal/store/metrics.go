package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

const (
	maxMetricsList    = 64
	maxMetricsGPU     = 16
	maxMetricsName    = 64
	maxMetricsGPUName = 128
	maxMetricsMount   = 256
	maxBootID         = 128
	maxLoad           = 1e6
	maxRate           = 1e15
	maxWatts          = 1e6
)

// ErrInvalidMetrics means a host-metrics payload failed validation.
var ErrInvalidMetrics = errors.New("invalid host metrics")

var (
	metricsDevRe   = regexp.MustCompile(`^[0-9]+:[0-9]+$`)
	metricsFSTypes = map[string]bool{"ext4": true, "xfs": true, "btrfs": true, "zfs": true, "f2fs": true}
)

// ValidMetricsInterval reports whether secs is an allowed push interval.
func ValidMetricsInterval(secs int) bool {
	return secs == 0 || secs == 300 || secs == 3600
}

func invalidMetrics(msg string) error {
	return fmt.Errorf("%w: %s", ErrInvalidMetrics, msg)
}

// MetricsFS is one real filesystem after dedupe by device.
type MetricsFS struct {
	Mount      string `json:"mount"`
	FSType     string `json:"fstype"`
	Dev        string `json:"dev"`
	SizeBytes  int64  `json:"size_bytes"`
	UsedBytes  int64  `json:"used_bytes"`
	AvailBytes int64  `json:"avail_bytes"`
}

// MetricsBlock is one whole physical disk.
type MetricsBlock struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"size_bytes"`
}

// MetricsNIC is one non-virtual interface.
type MetricsNIC struct {
	Name    string   `json:"name"`
	RxBytes int64    `json:"rx_bytes"`
	TxBytes int64    `json:"tx_bytes"`
	RxBps   *float64 `json:"rx_bps"`
	TxBps   *float64 `json:"tx_bps"`
}

// MetricsGPU is one NVIDIA device. Power fields are nil when nvidia-smi omits them.
type MetricsGPU struct {
	Index      int      `json:"index"`
	Name       string   `json:"name"`
	MemTotal   int64    `json:"mem_total_bytes"`
	MemUsed    int64    `json:"mem_used_bytes"`
	PowerW     *float64 `json:"power_watts"`
	PowerLimit *float64 `json:"power_limit_watts"`
}

// HostMetrics is the latest snapshot for one client. Usages are fractions in [0,1].
// MemUsage, DiskUsage and GPUUsage are derived from the byte fields; a nil pointer
// means the denominator was zero or there is no GPU.
type HostMetrics struct {
	CollectedAt  time.Time
	ReceivedAt   time.Time
	Load1        float64
	Load5        float64
	Load15       float64
	CPUUsage     *float64
	MemTotal     int64
	MemAvailable int64
	MemUsage     *float64
	SwapTotal    int64
	SwapFree     int64
	DiskHardware int64
	DiskFSSize   int64
	DiskFSUsed   int64
	DiskFSAvail  int64
	DiskUsage    *float64
	DiskReadBps  *float64
	DiskWriteBps *float64
	NetRxBytes   int64
	NetTxBytes   int64
	NetRxBps     *float64
	NetTxBps     *float64
	NetRxToday   int64
	NetTxToday   int64
	NetDay       string
	GPUMemTotal  *int64
	GPUMemUsed   *int64
	GPUUsage     *float64
	BootID       string
	Filesystems  []MetricsFS
	BlockDevices []MetricsBlock
	NICs         []MetricsNIC
	GPUs         []MetricsGPU
}

// MetricsListRow is one approved client, with a snapshot when one has been stored.
type MetricsListRow struct {
	ClientID     string
	Hostname     string
	ClientIP     string
	Remark       string
	MAC          string
	Commands     json.RawMessage
	IntervalSecs int
	Snapshot     *HostMetrics
}

type metricsDetail struct {
	BootID       string         `json:"boot_id,omitempty"`
	Filesystems  []MetricsFS    `json:"filesystems"`
	BlockDevices []MetricsBlock `json:"block_devices"`
	NICs         []MetricsNIC   `json:"nics"`
	GPUs         []MetricsGPU   `json:"gpus"`
}

func (m HostMetrics) detailJSON() ([]byte, error) {
	body := metricsDetail{
		BootID: m.BootID, Filesystems: orFS(m.Filesystems), BlockDevices: orBlocks(m.BlockDevices),
		NICs: orNICs(m.NICs), GPUs: orGPUs(m.GPUs),
	}
	return json.Marshal(body)
}

func orFS(in []MetricsFS) []MetricsFS {
	if in == nil {
		return []MetricsFS{}
	}
	return in
}

func orBlocks(in []MetricsBlock) []MetricsBlock {
	if in == nil {
		return []MetricsBlock{}
	}
	return in
}

func orNICs(in []MetricsNIC) []MetricsNIC {
	if in == nil {
		return []MetricsNIC{}
	}
	return in
}

func orGPUs(in []MetricsGPU) []MetricsGPU {
	if in == nil {
		return []MetricsGPU{}
	}
	return in
}
