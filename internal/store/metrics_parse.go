package store

import (
	"bytes"
	"encoding/json"
	"math"
	"time"
)

type metricsWire struct {
	Type        string          `json:"type"`
	CollectedAt string          `json:"collected_at"`
	BootID      string          `json:"boot_id"`
	CPU         wireCPU         `json:"cpu"`
	Memory      wireMem         `json:"memory"`
	Swap        wireSwap        `json:"swap"`
	Disks       wireDisks       `json:"disks"`
	Network     wireNet         `json:"network"`
	GPUs        json.RawMessage `json:"gpus"`
}

type wireCPU struct {
	Load1  float64  `json:"load1"`
	Load5  float64  `json:"load5"`
	Load15 float64  `json:"load15"`
	Usage  *float64 `json:"usage"`
}

type wireMem struct {
	Total *int64 `json:"total_bytes"`
	Avail *int64 `json:"available_bytes"`
}

type wireSwap struct {
	Total *int64 `json:"total_bytes"`
	Free  *int64 `json:"free_bytes"`
}

type wireDisks struct {
	Hardware     *int64          `json:"hardware_bytes"`
	ReadBps      *float64        `json:"read_bps"`
	WriteBps     *float64        `json:"write_bps"`
	Filesystems  json.RawMessage `json:"filesystems"`
	BlockDevices json.RawMessage `json:"block_devices"`
}

type wireFS struct {
	Mount  string `json:"mount"`
	FSType string `json:"fstype"`
	Dev    string `json:"dev"`
	Size   *int64 `json:"size_bytes"`
	Used   *int64 `json:"used_bytes"`
	Avail  *int64 `json:"avail_bytes"`
}

type wireBlock struct {
	Name string `json:"name"`
	Size *int64 `json:"size_bytes"`
}

type wireNet struct {
	Rx      *int64          `json:"rx_bytes"`
	Tx      *int64          `json:"tx_bytes"`
	RxBps   *float64        `json:"rx_bps"`
	TxBps   *float64        `json:"tx_bps"`
	RxToday *int64          `json:"rx_bytes_today"`
	TxToday *int64          `json:"tx_bytes_today"`
	Day     string          `json:"day"`
	NICs    json.RawMessage `json:"nics"`
}

type wireNIC struct {
	Name  string   `json:"name"`
	Rx    *int64   `json:"rx_bytes"`
	Tx    *int64   `json:"tx_bytes"`
	RxBps *float64 `json:"rx_bps"`
	TxBps *float64 `json:"tx_bps"`
}

type wireGPU struct {
	Index      *int     `json:"index"`
	Name       string   `json:"name"`
	MemTotal   *int64   `json:"mem_total_bytes"`
	MemUsed    *int64   `json:"mem_used_bytes"`
	PowerW     *float64 `json:"power_watts"`
	PowerLimit *float64 `json:"power_limit_watts"`
}

// ParseHostMetrics validates a metrics_report data object or a metrics command
// result and derives the three list percentages from byte totals.
func ParseHostMetrics(raw []byte, received time.Time) (HostMetrics, error) {
	var w metricsWire
	if err := json.Unmarshal(raw, &w); err != nil {
		return HostMetrics{}, invalidMetrics("json")
	}
	if w.Type != "" && w.Type != "metrics" {
		return HostMetrics{}, invalidMetrics("type")
	}
	return buildMetrics(w, received)
}

func buildMetrics(w metricsWire, received time.Time) (HostMetrics, error) {
	var m HostMetrics
	m.ReceivedAt = received
	if err := fillCollected(w.CollectedAt, &m); err != nil {
		return HostMetrics{}, err
	}
	if err := fillBoot(w.BootID, &m); err != nil {
		return HostMetrics{}, err
	}
	if err := fillCPU(w.CPU, &m); err != nil {
		return HostMetrics{}, err
	}
	if err := fillMemory(w.Memory, &m); err != nil {
		return HostMetrics{}, err
	}
	return finishMetrics(w, m)
}

func finishMetrics(w metricsWire, m HostMetrics) (HostMetrics, error) {
	if err := fillSwap(w.Swap, &m); err != nil {
		return HostMetrics{}, err
	}
	if err := fillDisks(w.Disks, &m); err != nil {
		return HostMetrics{}, err
	}
	if err := fillNetwork(w.Network, &m); err != nil {
		return HostMetrics{}, err
	}
	if err := fillGPUs(w.GPUs, &m); err != nil {
		return HostMetrics{}, err
	}
	return m, nil
}

func fillCollected(s string, m *HostMetrics) error {
	t, ok := parseStamp(s)
	if !ok {
		return invalidMetrics("collected_at")
	}
	m.CollectedAt = t
	return nil
}

func fillBoot(s string, m *HostMetrics) error {
	if s != "" && !okText(s, maxBootID) {
		return invalidMetrics("boot_id")
	}
	m.BootID = s
	return nil
}

func fillCPU(w wireCPU, m *HostMetrics) error {
	if !okLoad(w.Load1) || !okLoad(w.Load5) || !okLoad(w.Load15) {
		return invalidMetrics("load")
	}
	if w.Usage != nil && !unitInterval(*w.Usage) {
		return invalidMetrics("cpu usage")
	}
	m.Load1, m.Load5, m.Load15, m.CPUUsage = w.Load1, w.Load5, w.Load15, w.Usage
	return nil
}

func fillMemory(w wireMem, m *HostMetrics) error {
	if !spanOK(w.Total, w.Avail) {
		return invalidMetrics("memory")
	}
	m.MemTotal, m.MemAvailable = *w.Total, *w.Avail
	m.MemUsage = memUsage(*w.Avail, *w.Total)
	return nil
}

func fillSwap(w wireSwap, m *HostMetrics) error {
	if !spanOK(w.Total, w.Free) {
		return invalidMetrics("swap")
	}
	m.SwapTotal, m.SwapFree = *w.Total, *w.Free
	return nil
}

func fillDisks(d wireDisks, m *HostMetrics) error {
	if d.Hardware == nil || *d.Hardware < 0 || !optRate(d.ReadBps) || !optRate(d.WriteBps) {
		return invalidMetrics("disks")
	}
	fs, size, used, avail, err := fillFilesystems(d.Filesystems)
	if err != nil {
		return err
	}
	blocks, err := fillBlocks(d.BlockDevices)
	if err != nil {
		return err
	}
	m.DiskHardware = *d.Hardware
	m.DiskFSSize, m.DiskFSUsed, m.DiskFSAvail = size, used, avail
	m.DiskUsage = ratio(used, size)
	m.DiskReadBps, m.DiskWriteBps = d.ReadBps, d.WriteBps
	m.Filesystems, m.BlockDevices = fs, blocks
	return nil
}

func fillFilesystems(raw json.RawMessage) ([]MetricsFS, int64, int64, int64, error) {
	var rows []wireFS
	if err := decodeList(raw, &rows, maxMetricsList); err != nil {
		return nil, 0, 0, 0, err
	}
	out := make([]MetricsFS, 0, len(rows))
	seen := map[string]bool{}
	var size, used, avail int64
	for _, row := range rows {
		fs, err := oneFS(row)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		if seen[fs.Dev] {
			return nil, 0, 0, 0, invalidMetrics("duplicate filesystem")
		}
		seen[fs.Dev] = true
		if size, err = add64(size, fs.SizeBytes); err != nil {
			return nil, 0, 0, 0, err
		}
		if used, err = add64(used, fs.UsedBytes); err != nil {
			return nil, 0, 0, 0, err
		}
		if avail, err = add64(avail, fs.AvailBytes); err != nil {
			return nil, 0, 0, 0, err
		}
		out = append(out, fs)
	}
	return out, size, used, avail, nil
}

func oneFS(row wireFS) (MetricsFS, error) {
	if row.Size == nil || row.Used == nil || row.Avail == nil {
		return MetricsFS{}, invalidMetrics("filesystem sizes")
	}
	fs := MetricsFS{Mount: row.Mount, FSType: row.FSType, Dev: row.Dev,
		SizeBytes: *row.Size, UsedBytes: *row.Used, AvailBytes: *row.Avail}
	if !okMount(fs.Mount) || !metricsFSTypes[fs.FSType] || !okDev(fs.Dev) {
		return MetricsFS{}, invalidMetrics("filesystem")
	}
	if fs.SizeBytes < 0 || fs.UsedBytes < 0 || fs.AvailBytes < 0 ||
		fs.UsedBytes > fs.SizeBytes || fs.AvailBytes > fs.SizeBytes {
		return MetricsFS{}, invalidMetrics("filesystem sizes")
	}
	return fs, nil
}

func fillBlocks(raw json.RawMessage) ([]MetricsBlock, error) {
	var rows []wireBlock
	if err := decodeList(raw, &rows, maxMetricsList); err != nil {
		return nil, err
	}
	out := make([]MetricsBlock, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		if row.Size == nil || *row.Size < 0 || !okText(row.Name, maxMetricsName) || seen[row.Name] {
			return nil, invalidMetrics("block device")
		}
		seen[row.Name] = true
		out = append(out, MetricsBlock{Name: row.Name, SizeBytes: *row.Size})
	}
	return out, nil
}

func fillNetwork(w wireNet, m *HostMetrics) error {
	if !bytesOK(w.Rx, w.Tx) || !bytesOK(w.RxToday, w.TxToday) || !optRate(w.RxBps) || !optRate(w.TxBps) {
		return invalidMetrics("network")
	}
	if _, err := time.Parse("2006-01-02", w.Day); err != nil || len(w.Day) != 10 {
		return invalidMetrics("day")
	}
	nics, err := fillNICs(w.NICs)
	if err != nil {
		return err
	}
	m.NetRxBytes, m.NetTxBytes = *w.Rx, *w.Tx
	m.NetRxBps, m.NetTxBps = w.RxBps, w.TxBps
	m.NetRxToday, m.NetTxToday, m.NetDay = *w.RxToday, *w.TxToday, w.Day
	m.NICs = nics
	return nil
}

func fillNICs(raw json.RawMessage) ([]MetricsNIC, error) {
	var rows []wireNIC
	if err := decodeList(raw, &rows, maxMetricsList); err != nil {
		return nil, err
	}
	out := make([]MetricsNIC, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		if !bytesOK(row.Rx, row.Tx) || !optRate(row.RxBps) || !optRate(row.TxBps) ||
			!okText(row.Name, maxMetricsName) || seen[row.Name] {
			return nil, invalidMetrics("nic")
		}
		seen[row.Name] = true
		out = append(out, MetricsNIC{Name: row.Name, RxBytes: *row.Rx, TxBytes: *row.Tx, RxBps: row.RxBps, TxBps: row.TxBps})
	}
	return out, nil
}

func fillGPUs(raw json.RawMessage, m *HostMetrics) error {
	var rows []wireGPU
	if err := decodeList(raw, &rows, maxMetricsGPU); err != nil {
		return err
	}
	out := make([]MetricsGPU, 0, len(rows))
	seen := map[int]bool{}
	var total, used int64
	for _, row := range rows {
		gpu, err := oneGPU(row, seen)
		if err != nil {
			return err
		}
		seen[gpu.Index] = true
		if total, err = add64(total, gpu.MemTotal); err != nil {
			return err
		}
		if used, err = add64(used, gpu.MemUsed); err != nil {
			return err
		}
		out = append(out, gpu)
	}
	m.GPUs = out
	if len(out) == 0 {
		return nil
	}
	m.GPUMemTotal, m.GPUMemUsed = &total, &used
	m.GPUUsage = ratio(used, total)
	return nil
}

func oneGPU(row wireGPU, seen map[int]bool) (MetricsGPU, error) {
	if row.Index == nil || row.MemTotal == nil || row.MemUsed == nil {
		return MetricsGPU{}, invalidMetrics("gpu")
	}
	gpu := MetricsGPU{Index: *row.Index, Name: row.Name, MemTotal: *row.MemTotal, MemUsed: *row.MemUsed,
		PowerW: row.PowerW, PowerLimit: row.PowerLimit}
	if gpu.Index < 0 || gpu.Index > 31 || seen[gpu.Index] || !okText(gpu.Name, maxMetricsGPUName) {
		return MetricsGPU{}, invalidMetrics("gpu")
	}
	if gpu.MemTotal < 0 || gpu.MemUsed < 0 || gpu.MemUsed > gpu.MemTotal || !optWatts(gpu.PowerW) || !optWatts(gpu.PowerLimit) {
		return MetricsGPU{}, invalidMetrics("gpu")
	}
	return gpu, nil
}

func decodeList(raw json.RawMessage, dest any, max int) error {
	if !jsonArray(raw) {
		return invalidMetrics("array")
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		return invalidMetrics("array")
	}
	n, ok := listLen(dest)
	if !ok || n > max {
		return invalidMetrics("array length")
	}
	return nil
}

func listLen(dest any) (int, bool) {
	switch rows := dest.(type) {
	case *[]wireFS:
		return len(*rows), true
	case *[]wireBlock:
		return len(*rows), true
	case *[]wireNIC:
		return len(*rows), true
	case *[]wireGPU:
		return len(*rows), true
	default:
		return 0, false
	}
}

func jsonArray(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '['
}

func parseStamp(s string) (time.Time, bool) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, true
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	return t, err == nil
}

func spanOK(total, part *int64) bool {
	return total != nil && part != nil && *total >= 0 && *part >= 0 && *part <= *total
}

func bytesOK(a, b *int64) bool {
	return a != nil && b != nil && *a >= 0 && *b >= 0
}

func okLoad(v float64) bool { return nonNeg(v) && v <= maxLoad }

func nonNeg(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 }

func unitInterval(v float64) bool { return nonNeg(v) && v <= 1 }

func optRate(p *float64) bool { return p == nil || (nonNeg(*p) && *p <= maxRate) }

func optWatts(p *float64) bool { return p == nil || (nonNeg(*p) && *p <= maxWatts) }

func ratio(part, whole int64) *float64 {
	if whole <= 0 {
		return nil
	}
	v := float64(part) / float64(whole)
	return &v
}

func memUsage(avail, total int64) *float64 {
	if total <= 0 {
		return nil
	}
	v := 1 - float64(avail)/float64(total)
	return &v
}

func add64(sum, n int64) (int64, error) {
	if n < 0 || sum > math.MaxInt64-n {
		return 0, invalidMetrics("overflow")
	}
	return sum + n, nil
}

func okText(s string, max int) bool {
	if s == "" || len(s) > max {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] == 0x7f {
			return false
		}
	}
	return true
}

func okMount(s string) bool {
	return len(s) >= 1 && s[0] == '/' && okText(s, maxMetricsMount)
}

func okDev(s string) bool {
	return len(s) <= 32 && metricsDevRe.MatchString(s)
}
